package risk

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// DefaultFundCents is FarmExc's own default-fund contribution ("skin in the game"), issued once
// in paper money.
const DefaultFundCents = 5_000_000_00

// Liquidator runs the default waterfall (ARCHITECTURE.md §4) for accounts under a margin call:
//  1. new risk is already refused by the pre-trade check;
//  2. every open order of the account is cancelled;
//  3. positions are closed with immediate-or-cancel limit orders priced at the edge of the
//     dynamic band (never beyond it, so liquidation cannot halt the market), largest risk first;
//  4. once flat, a negative balance is covered from the default fund: the member's own
//     contribution, then FarmExc's fund. (In simulation members hold no contribution and the
//     mutualised layer is empty, so FarmExc's paper fund absorbs any deficit.)
//
// Positions that find no liquidity stay open and are retried on the next pass.
type Liquidator struct {
	Risk   *Engine
	Router *shard.Router
	Ledger *ledger.Ledger
	Now    func() time.Time
}

// Action describes what one pass did to one account.
type Action struct {
	Account   string
	Cancelled int   // open orders cancelled
	Closed    int64 // contracts closed
	Covered   int64 // deficit covered from the default fund, cents
	Remaining int64 // contracts still open after the pass
}

// EnsureFund issues FarmExc's default-fund contribution once.
func EnsureFund(ctx context.Context, l *ledger.Ledger) error {
	_, err := l.Issue(ctx, ledger.System, ledger.DefaultFund, DefaultFundCents, "default_fund:"+ledger.System)
	return err
}

// Pass runs the waterfall once for every account under a margin call, and covers the deficit
// of any flat account with negative equity.
func (q *Liquidator) Pass(ctx context.Context) ([]Action, error) {
	calls, err := q.Risk.MarginCalls()
	if err != nil {
		return nil, err
	}
	var out []Action
	for _, acct := range calls {
		a, err := q.liquidate(ctx, acct)
		if err != nil {
			return out, fmt.Errorf("liquidating %s: %w", acct, err)
		}
		out = append(out, a)
	}
	return out, nil
}

