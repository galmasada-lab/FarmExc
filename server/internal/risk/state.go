package risk

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// ErrInsufficient is wrapped by pre-trade rejections.
var ErrInsufficient = errors.New("insufficient collateral")

// ErrPositionLimit is wrapped when an order could take an account past a position limit
// (contracts.PositionLimits).
var ErrPositionLimit = errors.New("position limit")

// LargeTrader is a position that reached the product's reportable level.
type LargeTrader struct {
	Account, Symbol string
	TradeID         uint64
	TS              int64 // engine command time, Unix nanoseconds
	Position        int64 // net contracts in Symbol after the trade
	ProductPosition int64 // net contracts across all futures months of the product (0 for spot)
	Level           int64
}

// LimitExempt reports whether an account is exempt from position limits and large-trader
// reports: FarmExc's own simulated market maker (labelled liquidity provider) and system account.
func LimitExempt(account string) bool {
	return strings.HasPrefix(account, "mm-sim-") || account == ledger.System
}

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
	mu     sync.Mutex // guards the fields below
	cash   int64
	settle int64
	pos    map[string]int64 // net contracts
	cost   map[string]int64 // Σ signed qty × price cents per unit
	orders map[orderKey]*order
}

// Engine keeps every account's positions, open orders and paper cash in memory, updated from
// committed engine events, and answers pre-trade checks.
//
// Locking: each account has its own lock, so checks for different accounts run in parallel.
// mu guards only the account map and marksMu only the marks; both are leaf locks, taken after an
// account lock (never the other way round), and never held while taking an account lock.
type Engine struct {
	Fees ledger.FeeSchedule
	// Now is the clock for position limits (a futures month's tighter spot-month limit starts on
	// the first day of its delivery month); nil = time.Now.
	Now func() time.Time
	// OnLargeTrader, if set, is called from the shard goroutine (it must not block) when a trade
	// takes an account's position in a contract, or across a product's futures months, to the
	// reportable level or beyond.
	OnLargeTrader func(LargeTrader)

	mu      sync.RWMutex
	accts   map[string]*account
	marksMu sync.RWMutex
	marks   map[string]int64 // cents per unit: last trade since the session end, else settlement
}

// New creates an empty risk engine.
func New(fees ledger.FeeSchedule) *Engine {
	return &Engine{Fees: fees, accts: map[string]*account{}, marks: map[string]int64{}}
}

func newAccount() *account {
	return &account{pos: map[string]int64{}, cost: map[string]int64{}, orders: map[orderKey]*order{}}
}

