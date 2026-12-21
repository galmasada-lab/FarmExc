package book

import "sort"

// ids is shared by all books of one engine so order and trade IDs are globally unique.
type ids struct {
	order, trade uint64
}

// Book is the order book and matcher for one instrument. It is not safe for
// concurrent use; the engine drives each book from a single goroutine.
type Book struct {
	spec   Spec
	bids   *ladder
	asks   *ladder
	orders map[uint64]*Order // resting orders
	stops  stopBook          // untriggered stops
	status Status

	settle    int64
	hasSettle bool
	last      int64
	hasLast   bool

	// Session volume for the settlement price (volume-weighted average of the session's trades).
	sessQty   int64
	sessTicks int64 // Σ price ticks × qty

	prio uint64 // time priority counter
	ids  *ids
	cmd  uint64 // current command sequence
	out  []Event
}

func newBook(spec Spec, g *ids) *Book {
	if spec.MaxOrderQty <= 0 || spec.MaxOrderQty > MaxQty {
		spec.MaxOrderQty = MaxQty
	}
	b := &Book{spec: spec, bids: newLadder(Buy), asks: newLadder(Sell), orders: make(map[uint64]*Order), stops: newStopBook(), ids: g}
	if spec.Settlement > 0 {
		b.settle, b.hasSettle = spec.Settlement, true
	}
	return b
}

func (b *Book) side(s Side) *ladder {
	if s == Buy {
		return b.bids
	}
	return b.asks
}

func (b *Book) emit(e Event) {
	e.Seq = b.cmd
	e.Symbol = b.spec.Symbol
	b.out = append(b.out, e)
}

func (b *Book) reject(o *Order, reason string) {
	b.emit(Event{Type: EvRejected, OrderID: o.ID, Account: o.Account, Reason: reason})
}

func (b *Book) cancelRemainder(o *Order, reason string) {
	if r := o.Remaining(); r > 0 {
		b.emit(Event{Type: EvCancelled, OrderID: o.ID, Account: o.Account, Qty: r, Reason: reason})
	}
}

// limitBounds returns the hard daily price limits.
func (b *Book) limitBounds() (lo, hi int64, ok bool) {
	if b.spec.PriceLimit <= 0 || !b.hasSettle {
		return 0, 0, false
	}
	lo = b.settle - b.spec.PriceLimit
	if lo < 1 {
		lo = 1
	}
	return lo, b.settle + b.spec.PriceLimit, true
}

func (b *Book) reference() (int64, bool) {
	if b.hasLast {
		return b.last, true
	}
	if b.hasSettle {
		return b.settle, true
	}
	return 0, false
}

func (b *Book) validate(o *Order) string {
	if o.TIF == 0 {
		o.TIF = GTC // default; market orders are forced to IOC below
	}
	switch {
	case o.Side != Buy && o.Side != Sell:
		return "invalid side"
	case o.Qty <= 0:
		return "quantity must be positive"
	case o.Qty > b.spec.MaxOrderQty:
		return "quantity above maximum"
	case o.Display < 0 || o.Display > o.Qty:
		return "invalid display quantity"
	case o.TIF < GTC || o.TIF > FOK:
		return "invalid time in force"
	case o.Account == "":
		return "missing account"
	}
	switch o.Type {
	case Limit, StopLimit:
		if o.Price <= 0 {
			return "limit price must be positive"
		}
	case Market, Stop:
		if o.Price != 0 {
			return "market orders take no limit price"
		}
		if o.Type == Market && (o.TIF == GTC || o.TIF == DAY) {
			o.TIF = IOC // market orders never rest; a Stop keeps its TIF as the lifetime of the pending stop
		}
	default:
		return "invalid order type"
	}
	if o.Type == Stop || o.Type == StopLimit {
		if o.StopPrice <= 0 {
			return "stop price must be positive"
		}
		if o.TIF == FOK {
			return "stop orders cannot be FOK"
		}
	} else if o.StopPrice != 0 {
		return "stop price only allowed on stop orders"
	}
	if o.Display > 0 && (o.Type == Market || o.Type == Stop || o.TIF == IOC || o.TIF == FOK) {
		return "iceberg orders must be resting limit orders"
	}
	if o.Type == Limit || o.Type == StopLimit {
		if lo, hi, ok := b.limitBounds(); ok && (o.Price < lo || o.Price > hi) {
			return "price outside daily limit"
		}
	}
	return ""
}

