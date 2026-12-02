package risk

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// ErrInsufficient is wrapped by pre-trade rejections.
var ErrInsufficient = errors.New("insufficient collateral")

type orderKey struct {
	sym string
	id  uint64
}

type order struct {
	side   book.Side
	typ    book.OrderType
	price  int64 // ticks; 0 for market and stop-market orders
	qty    int64
	filled int64
}

type account struct {
	entry  sync.Mutex // serialises one account's check-then-submit
	cash   int64
	settle int64
	pos    map[string]int64 // net contracts
	cost   map[string]int64 // Σ signed qty × price cents per unit
	orders map[orderKey]*order
}

// Engine keeps every account's positions, open orders and paper cash in memory, updated from
// committed engine events, and answers pre-trade checks.
type Engine struct {
	Fees ledger.FeeSchedule

	mu    sync.Mutex
	accts map[string]*account
	marks map[string]int64 // cents per unit: last trade, else settlement
}

// New creates an empty risk engine.
func New(fees ledger.FeeSchedule) *Engine {
	return &Engine{Fees: fees, accts: map[string]*account{}, marks: map[string]int64{}}
}

func (e *Engine) acct(name string) *account {
	a := e.accts[name]
	if a == nil {
		a = &account{pos: map[string]int64{}, cost: map[string]int64{}, orders: map[orderKey]*order{}}
		e.accts[name] = a
	}
	return a
}

func product(sym string) (contracts.Contract, bool) {
	c, err := contracts.ParseSymbol(sym)
	return c, err == nil
}