// acct returns the account (created if new). The caller locks a.mu itself.
func (e *Engine) acct(name string) *account {
	e.mu.RLock()
	a := e.accts[name]
	e.mu.RUnlock()
	if a != nil {
		return a
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if a = e.accts[name]; a == nil {
		a = newAccount()
		e.accts[name] = a
	}
	return a
}

// with runs fn with the account locked.
func (e *Engine) with(name string, fn func(a *account)) {
	a := e.acct(name)
	a.mu.Lock()
	defer a.mu.Unlock()
	fn(a)
}

func (e *Engine) setMark(sym string, cents int64) {
	e.marksMu.Lock()
	e.marks[sym] = cents
	e.marksMu.Unlock()
}

// symbols caches parsed contract symbols (parsing is on the pre-trade hot path).
var symbols sync.Map // string -> contracts.Contract

func parse(sym string) (contracts.Contract, error) {
	if v, ok := symbols.Load(sym); ok {
		return v.(contracts.Contract), nil
	}
	c, err := contracts.ParseSymbol(sym)
	if err == nil {
		symbols.Store(sym, c)
	}
	return c, err
}

func product(sym string) (contracts.Contract, bool) {
	c, err := parse(sym)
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
				// The mark is the last trade if there was one since the last session end, else the
				// settlement (which need not equal the last trade: see session.Decide).
				switch {
				case b.HasLast && (b.SessQty > 0 || !b.HasSettle):
					bi.mark = c.Product.ToCents(b.Last)
				case b.HasSettle:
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
	accts := map[string]*account{}
	get := func(name string) *account {
		if accts[name] == nil {
			accts[name] = newAccount()
		}
		return accts[name]
	}
	marks := map[string]int64{}
	for owner, kinds := range bals {
		if owner == ledger.System {
			continue
		}
		a := get(owner)
		a.cash, a.settle = kinds[ledger.Cash], kinds[ledger.Settlement]
	}
	for _, h := range hs {
		a := get(h.Account)
		a.pos[h.Symbol], a.cost[h.Symbol] = h.NetQty, h.CostTicks
	}
	for _, b := range books {
		if b.mark > 0 {
			marks[b.sym] = b.mark
		}
		for _, o := range b.orders {
			get(o.Account).orders[orderKey{b.sym, o.ID}] = &order{side: o.Side, typ: o.Type, price: o.Price, qty: o.Qty, filled: o.Filled}
		}
	}
	e.mu.Lock()
	e.accts = accts
	e.mu.Unlock()
	e.marksMu.Lock()
	e.marks = marks
	e.marksMu.Unlock()
	return nil
}

// Deposit credits paper money issued to an account (after the ledger recorded it).
func (e *Engine) Deposit(name string, cents int64) {
	e.with(name, func(a *account) { a.cash += cents })
}

// OnCommit is the shard hook: it applies committed events (orders, fills, session ends).
func (e *Engine) OnCommit(_ int, _ *book.Engine, applied []shard.Applied) {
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
			e.with(ev.Account, func(a *account) {
				a.orders[orderKey{ev.Symbol, ev.OrderID}] = &order{side: cmd.Side, typ: cmd.Type, price: cmd.Price, qty: ev.Qty}
			})
		}
	case book.EvAmended:
		e.with(ev.Account, func(a *account) {
			if o := a.orders[orderKey{ev.Symbol, ev.OrderID}]; o != nil {
				o.price, o.qty = ev.Price, ev.Qty
			}
		})
	case book.EvTriggered:
		e.with(ev.Account, func(a *account) {
			if o := a.orders[orderKey{ev.Symbol, ev.OrderID}]; o != nil {
				if o.typ == book.Stop {
					o.typ = book.Market
				} else {
					o.typ = book.Limit
				}
			}
		})
	case book.EvCancelled:
		e.with(ev.Account, func(a *account) { delete(a.orders, orderKey{ev.Symbol, ev.OrderID}) })
	case book.EvTrade:
		c, ok := product(ev.Symbol)
		if !ok {
			return
		}
		p := c.Product
		px := p.ToCents(ev.Price)
		e.setMark(ev.Symbol, px)
		buyer, seller := ev.Account, ev.MakerAccount
		bid, sid := ev.OrderID, ev.MakerID
		if ev.TakerSide == book.Sell {
			buyer, seller, bid, sid = seller, buyer, sid, bid
		}
		var reports []LargeTrader
		for _, leg := range []struct {
			name string
			id   uint64
			sign int64
		}{{buyer, bid, 1}, {seller, sid, -1}} {
			e.with(leg.name, func(a *account) {
				before, beforeAll := a.pos[ev.Symbol], a.productPos(c)
				a.pos[ev.Symbol] += leg.sign * ev.Qty
				if e.OnLargeTrader != nil && !LimitExempt(leg.name) {
					lvl := p.Limits().Report
					after, afterAll := a.pos[ev.Symbol], a.productPos(c)
					if absI(before) < lvl && absI(after) >= lvl || !c.IsSpot() && absI(beforeAll) < lvl && absI(afterAll) >= lvl {
						reports = append(reports, LargeTrader{Account: leg.name, Symbol: ev.Symbol, TradeID: ev.TradeID, TS: cmd.TS,
							Position: after, ProductPosition: afterAll, Level: lvl})
					}
				}
				a.cost[ev.Symbol] += leg.sign * ev.Qty * px
				k := orderKey{ev.Symbol, leg.id}
				if o := a.orders[k]; o != nil {
					o.filled += ev.Qty
					if o.filled >= o.qty {
						delete(a.orders, k)
					}
				}
				if leg.name == ev.Account {
					a.cash -= e.Fees.TakerCents * ev.Qty
				} else {
					a.cash -= e.Fees.MakerCents * ev.Qty
				}
				if c.IsSpot() && leg.sign == 1 {
					n := p.NotionalCents(ev.Price, ev.Qty)
					a.cash -= n
					a.settle += n
				}
			})
		}
		for _, r := range reports {
			e.OnLargeTrader(r)
		}
	case book.EvSessionEnded:
		c, ok := product(ev.Symbol)
		if !ok || ev.Price <= 0 {
			return
		}
		px := c.Product.ToCents(ev.Price)
		e.setMark(ev.Symbol, px)
		if c.IsSpot() {
			return
		}
		// Daily variation settlement (mirrors ledger.settle): profit or loss since the cost basis
		// moves into cash and the basis becomes position × settlement.
		for _, a := range e.all() {
			a.mu.Lock()
			if cost, ok := a.cost[ev.Symbol]; ok {
				delta := a.pos[ev.Symbol]*px - cost
				a.cash += delta * c.Product.Size
				a.cost[ev.Symbol] = cost + delta
			}
			a.mu.Unlock()
		}
	}
}