func (b *Book) newOrder(o *Order) {
	if reason := b.validate(o); reason != "" {
		b.reject(o, reason)
		return
	}
	if b.status == Halted {
		b.reject(o, "instrument halted")
		return
	}
	b.emit(Event{Type: EvAccepted, OrderID: o.ID, Account: o.Account, Qty: o.Qty, Price: o.Price})
	if o.Type == Stop || o.Type == StopLimit {
		b.prio++
		o.seq = b.prio
		b.stops.add(o)
	} else {
		b.execute(o)
	}
	b.triggerStops()
}

// execute runs an aggressive order against the book and rests or cancels the remainder.
func (b *Book) execute(o *Order) {
	limit, hasLimit := o.Price, o.Type == Limit
	if o.Type == Market {
		ref, ok := b.reference()
		if !ok {
			if best := b.side(-o.Side).best(); best != nil {
				ref, ok = best.price, true
			}
		}
		if b.spec.MarketProtection > 0 && ok {
			limit, hasLimit = ref+int64(o.Side)*b.spec.MarketProtection, true
			if limit < 1 {
				limit = 1
			}
		}
	}
	lo, hi, bounded := b.limitBounds()
	if bounded {
		if !hasLimit {
			hasLimit = true
			if o.Side == Buy {
				limit = hi
			} else {
				limit = lo
			}
		} else if o.Side == Buy && limit > hi {
			limit = hi
		} else if o.Side == Sell && limit < lo {
			limit = lo
		}
	}
	bandLo, bandHi, banded := int64(0), int64(0), false
	if b.spec.DynamicBand > 0 {
		if ref, ok := b.reference(); ok {
			bandLo, bandHi, banded = ref-b.spec.DynamicBand, ref+b.spec.DynamicBand, true
		}
	}
	tradable := func(p int64) (ok, trip bool) {
		// better(Buy, p, limit) means p > limit: an ask above a buyer's limit (and symmetrically for sellers).
		if hasLimit && better(o.Side, p, limit) {
			return false, false
		}
		if banded && (p < bandLo || p > bandHi) {
			return false, true
		}
		return true, false
	}

	if o.TIF == FOK && b.available(o, tradable) < o.Remaining() {
		b.cancelRemainder(o, "fill or kill not fillable")
		return
	}

	stp, tripped := false, false
	opp := b.side(-o.Side)
	for o.Remaining() > 0 {
		lv := opp.best()
		if lv == nil {
			break
		}
		ok, trip := tradable(lv.price)
		if !ok {
			tripped = trip
			break
		}
		if b.spec.Algo == ProRata {
			stp = b.matchProRata(o, lv)
		} else {
			stp = b.matchFIFO(o, lv)
		}
		if lv.count == 0 {
			opp.remove(lv)
		}
		if stp {
			break
		}
	}

	if o.Remaining() == 0 {
		return
	}
	switch {
	case stp:
		b.cancelRemainder(o, "self-trade prevention")
	case tripped:
		b.status = Halted
		b.emit(Event{Type: EvHalted, Reason: "dynamic circuit breaker"})
		b.cancelRemainder(o, "circuit breaker")
	case o.TIF == IOC || o.TIF == FOK || o.Type == Market:
		b.cancelRemainder(o, "unfilled immediate order")
	default:
		b.rest(o)
	}
}

func (b *Book) rest(o *Order) {
	o.visible = o.peak()
	b.prio++
	o.seq = b.prio
	b.side(o.Side).getOrCreate(o.Price).pushBack(o)
	b.orders[o.ID] = o
}

// available counts quantity an order could fill right now, honouring limits and self-trade prevention.
func (b *Book) available(o *Order, tradable func(int64) (bool, bool)) int64 {
	need, sum := o.Remaining(), int64(0)
	lv := b.side(-o.Side).levels
	for i := len(lv) - 1; i >= 0 && sum < need; i-- {
		if ok, _ := tradable(lv[i].price); !ok {
			break
		}
		if b.spec.Algo == ProRata {
			for m := lv[i].head; m != nil; m = m.next {
				if m.Account == o.Account {
					return sum
				}
			}
			sum += lv[i].remaining
			continue
		}
		for m := lv[i].head; m != nil; m = m.next {
			if m.Account == o.Account {
				return sum
			}
			sum += m.Remaining()
			if sum >= need {
				break
			}
		}
	}
	return sum
}

func (b *Book) fill(t, m *Order, lv *level, q int64) {
	t.Filled += q
	m.Filled += q
	m.visible -= q
	lv.visible -= q
	lv.remaining -= q
	b.ids.trade++
	b.last, b.hasLast = lv.price, true
	b.sessQty += q
	b.sessTicks += lv.price * q
	b.emit(Event{Type: EvTrade, TradeID: b.ids.trade, OrderID: t.ID, Account: t.Account, TakerSide: t.Side,
		MakerID: m.ID, MakerAccount: m.Account, Price: lv.price, Qty: q})
}