func (q *Liquidator) liquidate(ctx context.Context, acct string) (Action, error) {
	act := Action{Account: acct}
	defer q.Risk.Lock(acct)() // no order entry by the account while it is being liquidated

	// Cancel open orders.
	var orders []orderKey
	q.Risk.with(acct, func(a *account) {
		for k := range a.orders {
			orders = append(orders, k)
		}
	})
	sort.Slice(orders, func(i, j int) bool {
		if orders[i].sym != orders[j].sym {
			return orders[i].sym < orders[j].sym
		}
		return orders[i].id < orders[j].id
	})
	for _, k := range orders {
		sh, err := q.Router.For(k.sym)
		if err != nil {
			continue
		}
		ev, err := sh.Submit(book.Command{Kind: book.CmdCancel, Symbol: k.sym, Account: acct, OrderID: k.id, Reason: "liquidation"})
		if err != nil {
			return act, err
		}
		for _, e := range ev {
			if e.Type == book.EvCancelled {
				act.Cancelled++
			}
		}
	}

	// Close positions, largest maintenance risk first.
	type held struct {
		sym  string
		qty  int64
		risk int64
	}
	var hs []held
	for _, p := range q.Risk.Positions(acct) {
		m, err := Maintenance([]Leg{{Symbol: p.Symbol, Pos: p.NetQty}})
		if err != nil {
			return act, err
		}
		hs = append(hs, held{p.Symbol, p.NetQty, m})
	}
	sort.Slice(hs, func(i, j int) bool {
		if hs[i].risk != hs[j].risk {
			return hs[i].risk > hs[j].risk
		}
		return hs[i].sym < hs[j].sym
	})
	for _, h := range hs {
		if f, err := q.Risk.Summary(acct); err != nil {
			return act, err
		} else if !f.MarginCall {
			break // the account is healthy again
		}
		closed, err := q.close(acct, h.sym, h.qty)
		if err != nil {
			return act, err
		}
		act.Closed += closed
	}
	for _, p := range q.Risk.Positions(acct) {
		act.Remaining += abs(p.NetQty)
	}

	// Flat with negative equity: cover the deficit from the default fund.
	if act.Remaining == 0 && q.Ledger != nil {
		f, err := q.Risk.Summary(acct)
		if err != nil {
			return act, err
		}
		if deficit := -f.Equity; deficit > 0 {
			covered, err := q.cover(ctx, acct, deficit)
			if err != nil {
				return act, err
			}
			act.Covered = covered
		}
	}
	return act, nil
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// close submits IOC orders against a position until it is flat or no more liquidity is
// available inside the band; it returns the contracts closed.
func (q *Liquidator) close(acct, sym string, pos int64) (int64, error) {
	sh, err := q.Router.For(sym)
	if err != nil {
		return 0, err
	}
	if _, err := contracts.ParseSymbol(sym); err != nil {
		return 0, err
	}
	var ref, settle int64
	var hasSettle bool
	var spec book.Spec
	if err := sh.Read(func(e *book.Engine) {
		b := e.Book(sym)
		if v, ok := b.Last(); ok {
			ref = v
		}
		settle, hasSettle = b.Settlement()
		if ref == 0 && hasSettle {
			ref = settle
		}
		spec = b.Spec() // price limits follow the settlement (contracts.SessionLimits)
	}); err != nil {
		return 0, err
	}
	if ref == 0 {
		return 0, nil // no price reference: cannot price a liquidation order yet
	}
	side, px := book.Sell, ref-spec.DynamicBand
	if pos < 0 {
		side, px = book.Buy, ref+spec.DynamicBand
	}
	if hasSettle { // stay inside the daily price limits
		px = min(max(px, settle-spec.PriceLimit), settle+spec.PriceLimit)
	}
	px = max(px, 1)
	var closed int64
	left := abs(pos)
	for left > 0 {
		qty := min(left, spec.MaxOrderQty)
		ev, err := sh.Submit(book.Command{Kind: book.CmdNewOrder, Symbol: sym, Account: acct, Side: side, Type: book.Limit, TIF: book.IOC,
			Price: px, Qty: qty, Reason: "liquidation"})
		if err != nil {
			return closed, err
		}
		var filled int64
		for _, e := range ev {
			if e.Type == book.EvTrade && (e.Account == acct || e.MakerAccount == acct) {
				filled += e.Qty
			}
		}
		closed += filled
		left -= filled
		if filled < qty {
			break // no more liquidity inside the band
		}
	}
	return closed, nil
}

// cover moves up to deficit from the account's own default-fund contribution, then FarmExc's,
// into the account's cash, and reports the amount covered.
func (q *Liquidator) cover(ctx context.Context, acct string, deficit int64) (int64, error) {
	var covered int64
	stamp := q.Now().UTC().Format("20060102T150405.000000000")
	for _, owner := range []string{acct, ledger.System} {
		if deficit <= 0 {
			break
		}
		bal, err := q.Ledger.Balance(ctx, owner, ledger.DefaultFund)
		if err != nil {
			return covered, err
		}
		amt := min(bal, deficit)
		if amt <= 0 {
			continue
		}
		if _, err := q.Ledger.Transfer(ctx, "default_fund_draw", acct+":"+owner+":"+stamp, owner, ledger.DefaultFund, acct, ledger.Cash, amt); err != nil {
			return covered, err
		}
		q.Risk.Deposit(acct, amt)
		covered += amt
		deficit -= amt
	}
	return covered, nil
}

// Run calls Pass every interval until stop is closed, reporting actions and errors.
func (q *Liquidator) Run(stop <-chan struct{}, every time.Duration, report func([]Action, error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			ctx, cancel := context.WithTimeout(context.Background(), every*10)
			acts, err := q.Pass(ctx)
			cancel()
			if len(acts) > 0 || err != nil {
				report(acts, err)
			}
		}
	}
}