// all returns every account (a snapshot of the map).
func (e *Engine) all() map[string]*account {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make(map[string]*account, len(e.accts))
	for k, v := range e.accts {
		out[k] = v
	}
	return out
}

// Lock serialises order entry for one account: hold it across Check and Submit so two
// concurrent orders cannot both use the same collateral. It returns the unlock function.
func (e *Engine) Lock(account string) func() {
	a := e.acct(account)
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
	e.marksMu.RLock()
	m, ok := e.marks[sym]
	e.marksMu.RUnlock()
	if ok {
		return m
	}
	if o != nil && o.price > 0 {
		return p.ToCents(o.price)
	}
	return 0
}

// figures computes an account's numbers with an optional hypothetical order change applied.
// Caller holds a.mu.
func (e *Engine) figures(a *account, change map[orderKey]*order) (Figures, error) {
	return e.figuresOpt(a, change, true)
}

// figuresOpt computes figures; withCall=false skips the positions-only margin (margin call),
// which the pre-trade check does not need.
func (e *Engine) figuresOpt(a *account, change map[orderKey]*order, withCall bool) (Figures, error) {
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
	if withCall {
		if f.PositionMaintenance, err = Maintenance(held); err != nil {
			return f, err
		}
	}
	if f.Initial, err = Initial(f.Maintenance); err != nil {
		return f, err
	}
	f.Equity = f.Cash + f.Settlement + f.Unrealized
	f.Available = min(f.Equity-f.Initial, f.Cash-f.SpotReserve)
	f.MarginCall = withCall && f.Equity < f.PositionMaintenance
	return f, nil
}