// settleMaker removes a fully filled maker or refills an exhausted iceberg slice at the back of the queue.
func (b *Book) settleMaker(m *Order, lv *level) {
	if m.Remaining() == 0 {
		lv.unlink(m)
		delete(b.orders, m.ID)
	} else if m.visible == 0 {
		lv.unlink(m)
		m.visible = m.peak()
		b.prio++
		m.seq = b.prio
		lv.pushBack(m)
	}
}

func (b *Book) matchFIFO(t *Order, lv *level) (stp bool) {
	for t.Remaining() > 0 && lv.head != nil {
		m := lv.head
		if m.Account == t.Account {
			return true
		}
		b.fill(t, m, lv, min(t.Remaining(), m.visible))
		b.settleMaker(m, lv)
	}
	return false
}

// matchProRata allocates the incoming quantity across the level's visible size:
// floor(want*size/total) each, leftovers one lot at a time in time order.
func (b *Book) matchProRata(t *Order, lv *level) (stp bool) {
	for t.Remaining() > 0 && lv.head != nil {
		makers := make([]*Order, 0, lv.count)
		for m := lv.head; m != nil; m = m.next {
			if m.Account == t.Account {
				return true
			}
			makers = append(makers, m)
		}
		want, total := t.Remaining(), lv.visible
		alloc := make([]int64, len(makers))
		if want >= total {
			for i, m := range makers {
				alloc[i] = m.visible
			}
		} else {
			var used int64
			for i, m := range makers {
				alloc[i] = want * m.visible / total
				used += alloc[i]
			}
			for left := want - used; left > 0; {
				for i, m := range makers {
					if left == 0 {
						break
					}
					if alloc[i] < m.visible {
						alloc[i]++
						left--
					}
				}
			}
		}
		for i, m := range makers {
			if alloc[i] > 0 {
				b.fill(t, m, lv, alloc[i])
			}
		}
		for _, m := range makers {
			b.settleMaker(m, lv)
		}
	}
	return false
}

// triggerStops fires stops nearest the last price first, re-checking after every execution.
func (b *Book) triggerStops() {
	for b.status == Open && b.hasLast {
		s := b.stops.next(b.last)
		if s == nil {
			return
		}
		b.stops.remove(s)
		b.emit(Event{Type: EvTriggered, OrderID: s.ID, Account: s.Account, Price: b.last})
		if s.Type == Stop {
			s.Type = Market
		} else {
			s.Type = Limit
		}
		b.execute(s)
	}
}

func (b *Book) cancel(id uint64, account string) {
	if o, ok := b.orders[id]; ok {
		if o.Account != account {
			b.emit(Event{Type: EvRejected, OrderID: id, Account: account, Reason: "not order owner"})
			return
		}
		b.unrest(o)
		b.cancelRemainder(o, "cancelled by owner")
		return
	}
	if s, ok := b.stops.byID[id]; ok {
		if s.Account != account {
			b.emit(Event{Type: EvRejected, OrderID: id, Account: account, Reason: "not order owner"})
			return
		}
		b.stops.remove(s)
		b.cancelRemainder(s, "cancelled by owner")
		return
	}
	b.emit(Event{Type: EvRejected, OrderID: id, Account: account, Reason: "unknown order"})
}

func (b *Book) unrest(o *Order) {
	lv := o.lvl
	lv.unlink(o)
	if lv.count == 0 {
		b.side(o.Side).remove(lv)
	}
	delete(b.orders, o.ID)
}

// replace amends a resting limit order. A pure size reduction keeps queue priority.
func (b *Book) replace(id uint64, account string, price, qty int64) {
	o, ok := b.orders[id]
	if !ok {
		b.emit(Event{Type: EvRejected, OrderID: id, Account: account, Reason: "unknown order"})
		return
	}
	switch {
	case o.Account != account:
		b.emit(Event{Type: EvRejected, OrderID: id, Account: account, Reason: "not order owner"})
		return
	case qty <= o.Filled || qty > b.spec.MaxOrderQty:
		b.emit(Event{Type: EvRejected, OrderID: id, Account: account, Reason: "invalid quantity"})
		return
	case price <= 0:
		b.emit(Event{Type: EvRejected, OrderID: id, Account: account, Reason: "limit price must be positive"})
		return
	}
	if lo, hi, ok := b.limitBounds(); ok && (price < lo || price > hi) {
		b.emit(Event{Type: EvRejected, OrderID: id, Account: account, Reason: "price outside daily limit"})
		return
	}
	if price == o.Price && qty <= o.Qty {
		lv := o.lvl
		cut := o.Qty - qty
		o.Qty = qty
		lv.remaining -= cut
		if o.visible > o.Remaining() {
			lv.visible -= o.visible - o.Remaining()
			o.visible = o.Remaining()
		}
		b.emit(Event{Type: EvAmended, OrderID: id, Account: account, Price: price, Qty: qty, Reason: "priority kept"})
		return
	}
	if b.status == Halted {
		b.emit(Event{Type: EvRejected, OrderID: id, Account: account, Reason: "instrument halted"})
		return
	}
	b.unrest(o)
	o.Price, o.Qty = price, qty
	if o.Display > o.Qty {
		o.Display = o.Qty
	}
	b.emit(Event{Type: EvAmended, OrderID: id, Account: account, Price: price, Qty: qty, Reason: "priority reset"})
	b.execute(o)
	b.triggerStops()
}

