package book

import (
	"errors"
	"fmt"
)

// Snapshot is the complete engine state at one command sequence. Restoring it and then
// applying the journal records after Seq reproduces the live engine exactly, including
// queue priority and hidden iceberg quantity.
type Snapshot struct {
	Seq     uint64      `json:"seq"`
	OrderID uint64      `json:"orderId"`
	TradeID uint64      `json:"tradeId"`
	Books   []BookState `json:"books"`
}

// BookState is one instrument's state.
type BookState struct {
	Spec      Spec         `json:"spec"`
	Status    Status       `json:"status"`
	Settle    int64        `json:"settle"`
	HasSettle bool         `json:"hasSettle"`
	Last      int64        `json:"last"`
	HasLast   bool         `json:"hasLast"`
	Prio      uint64       `json:"prio"`
	SessQty   int64        `json:"sessQty,omitempty"`
	SessTicks int64        `json:"sessTicks,omitempty"`
	Bids      []OrderState `json:"bids"`  // best price first, queue order within a price
	Asks      []OrderState `json:"asks"`  // best price first, queue order within a price
	Stops     []OrderState `json:"stops"` // arrival order
}

// OrderState is one order, internal fields included.
type OrderState struct {
	ID        uint64    `json:"id"`
	Account   string    `json:"account"`
	Side      Side      `json:"side"`
	Type      OrderType `json:"type"`
	TIF       TIF       `json:"tif"`
	Price     int64     `json:"price"`
	StopPrice int64     `json:"stopPrice,omitempty"`
	Qty       int64     `json:"qty"`
	Display   int64     `json:"display,omitempty"`
	Filled    int64     `json:"filled"`
	Visible   int64     `json:"visible"`
	Seq       uint64    `json:"seq"`
}

func stateOf(o *Order) OrderState {
	return OrderState{ID: o.ID, Account: o.Account, Side: o.Side, Type: o.Type, TIF: o.TIF, Price: o.Price,
		StopPrice: o.StopPrice, Qty: o.Qty, Display: o.Display, Filled: o.Filled, Visible: o.visible, Seq: o.seq}
}

func (s OrderState) order() *Order {
	return &Order{ID: s.ID, Account: s.Account, Side: s.Side, Type: s.Type, TIF: s.TIF, Price: s.Price,
		StopPrice: s.StopPrice, Qty: s.Qty, Display: s.Display, Filled: s.Filled, visible: s.Visible, seq: s.Seq}
}

// Snapshot captures the engine state. It does not modify the engine.
func (e *Engine) Snapshot() *Snapshot {
	s := &Snapshot{Seq: e.seq, OrderID: e.ids.order, TradeID: e.ids.trade}
	for _, sym := range e.Symbols() {
		b := e.books[sym]
		bs := BookState{Spec: b.spec, Status: b.status, Settle: b.settle, HasSettle: b.hasSettle,
			Last: b.last, HasLast: b.hasLast, Prio: b.prio, SessQty: b.sessQty, SessTicks: b.sessTicks}
		walk := func(d *ladder) []OrderState {
			var out []OrderState
			for i := len(d.levels) - 1; i >= 0; i-- {
				for o := d.levels[i].head; o != nil; o = o.next {
					out = append(out, stateOf(o))
				}
			}
			return out
		}
		bs.Bids, bs.Asks = walk(b.bids), walk(b.asks)
		for _, o := range b.stops.all() {
			bs.Stops = append(bs.Stops, stateOf(o))
		}
		s.Books = append(s.Books, bs)
	}
	return s
}

// Restore builds an engine from a snapshot, validating it as it goes.
func Restore(s *Snapshot) (*Engine, error) {
	if s == nil {
		return nil, errors.New("nil snapshot")
	}
	e := New(nil)
	e.seq, e.ids.order, e.ids.trade = s.Seq, s.OrderID, s.TradeID
	seen := map[uint64]bool{}
	for _, bs := range s.Books {
		if bs.Spec.Symbol == "" || e.books[bs.Spec.Symbol] != nil {
			return nil, fmt.Errorf("snapshot: bad or duplicate instrument %q", bs.Spec.Symbol)
		}
		b := newBook(bs.Spec, &e.ids)
		b.status, b.settle, b.hasSettle, b.last, b.hasLast, b.prio = bs.Status, bs.Settle, bs.HasSettle, bs.Last, bs.HasLast, bs.Prio
		b.sessQty, b.sessTicks = bs.SessQty, bs.SessTicks
		check := func(st OrderState) (*Order, error) {
			if st.ID == 0 || st.ID > s.OrderID || seen[st.ID] {
				return nil, fmt.Errorf("snapshot: bad or duplicate order id %d", st.ID)
			}
			seen[st.ID] = true
			o := st.order()
			if o.Remaining() <= 0 || o.Filled < 0 || o.seq == 0 || o.seq > b.prio {
				return nil, fmt.Errorf("snapshot: order %d has invalid quantities or priority", o.ID)
			}
			return o, nil
		}
		for _, side := range []struct {
			s    Side
			list []OrderState
		}{{Buy, bs.Bids}, {Sell, bs.Asks}} {
			d := b.side(side.s)
			var prevPrice int64
			var prevSeq uint64
			for i, st := range side.list {
				o, err := check(st)
				if err != nil {
					return nil, err
				}
				if o.Side != side.s || o.Type != Limit || o.Price <= 0 || o.visible <= 0 || o.visible > o.Remaining() {
					return nil, fmt.Errorf("snapshot: resting order %d is malformed", o.ID)
				}
				if i > 0 && (better(side.s, o.Price, prevPrice) || (o.Price == prevPrice && o.seq <= prevSeq)) {
					return nil, fmt.Errorf("snapshot: %s side out of order at order %d", side.s, o.ID)
				}
				prevPrice, prevSeq = o.Price, o.seq
				d.getOrCreate(o.Price).pushBack(o)
				b.orders[o.ID] = o
			}
		}
		if bb, ba := b.bids.best(), b.asks.best(); bb != nil && ba != nil && bb.price >= ba.price {
			return nil, fmt.Errorf("snapshot: %s book is crossed", bs.Spec.Symbol)
		}
		for _, st := range bs.Stops {
			o, err := check(st)
			if err != nil {
				return nil, err
			}
			if o.Type != Stop && o.Type != StopLimit {
				return nil, fmt.Errorf("snapshot: stop %d has type %d", o.ID, o.Type)
			}
			b.stops.add(o)
		}
		e.books[bs.Spec.Symbol] = b
	}
	return e, nil
}
