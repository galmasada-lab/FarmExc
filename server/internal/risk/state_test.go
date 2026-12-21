package risk

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/delivery"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/posting"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/session"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

var day = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func listed() []contracts.Contract {
	var out []contracts.Contract
	for _, c := range contracts.All(day, 6) {
		switch c.Product.Code {
		case "WHT", "CRN", "KCA":
			out = append(out, c)
		}
	}
	return out
}

type rig struct {
	r    *shard.Router
	risk *Engine
	post *posting.Poster
}

func newRig(t *testing.T, dir string, l *ledger.Ledger) *rig {
	t.Helper()
	g := &rig{risk: New(ledger.DefaultFees)}
	if l != nil {
		g.post = posting.New(l, 2)
	}
	r, err := shard.Open(dir, 2, listed(), refdata.Opening, shard.Options{Now: func() time.Time { return day },
		OnCommit: func(id int, e *book.Engine, a []shard.Applied) {
			if g.post != nil {
				g.post.OnCommit(id, e, a)
			}
			g.risk.OnCommit(id, e, a)
		}})
	if err != nil {
		t.Fatal(err)
	}
	g.r = r
	t.Cleanup(func() {
		r.Close()
		if g.post != nil {
			g.post.Close(5 * time.Second)
		}
	})
	return g
}

func ticks(t *testing.T, sym string, cents int64) int64 {
	c, _ := contracts.ParseSymbol(sym)
	v, err := c.Product.ToTicks(cents)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// place runs the gateway sequence: lock, check, submit.
func (g *rig) place(t *testing.T, acct, sym string, side book.Side, typ book.OrderType, cents, qty int64) ([]book.Event, error) {
	t.Helper()
	cmd := book.Command{Kind: book.CmdNewOrder, Symbol: sym, Account: acct, Side: side, Type: typ, TIF: book.GTC, Qty: qty}
	if cents > 0 {
		cmd.Price = ticks(t, sym, cents)
	}
	defer g.risk.Lock(acct)()
	if err := g.risk.CheckNew(acct, cmd); err != nil {
		return nil, err
	}
	sh, err := g.r.For(sym)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := sh.Submit(cmd)
	if err != nil {
		t.Fatal(err)
	}
	return ev, nil
}

func TestPreTradeCheck(t *testing.T) {
	g := newRig(t, t.TempDir(), nil)
	g.risk.Deposit("alice", 10_000_00) // $10,000
	g.risk.Deposit("mm-sim-1", 10_000_000_00)
	const fut = "FX-WHT-H27"
	// Wheat future: initial margin 110% × $1,250 = $1,375 per contract.
	if _, err := g.place(t, "alice", fut, book.Buy, book.Limit, 23000, 7); err != nil {
		t.Fatalf("7 contracts ($9,625 initial) refused: %v", err)
	}
	f, _ := g.risk.Summary("alice")
	if f.Initial != 7*137_500 || f.SpotReserve != 7*150 || f.Available != 10_000_00-7*137_500 {
		t.Fatalf("figures after resting buy: %+v", f)
	}
	if _, err := g.place(t, "alice", fut, book.Buy, book.Limit, 23000, 1); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("8th contract accepted: %v", err)
	}
	// A sell order does not add to the worse (buy) side, so it is accepted.
	if _, err := g.place(t, "alice", fut, book.Sell, book.Limit, 23500, 7); err != nil {
		t.Fatalf("offsetting sell refused: %v", err)
	}
	// The market maker sells into alice's bid: alice is long 7 at $230.
	if _, err := g.place(t, "mm-sim-1", fut, book.Sell, book.Limit, 23000, 7); err != nil {
		t.Fatal(err)
	}
	f, _ = g.risk.Summary("alice")
	ps := g.risk.Positions("alice")
	if len(ps) != 1 || ps[0].NetQty != 7 || ps[0].MarkCents != 23000 || ps[0].UnrealizedCents != 0 {
		t.Fatalf("positions %+v", ps)
	}
	// Maker fee $0.50 × 7; resting sell for 7 closes the position: initial stays 7 × $1,375.
	if f.Cash != 10_000_00-350 || f.Initial != 7*137_500 {
		t.Fatalf("after fill: %+v", f)
	}
	// Spot wheat: one contract is 50 t × $230 = $11,500 of cash, more than alice has.
	if _, err := g.place(t, "alice", "FX-WHT-SPOT", book.Buy, book.Limit, 23000, 1); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("unaffordable spot purchase accepted: %v", err)
	}
	// Mark moves against alice: the market maker trades lower between themselves.
	// (Within the dynamic circuit-breaker band of a quarter of the $25 daily limit.)
	if _, err := g.place(t, "mm-sim-1", fut, book.Buy, book.Limit, 22500, 1); err != nil {
		t.Fatal(err)
	}
	g.risk.Deposit("mm-sim-2", 1_000_000_00)
	if _, err := g.place(t, "mm-sim-2", fut, book.Sell, book.Limit, 22500, 1); err != nil {
		t.Fatal(err)
	}
	f, _ = g.risk.Summary("alice")
	if f.Unrealized != -7*500*50 || f.Equity != 10_000_00-350-175_000 {
		t.Fatalf("after mark-down: %+v", f)
	}
	// Equity $8,246.50 < initial $9,625: new risk is refused.
	if _, err := g.place(t, "alice", fut, book.Buy, book.Limit, 21000, 1); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("risk-increasing order accepted while under-margined: %v", err)
	}
	if _, err := g.place(t, "alice", "FX-CRN-H27", book.Sell, book.Limit, 19000, 1); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("new product accepted while under-margined: %v", err)
	}
}