// Load initialises the engine from the ledger (cash, escrow, positions and cost, which are
// complete once the ledger has caught up with the journal) and from the shards (open orders and
// marks). Call it after posting.CatchUp and before serving.
func (e *Engine) Load(ctx context.Context, l *ledger.Ledger, r *shard.Router) error {
	bals, err := l.AllBalances(ctx)
	if err != nil {
		return err
	}
	hs, err := l.Holdings(ctx)
	if err != nil {
		return err
	}
	type bookInfo struct {
		sym    string
		mark   int64
		orders []book.OrderState
	}
	var books []bookInfo
	for _, s := range r.Shards {
		err := s.Read(func(en *book.Engine) {
			snap := en.Snapshot()
			for _, b := range snap.Books {
				c, ok := product(b.Spec.Symbol)
				if !ok {
					continue
				}
				bi := bookInfo{sym: b.Spec.Symbol}
				if b.HasLast {
					bi.mark = c.Product.ToCents(b.Last)
				} else if b.HasSettle {
					bi.mark = c.Product.ToCents(b.Settle)
				}
				bi.orders = append(append(append(bi.orders, b.Bids...), b.Asks...), b.Stops...)
				books = append(books, bi)
			}
		})
		if err != nil {
			return err
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.accts = map[string]*account{}
	e.marks = map[string]int64{}
	for owner, kinds := range bals {
		if owner == ledger.System {
			continue
		}
		a := e.acct(owner)
		a.cash, a.settle = kinds[ledger.Cash], kinds[ledger.Settlement]
	}
	for _, h := range hs {
		a := e.acct(h.Account)
		a.pos[h.Symbol], a.cost[h.Symbol] = h.NetQty, h.CostTicks
	}
	for _, b := range books {
		if b.mark > 0 {
			e.marks[b.sym] = b.mark
		}
		for _, o := range b.orders {
			e.acct(o.Account).orders[orderKey{b.sym, o.ID}] = &order{side: o.Side, typ: o.Type, price: o.Price, qty: o.Qty, filled: o.Filled}
		}
	}
	return nil
}

// Deposit credits paper money issued to an account (after the ledger recorded it).
func (e *Engine) Deposit(account string, cents int64) {
	e.mu.Lock()
	e.acct(account).cash += cents
	e.mu.Unlock()
}

// OnCommit is the shard hook: it applies committed events (orders, fills, session ends).
func (e *Engine) OnCommit(_ int, _ *book.Engine, applied []shard.Applied) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, ap := range applied {
		for _, ev := range ap.Events {
			e.apply(ap.Cmd, ev)
		}
	}
}

func (e *Engine) apply(cmd book.Command, ev book.Event) {
	switch ev.Type {
	case book.EvAccepted:
		if cmd.Kind == book.CmdNewOrder {
			e.acct(ev.Account).orders[orderKey{ev.Symbol, ev.OrderID}] = &order{side: cmd.Side, typ: cmd.Type, price: cmd.Price, qty: ev.Qty}
		}
	case book.EvAmended:
		if o := e.acct(ev.Account).orders[orderKey{ev.Symbol, ev.OrderID}]; o != nil {
			o.price, o.qty = ev.Price, ev.Qty
		}
	case book.EvTriggered:
		if o := e.acct(ev.Account).orders[orderKey{ev.Symbol, ev.OrderID}]; o != nil {
			if o.typ == book.Stop {
				o.typ = book.Market
			} else {
				o.typ = book.Limit
			}
		}
	case book.EvCancelled:
		delete(e.acct(ev.Account).orders, orderKey{ev.Symbol, ev.OrderID})
	case book.EvTrade:
		c, ok := product(ev.Symbol)
		if !ok {
			return
		}
		p := c.Product
		px := p.ToCents(ev.Price)
		e.marks[ev.Symbol] = px
		buyer, seller := ev.Account, ev.MakerAccount
		bid, sid := ev.OrderID, ev.MakerID
		if ev.TakerSide == book.Sell {
			buyer, seller, bid, sid = seller, buyer, sid, bid
		}
		for _, leg := range []struct {
			name string
			id   uint64
			sign int64
		}{{buyer, bid, 1}, {seller, sid, -1}} {
			a := e.acct(leg.name)
			a.pos[ev.Symbol] += leg.sign * ev.Qty
			a.cost[ev.Symbol] += leg.sign * ev.Qty * px
			k := orderKey{ev.Symbol, leg.id}
			if o := a.orders[k]; o != nil {
				o.filled += ev.Qty
				if o.filled >= o.qty {
					delete(a.orders, k)
				}
			}
		}
		e.acct(ev.Account).cash -= e.Fees.TakerCents * ev.Qty
		e.acct(ev.MakerAccount).cash -= e.Fees.MakerCents * ev.Qty
		if c.IsSpot() {
			n := p.NotionalCents(ev.Price, ev.Qty)
			b := e.acct(buyer)
			b.cash -= n
			b.settle += n
		}
	case book.EvSessionEnded:
		c, ok := product(ev.Symbol)
		if !ok || ev.Price <= 0 {
			return
		}
		px := c.Product.ToCents(ev.Price)
		e.marks[ev.Symbol] = px
		if c.IsSpot() {
			return
		}
		// Daily variation settlement (mirrors ledger.settle): profit or loss since the cost basis
		// moves into cash and the basis becomes position × settlement.
		for _, a := range e.accts {
			cost, ok := a.cost[ev.Symbol]
			if !ok {
				continue
			}
			delta := a.pos[ev.Symbol]*px - cost
			a.cash += delta * c.Product.Size
			a.cost[ev.Symbol] = cost + delta
		}
	}
}

// Lock serialises order entry for one account: hold it across Check and Submit so two
// concurrent orders cannot both use the same collateral. It returns the unlock function.
func (e *Engine) Lock(account string) func() {
	e.mu.Lock()
	a := e.acct(account)
	e.mu.Unlock()
	a.entry.Lock()
	return a.entry.Unlock
}

// Figures are an account's risk numbers in cents.
type Figures struct {
	Cash, Settlement, Unrealized, Equity int64
	Maintenance, Initial                 int64
	SpotReserve                          int64 // cash held back for open spot buy orders and fees
	Available                            int64 // equity − initial margin, capped by cash − spot reserve
	// PositionMaintenance is maintenance margin on positions alone (open orders can be
	// cancelled); equity below it is a margin call.
	PositionMaintenance int64
	MarginCall          bool
}

func (e *Engine) markOf(sym string, p contracts.Product, o *order) int64 {
	if m, ok := e.marks[sym]; ok {
		return m
	}
	if o != nil && o.price > 0 {
		return p.ToCents(o.price)
	}
	return 0
}

// figures computes an account's numbers with an optional hypothetical order change applied.
// Caller holds e.mu.
func (e *Engine) figures(a *account, change map[orderKey]*order) (Figures, error) {
	f := Figures{Cash: a.cash, Settlement: a.settle}
	legs := map[string]*Leg{}
	leg := func(sym string) *Leg {
		l := legs[sym]
		if l == nil {
			l = &Leg{Symbol: sym}
			legs[sym] = l
		}
		return l
	}
	for sym, q := range a.pos {
		c, ok := product(sym)
		if !ok {
			continue
		}
		p := c.Product
		v, ok1 := mulAll(q, e.markOf(sym, p, nil), p.Size)
		cost, ok2 := mul(a.cost[sym], p.Size)
		if !ok1 || !ok2 {
			return f, ErrOverflow
		}
		f.Unrealized += v - cost
		if q != 0 {
			leg(sym).Pos = q
		}
	}
	orders := make(map[orderKey]*order, len(a.orders)+len(change))
	for k, o := range a.orders {
		orders[k] = o
	}
	for k, o := range change {
		if o == nil {
			delete(orders, k)
		} else {
			orders[k] = o
		}
	}
	for k, o := range orders {
		c, ok := product(k.sym)
		if !ok {
			continue
		}
		p := c.Product
		rem := o.qty - o.filled
		if rem <= 0 {
			continue
		}
		l := leg(k.sym)
		if o.side == book.Buy {
			l.OpenBuy += rem
		} else {
			l.OpenSell += rem
		}
		fee, ok := mul(rem, max(e.Fees.TakerCents, e.Fees.MakerCents))
		if !ok {
			return f, ErrOverflow
		}
		f.SpotReserve += fee
		if c.IsSpot() && o.side == book.Buy {
			px := p.ToCents(o.price)
			if o.price == 0 || o.typ == book.Market || o.typ == book.Stop { // worst fill: the daily limit
				px = e.markOf(k.sym, p, o) + p.LimitCents
			}
			n, ok := mulAll(rem, px, p.Size)
			if !ok {
				return f, ErrOverflow
			}
			f.SpotReserve += n
		}
	}
	list := make([]Leg, 0, len(legs))
	var held []Leg
	for _, l := range legs {
		list = append(list, *l)
		if l.Pos != 0 {
			held = append(held, Leg{Symbol: l.Symbol, Pos: l.Pos})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Symbol < list[j].Symbol })
	sort.Slice(held, func(i, j int) bool { return held[i].Symbol < held[j].Symbol })
	var err error
	if f.Maintenance, err = Maintenance(list); err != nil {
		return f, err
	}
	if f.PositionMaintenance, err = Maintenance(held); err != nil {
		return f, err
	}
	if f.Initial, err = Initial(f.Maintenance); err != nil {
		return f, err
	}
	f.Equity = f.Cash + f.Settlement + f.Unrealized
	f.Available = min(f.Equity-f.Initial, f.Cash-f.SpotReserve)
	f.MarginCall = f.Equity < f.PositionMaintenance
	return f, nil
}

// MarginCalls lists accounts whose equity is below the maintenance margin of their positions.
func (e *Engine) MarginCalls() ([]string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for name, a := range e.accts {
		f, err := e.figures(a, nil)
		if err != nil {
			return nil, err
		}
		if f.MarginCall {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// Summary returns an account's current figures.
func (e *Engine) Summary(account string) (Figures, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.figures(e.acct(account), nil)
}

// Position is a net position with its mark and unrealised profit or loss.
type Position struct {
	Symbol          string
	NetQty          int64
	MarkCents       int64
	UnrealizedCents int64
}

// Positions returns the account's non-zero positions by symbol.
func (e *Engine) Positions(account string) []Position {
	e.mu.Lock()
	defer e.mu.Unlock()
	a := e.acct(account)
	var out []Position
	for sym, q := range a.pos {
		c, ok := product(sym)
		if !ok || q == 0 {
			continue
		}
		m := e.markOf(sym, c.Product, nil)
		out = append(out, Position{Symbol: sym, NetQty: q, MarkCents: m, UnrealizedCents: q*m*c.Product.Size - a.cost[sym]*c.Product.Size})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out
}

func money(c int64) string {
	neg := c < 0
	if neg {
		c = -c
	}
	s := "$" + strconv.FormatInt(c/100, 10) + "." + fmt.Sprintf("%02d", c%100)
	if neg {
		return "-" + s
	}
	return s
}

// check accepts a change unless the account would lack collateral. A change that does not
// increase initial margin or the spot reserve is always accepted, so positions can be reduced.
func (e *Engine) check(account string, change map[orderKey]*order) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	a := e.acct(account)
	now, err := e.figures(a, nil)
	if err != nil {
		return err
	}
	post, err := e.figures(a, change)
	if err != nil {
		return err
	}
	if post.Initial <= now.Initial && post.SpotReserve-now.SpotReserve <= e.feeDelta(a, change) {
		return nil // risk-reducing or neutral
	}
	if post.Equity-post.Initial < 0 {
		return fmt.Errorf("%w: initial margin %s would exceed equity %s", ErrInsufficient, money(post.Initial), money(post.Equity))
	}
	if post.Cash-post.SpotReserve < 0 {
		return fmt.Errorf("%w: open spot purchases and fees need %s cash, account has %s", ErrInsufficient, money(post.SpotReserve), money(post.Cash))
	}
	return nil
}

// feeDelta is the change in the fee reserve alone (fees are not risk; a reducing order still
// reserves its fee).
func (e *Engine) feeDelta(a *account, change map[orderKey]*order) int64 {
	per := max(e.Fees.TakerCents, e.Fees.MakerCents)
	var d int64
	for k, o := range change {
		if old := a.orders[k]; old != nil {
			d -= (old.qty - old.filled) * per
		}
		if o != nil {
			d += (o.qty - o.filled) * per
		}
	}
	return d
}

// CheckNew decides whether a new order may be submitted. Hold Lock(account) across CheckNew
// and the submission.
func (e *Engine) CheckNew(account string, cmd book.Command) error {
	if cmd.Qty <= 0 {
		return nil // the engine rejects it
	}
	// A key that cannot clash with a real order id.
	k := orderKey{cmd.Symbol, 0}
	price := cmd.Price
	if cmd.Type == book.Stop {
		price = 0
	}
	return e.check(account, map[orderKey]*order{k: {side: cmd.Side, typ: cmd.Type, price: price, qty: cmd.Qty}})
}

// CheckAmend decides whether an open order may be amended to price (ticks) and total qty.
// Unknown orders pass (the engine rejects them).
func (e *Engine) CheckAmend(account, symbol string, id uint64, price, qty int64) error {
	e.mu.Lock()
	a := e.acct(account)
	o := a.orders[orderKey{symbol, id}]
	var n order
	if o != nil {
		n = *o
	}
	e.mu.Unlock()
	if o == nil || qty <= n.filled {
		return nil
	}
	n.price, n.qty = price, qty
	return e.check(account, map[orderKey]*order{{symbol, id}: &n})
}

// ApplyDelivery applies a finished spot escrow (mirrors the ledger): the buyer's escrowed cash
// goes to the seller (release) or back to the buyer (refund), and both spot positions close.
func (e *Engine) ApplyDelivery(buyer, seller, symbol string, qty, priceCents, notionalCents int64, released bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, s := e.acct(buyer), e.acct(seller)
	b.settle -= notionalCents
	if released {
		s.cash += notionalCents
	} else {
		b.cash += notionalCents
	}
	b.pos[symbol] -= qty
	b.cost[symbol] -= qty * priceCents
	s.pos[symbol] += qty
	s.cost[symbol] += qty * priceCents
}