// endSession cancels DAY orders, sets the new settlement price, resets the session volume and,
// when limits is non-nil, adopts the next session's price limits (they follow the settlement).
// method names how the settlement was found (see package session) and is echoed on the event.
func (b *Book) endSession(settlement int64, method string, limits *Spec) {
	var day []*Order
	for _, o := range b.orders {
		if o.TIF == DAY {
			day = append(day, o)
		}
	}
	sort.Slice(day, func(i, j int) bool { return day[i].ID < day[j].ID })
	for _, o := range day {
		b.unrest(o)
		b.cancelRemainder(o, "session ended")
	}
	for _, s := range b.stops.all() {
		if s.TIF == DAY {
			b.stops.remove(s)
			b.cancelRemainder(s, "session ended")
		}
	}
	if settlement > 0 {
		b.settle, b.hasSettle = settlement, true
	}
	if limits != nil {
		if limits.PriceLimit >= 0 {
			b.spec.PriceLimit = limits.PriceLimit
		}
		if limits.DynamicBand >= 0 {
			b.spec.DynamicBand = limits.DynamicBand
		}
		if limits.MarketProtection >= 0 {
			b.spec.MarketProtection = limits.MarketProtection
		}
	}
	b.sessQty, b.sessTicks = 0, 0
	b.emit(Event{Type: EvSessionEnded, Price: settlement, Reason: method})
}

// Depth returns up to n visible levels per side, best first.
func (b *Book) Depth(n int) (bids, asks []Level) {
	take := func(d *ladder) []Level {
		var out []Level
		for i := len(d.levels) - 1; i >= 0 && len(out) < n; i-- {
			lv := d.levels[i]
			out = append(out, Level{Price: lv.price, Qty: lv.visible, Orders: lv.count})
		}
		return out
	}
	return take(b.bids), take(b.asks)
}

// Status of the instrument.
func (b *Book) Status() Status { return b.status }

// Last trade price, if any.
func (b *Book) Last() (int64, bool) { return b.last, b.hasLast }

// SessionVolume is the quantity traded since the last session end and Σ price ticks × qty.
func (b *Book) SessionVolume() (qty, ticks int64) { return b.sessQty, b.sessTicks }

// Spec is the instrument's current configuration (price limits follow the settlement).
func (b *Book) Spec() Spec { return b.spec }

// BestBid and BestAsk are the top of book prices, if any.
func (b *Book) BestBid() (int64, bool) {
	if l := b.bids.best(); l != nil {
		return l.price, true
	}
	return 0, false
}

// BestAsk is the lowest offer, if any.
func (b *Book) BestAsk() (int64, bool) {
	if l := b.asks.best(); l != nil {
		return l.price, true
	}
	return 0, false
}

// Settlement price, if any.
func (b *Book) Settlement() (int64, bool) { return b.settle, b.hasSettle }

// Symbol of the instrument.
func (b *Book) Symbol() string { return b.spec.Symbol }

// RestingOrder is a public view of one resting order (no account): used for L3 market data.
type RestingOrder struct {
	ID      uint64 `json:"id"`
	Side    Side   `json:"side"`
	Price   int64  `json:"price"`
	Visible int64  `json:"qty"` // displayed quantity (iceberg hidden part excluded)
	// Priority orders the queue within a price level (lower = earlier). It changes whenever the
	// order loses its place: price change, size increase or iceberg refill.
	Priority uint64 `json:"priority"`
}

// Resting lists resting orders, bids then asks, each best price first and in queue order.
func (b *Book) Resting() []RestingOrder {
	var out []RestingOrder
	for _, d := range []*ladder{b.bids, b.asks} {
		for i := len(d.levels) - 1; i >= 0; i-- {
			for o := d.levels[i].head; o != nil; o = o.next {
				out = append(out, RestingOrder{ID: o.ID, Side: o.Side, Price: o.Price, Visible: o.visible, Priority: o.seq})
			}
		}
	}
	return out
}