func TestAmendCheck(t *testing.T) {
	g := newRig(t, t.TempDir(), nil)
	g.risk.Deposit("bob", 3_000_00)
	ev, err := g.place(t, "bob", "FX-CRN-H27", book.Sell, book.Limit, 19500, 2) // 2 × $1,100 initial
	if err != nil {
		t.Fatal(err)
	}
	id := ev[0].OrderID
	px := ticks(t, "FX-CRN-H27", 19500)
	if err := g.risk.CheckAmend("bob", "FX-CRN-H27", id, px, 3); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("amend to 3 lots ($3,300) accepted: %v", err)
	}
	if err := g.risk.CheckAmend("bob", "FX-CRN-H27", id, px, 1); err != nil {
		t.Fatalf("amend down refused: %v", err)
	}
	if err := g.risk.CheckAmend("bob", "FX-CRN-H27", 9999, px, 50); err != nil {
		t.Fatalf("unknown order should be left to the engine: %v", err)
	}
	sh, _ := g.r.For("FX-CRN-H27")
	if _, err := sh.Submit(book.Command{Kind: book.CmdReplace, Symbol: "FX-CRN-H27", Account: "bob", OrderID: id, Price: px, Qty: 1}); err != nil {
		t.Fatal(err)
	}
	if f, _ := g.risk.Summary("bob"); f.Initial != 110_000 {
		t.Fatalf("amended order not tracked: %+v", f)
	}
	if _, err := sh.Submit(book.Command{Kind: book.CmdCancel, Symbol: "FX-CRN-H27", Account: "bob", OrderID: id}); err != nil {
		t.Fatal(err)
	}
	if f, _ := g.risk.Summary("bob"); f.Initial != 0 || f.SpotReserve != 0 || f.Available != 3_000_00 {
		t.Fatalf("cancelled order still counted: %+v", f)
	}
}