// MarginCalls lists accounts whose equity is below the maintenance margin of their positions.
func (e *Engine) MarginCalls() ([]string, error) {
	var out []string
	for name, a := range e.all() {
		a.mu.Lock()
		f, err := e.figures(a, nil)
		a.mu.Unlock()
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
	a := e.acct(account)
	a.mu.Lock()
	defer a.mu.Unlock()
	return e.figures(a, nil)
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
	a := e.acct(account)
	a.mu.Lock()
	defer a.mu.Unlock()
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
	a := e.acct(account)
	a.mu.Lock()
	defer a.mu.Unlock()
	post, err := e.figuresOpt(a, change, false)
	if err != nil {
		return err
	}
	if post.Equity-post.Initial >= 0 && post.Cash-post.SpotReserve >= 0 {
		return nil // affordable: no need to compare with the current figures
	}
	now, err := e.figuresOpt(a, nil, false)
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

// productPos is the net position across all futures months of c's product (0 for spot).
// Caller holds a.mu.
func (a *account) productPos(c contracts.Contract) int64 {
	if c.IsSpot() {
		return 0
	}
	var n int64
	for sym, q := range a.pos {
		if k, ok := product(sym); ok && !k.IsSpot() && k.Product.Code == c.Product.Code {
			n += q
		}
	}
	return n
}

func absI(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// checkLimits refuses an order that, if it and every open order on the same side filled, would
// take the account past the contract's limit (spot month or single month) or the product's
// all-months limit. Orders that only reduce a position always pass.
func (e *Engine) checkLimits(account, sym string, side book.Side, addQty int64, skip orderKey) error {
	if LimitExempt(account) || addQty <= 0 {
		return nil
	}
	c, ok := product(sym)
	if !ok {
		return nil
	}
	lim := c.Product.Limits()
	a := e.acct(account)
	a.mu.Lock()
	defer a.mu.Unlock()
	sign := int64(side)
	open := func(match func(contracts.Contract) bool) int64 {
		var n int64
		for k, o := range a.orders {
			if k == skip || o.side != side {
				continue
			}
			if kc, ok := product(k.sym); ok && match(kc) {
				n += o.qty - o.filled
			}
		}
		return n
	}
	one := sign*a.pos[sym] + open(func(k contracts.Contract) bool { return k.Symbol == sym }) + addQty
	if l := c.LimitFor(e.now()); one > l && addQty > 0 && sign*a.pos[sym]+addQty > 0 {
		kind := "single-month"
		if c.InSpotMonth(e.now()) {
			kind = "spot-month"
		}
		return fmt.Errorf("%w: %s %s limit is %d contracts; this order with your position and open %s orders could reach %d",
			ErrPositionLimit, sym, kind, l, side, one)
	}
	if c.IsSpot() {
		return nil
	}
	same := func(k contracts.Contract) bool { return !k.IsSpot() && k.Product.Code == c.Product.Code }
	all := sign*a.productPos(c) + open(same) + addQty
	if all > lim.AllMonths && sign*a.productPos(c)+addQty > 0 {
		return fmt.Errorf("%w: %s all-months limit is %d contracts net; this order with your positions and open %s orders could reach %d",
			ErrPositionLimit, c.Product.Code, lim.AllMonths, side, all)
	}
	return nil
}

// CheckNew decides whether a new order may be submitted. Hold Lock(account) across CheckNew
// and the submission.
func (e *Engine) CheckNew(account string, cmd book.Command) error {
	if cmd.Qty <= 0 {
		return nil // the engine rejects it
	}
	if err := e.checkLimits(account, cmd.Symbol, cmd.Side, cmd.Qty, orderKey{}); err != nil {
		return err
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
	a := e.acct(account)
	a.mu.Lock()
	o := a.orders[orderKey{symbol, id}]
	var n order
	if o != nil {
		n = *o
	}
	a.mu.Unlock()
	if o == nil || qty <= n.filled {
		return nil
	}
	if qty > n.qty {
		if err := e.checkLimits(account, symbol, n.side, qty-n.filled, orderKey{symbol, id}); err != nil {
			return err
		}
	}
	n.price, n.qty = price, qty
	return e.check(account, map[orderKey]*order{{symbol, id}: &n})
}

// ApplyDelivery applies a finished spot escrow (mirrors the ledger): the buyer's escrowed cash
// goes to the seller (release) or back to the buyer (refund), and both spot positions close.
func (e *Engine) ApplyDelivery(buyer, seller, symbol string, qty, priceCents, notionalCents int64, released bool) {
	e.with(buyer, func(b *account) {
		b.settle -= notionalCents
		if !released {
			b.cash += notionalCents
		}
		b.pos[symbol] -= qty
		b.cost[symbol] -= qty * priceCents
	})
	e.with(seller, func(s *account) {
		if released {
			s.cash += notionalCents
		}
		s.pos[symbol] += qty
		s.cost[symbol] += qty * priceCents
	})
}