// TestConcurrentEntryCannotOverspend fires many orders for one account at once: with the
// entry lock, the accepted total never exceeds the collateral.
func TestConcurrentEntryCannotOverspend(t *testing.T) {
	g := newRig(t, t.TempDir(), nil)
	g.risk.Deposit("carol", 10*137_500) // exactly 10 wheat contracts of initial margin
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := 0
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := g.place(t, "carol", "FX-WHT-H27", book.Buy, book.Limit, 22500, 1); err == nil {
				mu.Lock()
				accepted++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	f, _ := g.risk.Summary("carol")
	if accepted != 10 || f.Equity < f.Initial || f.Available < 0 {
		t.Fatalf("accepted %d orders, want exactly 10: %+v", accepted, f)
	}
}

// TestLoadMatchesLive trades randomly with ledger posting on, then loads a second risk engine
// from the ledger and the shards and checks it agrees with the live one for every account.
func TestLoadMatchesLive(t *testing.T) {
	l, err := ledger.Open(context.Background(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx := context.Background()
	g := newRig(t, t.TempDir(), l)
	if _, err := posting.CatchUp(ctx, l, g.r); err != nil {
		t.Fatal(err)
	}
	if err := g.risk.Load(ctx, l, g.r); err != nil {
		t.Fatal(err)
	}
	g.post.Start()
	accts := []string{"alice", "bob", "carol", "mm-sim-1"}
	for i, a := range accts {
		cash := int64(50_000_000_00)
		if i < 2 { // small accounts run into the pre-trade check
			cash = 100_000_00
		}
		if _, err := l.Fund(ctx, a, cash, "initial:"+a); err != nil {
			t.Fatal(err)
		}
		g.risk.Deposit(a, cash)
	}
	syms := []string{"FX-WHT-H27", "FX-WHT-SPOT", "FX-CRN-K27", "FX-KCA-H27"}
	rng := rand.New(rand.NewSource(3))
	rejected := 0
	n := 1500
	if testing.Short() {
		n = 300
	}
	settled := 0
	for i := 0; i < n; i++ {
		if i > 0 && i%(n/4) == 0 { // daily close: settlement and variation margin mid-stream
			k, err := (&session.Scheduler{Router: g.r}).EndAll()
			if err != nil {
				t.Fatal(err)
			}
			settled += k
		}
		sym := syms[rng.Intn(len(syms))]
		c, _ := contracts.ParseSymbol(sym)
		mid := refdata.Opening(c)
		px := mid + int64(rng.Intn(9)-4)*c.Product.TickCents*4
		side := book.Buy
		if rng.Intn(2) == 0 {
			side = book.Sell
		}
		typ := book.Limit
		if rng.Intn(10) == 0 {
			typ, px = book.Market, 0
		}
		ev, err := g.place(t, accts[rng.Intn(len(accts))], sym, side, typ, px, 1+int64(rng.Intn(15)))
		if err != nil {
			rejected++
			continue
		}
		if rng.Intn(4) == 0 && len(ev) > 0 && ev[0].Type == book.EvAccepted { // cancel some
			sh, _ := g.r.For(sym)
			sh.Submit(book.Command{Kind: book.CmdCancel, Symbol: sym, Account: ev[0].Account, OrderID: ev[0].OrderID})
		}
	}
	if err := g.post.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var variation int
	if err := l.DB.QueryRow(`SELECT count(*) FROM journal_entries WHERE kind = 'variation'`).Scan(&variation); err != nil {
		t.Fatal(err)
	}
	if settled == 0 || variation == 0 {
		t.Fatalf("no variation settlement happened (settled %d, entries %d)", settled, variation)
	}
	// Deliver some spot escrows (release and refund alternately); the risk engine follows.
	dv := &delivery.Service{L: l, Now: time.Now, OnMoney: func(m delivery.Movement) {
		g.risk.ApplyDelivery(m.Buyer, m.Seller, m.Symbol, m.Qty, m.PriceCents, m.NotionalCents, m.Released)
		g.risk.Deposit(m.Buyer, m.FeeRefundCents-m.AdjustmentCents)
		g.risk.Deposit(m.Seller, m.AdjustmentCents)
	}}
	delivered := 0
	for _, a := range accts {
		es, err := dv.Escrows(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		for i, es := range es {
			if es.State != delivery.Funded || es.Seller != a || i > 3 {
				continue
			}
			rc, err := dv.IssueReceipt(ctx, delivery.Receipt{Product: es.Product, Grade: "standard", Units: es.Units, Location: "sim", Warehouse: "sim", Owner: es.Seller})
			if err != nil {
				t.Fatal(err)
			}
			if err := dv.Ship(ctx, es.Seller, es.ID, rc.ID); err != nil {
				t.Fatal(err)
			}
			pass := delivered%2 == 0
			if err := dv.Inspect(ctx, "inspector", es.ID, delivery.Inspection{Passed: pass, Grade: "standard", ReportSHA256: strings.Repeat("ab", 32)}); err != nil {
				t.Fatal(err)
			}
			if pass {
				err = dv.Accept(ctx, es.Buyer, es.ID)
			} else {
				err = dv.Resolve(ctx, "admin", es.ID, false, "refund")
			}
			if err != nil {
				t.Fatal(err)
			}
			delivered++
		}
	}
	if delivered < 2 {
		t.Fatalf("only %d deliveries exercised", delivered)
	}
	loaded := New(ledger.DefaultFees)
	if err := loaded.Load(ctx, l, g.r); err != nil {
		t.Fatal(err)
	}
	trades := 0
	for _, a := range accts {
		live, err1 := g.risk.Summary(a)
		re, err2 := loaded.Summary(a)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		if live != re {
			t.Fatalf("%s: live %+v\nloaded %+v", a, live, re)
		}
		if fmt.Sprint(g.risk.Positions(a)) != fmt.Sprint(loaded.Positions(a)) {
			t.Fatalf("%s positions: live %v loaded %v", a, g.risk.Positions(a), loaded.Positions(a))
		}
		trades += len(g.risk.Positions(a))
		lb, _ := l.Balances(ctx, a)
		if lb[ledger.Cash] != live.Cash || lb[ledger.Settlement] != live.Settlement {
			t.Fatalf("%s: ledger %v, risk cash %d settlement %d", a, lb, live.Cash, live.Settlement)
		}
	}
	if trades == 0 {
		t.Fatal("no positions were built; the test exercised nothing")
	}
	if rejected == 0 {
		t.Fatal("no order was refused; the small accounts should hit their limits")
	}
	t.Logf("%d orders, %d refused by the pre-trade check", n, rejected)
}

func TestVariationAndMarginCall(t *testing.T) {
	g := newRig(t, t.TempDir(), nil)
	g.risk.Deposit("dan", 2_000_00)
	g.risk.Deposit("mm-sim-1", 10_000_000_00)
	g.risk.Deposit("mm-sim-2", 10_000_000_00)
	const fut = "FX-WHT-H27"
	// dan buys 1 wheat future at $230 (initial $1,375 of his $2,000).
	if _, err := g.place(t, "mm-sim-1", fut, book.Sell, book.Limit, 23000, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := g.place(t, "dan", fut, book.Buy, book.Limit, 23000, 1); err != nil {
		t.Fatal(err)
	}
	// Price falls $5 (the most one order may move it) and again $5, between the market makers.
	for _, px := range []int64{22500, 22000} {
		if _, err := g.place(t, "mm-sim-1", fut, book.Buy, book.Limit, px, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := g.place(t, "mm-sim-2", fut, book.Sell, book.Limit, px, 1); err != nil {
			t.Fatal(err)
		}
	}
	f, _ := g.risk.Summary("dan")
	// Equity $2,000 − $1.50 fee − $500 = $1,498.50 ≥ $1,250 maintenance: no call yet.
	if f.Equity != 2_000_00-150-50_000 || f.MarginCall {
		t.Fatalf("before close: %+v", f)
	}
	if _, err := (&session.Scheduler{Router: g.r}).EndAll(); err != nil {
		t.Fatal(err)
	}
	f, _ = g.risk.Summary("dan")
	// Only 3 contracts traded, so the settlement is their VWAP, $225 (session.MethodThinVWAP), not
	// the last trade. Variation settlement moved the $250 loss to it into cash.
	if f.Cash != 2_000_00-150-25_000 || f.Unrealized != 0 || f.Equity != 2_000_00-150-25_000 {
		t.Fatalf("after close: %+v", f)
	}
	ps := g.risk.Positions("dan")
	if len(ps) != 1 || ps[0].MarkCents != 22500 || ps[0].UnrealizedCents != 0 {
		t.Fatalf("positions after close: %+v", ps)
	}
	// Next session the price drops to $215: equity $1,248.50 < $1,250 → margin call.
	for _, px := range []int64{22000, 21500} {
		if _, err := g.place(t, "mm-sim-1", fut, book.Buy, book.Limit, px, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := g.place(t, "mm-sim-2", fut, book.Sell, book.Limit, px, 1); err != nil {
			t.Fatal(err)
		}
	}
	f, _ = g.risk.Summary("dan")
	if !f.MarginCall || f.PositionMaintenance != 125_000 {
		t.Fatalf("no margin call: %+v", f)
	}
	calls, err := g.risk.MarginCalls()
	if err != nil || len(calls) != 1 || calls[0] != "dan" {
		t.Fatalf("margin calls %v %v", calls, err)
	}
	// Under a margin call dan can still close out.
	if _, err := g.place(t, "dan", fut, book.Sell, book.Limit, 21500, 1); err != nil {
		t.Fatalf("closing order refused: %v", err)
	}
}

func TestPositionLimitsAndLargeTrader(t *testing.T) {
	g := newRig(t, t.TempDir(), nil)
	g.risk.Now = func() time.Time { return day }
	var reports []LargeTrader
	g.risk.OnLargeTrader = func(lt LargeTrader) { reports = append(reports, lt) }
	g.risk.Deposit("big", 1_000_000_000_00)
	g.risk.Deposit("mm-sim-1", 1_000_000_000_00)
	const fut = "FX-CRN-H27" // grains: 2,000 single month, 600 spot month, report 50
	if _, err := g.place(t, "big", fut, book.Buy, book.Limit, 19000, 2_001); !errors.Is(err, ErrPositionLimit) {
		t.Fatalf("over the single-month limit: %v", err)
	}
	if _, err := g.place(t, "big", "FX-CRN-SPOT", book.Buy, book.Limit, 19000, 601); !errors.Is(err, ErrPositionLimit) {
		t.Fatalf("over the spot-month limit: %v", err)
	}
	// Open orders count: 1,500 resting + 600 more is over 2,000.
	if _, err := g.place(t, "big", fut, book.Buy, book.Limit, 18500, 1_500); err != nil {
		t.Fatal(err)
	}
	if _, err := g.place(t, "big", fut, book.Buy, book.Limit, 18500, 600); !errors.Is(err, ErrPositionLimit) {
		t.Fatalf("open orders not counted: %v", err)
	}
	// The market maker sells 60 into the bid: big is now long 60 ≥ 50 → one large-trader report;
	// the exempt market maker gets none.
	if _, err := g.place(t, "mm-sim-1", fut, book.Sell, book.Limit, 18500, 60); err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || reports[0].Account != "big" || reports[0].Position != 60 || reports[0].ProductPosition != 60 || reports[0].Level != 50 {
		t.Fatalf("reports %+v", reports)
	}
	// Reducing orders pass even at the limit; the market maker is exempt.
	if _, err := g.place(t, "big", fut, book.Sell, book.Limit, 19500, 60); err != nil {
		t.Fatalf("reducing order refused: %v", err)
	}
	if _, err := g.place(t, "mm-sim-1", fut, book.Sell, book.Limit, 19500, 2_500); err != nil {
		t.Fatalf("market maker limited: %v", err)
	}
}
