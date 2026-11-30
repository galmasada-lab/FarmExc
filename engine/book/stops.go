package book

import "sort"

// stopBook holds untriggered stop orders sorted so the next stop to trigger on each side is last.
// Buy stops trigger as price rises (lowest stop first); sell stops as price falls (highest first).
// Equal stop prices trigger in arrival order.
type stopBook struct {
	buys, sells []*Order
	byID        map[uint64]*Order
}

func newStopBook() stopBook { return stopBook{byID: make(map[uint64]*Order)} }

func (s *stopBook) list(side Side) *[]*Order {
	if side == Buy {
		return &s.buys
	}
	return &s.sells
}

// triggersBefore reports whether stop a fires before stop c (same side).
func triggersBefore(side Side, a, c *Order) bool {
	if a.StopPrice != c.StopPrice {
		if side == Buy {
			return a.StopPrice < c.StopPrice
		}
		return a.StopPrice > c.StopPrice
	}
	return a.seq < c.seq
}

func (s *stopBook) add(o *Order) {
	l := s.list(o.Side)
	n := len(*l)
	// Sorted so later-firing stops come first; find the first element that fires before o.
	i := sort.Search(n, func(i int) bool { return triggersBefore(o.Side, (*l)[i], o) })
	*l = append(*l, nil)
	copy((*l)[i+1:], (*l)[i:n])
	(*l)[i] = o
	s.byID[o.ID] = o
}

func (s *stopBook) remove(o *Order) {
	delete(s.byID, o.ID)
	l := s.list(o.Side)
	n := len(*l)
	if n > 0 && (*l)[n-1] == o {
		(*l)[n-1] = nil
		*l = (*l)[:n-1]
		return
	}
	i := sort.Search(n, func(i int) bool { return !triggersBefore(o.Side, o, (*l)[i]) })
	for ; i < n; i++ {
		if (*l)[i] == o {
			copy((*l)[i:], (*l)[i+1:])
			(*l)[n-1] = nil
			*l = (*l)[:n-1]
			return
		}
	}
}

// next returns the stop that should fire at last price p, or nil.
func (s *stopBook) next(p int64) *Order {
	var buy, sell *Order
	if n := len(s.buys); n > 0 && p >= s.buys[n-1].StopPrice {
		buy = s.buys[n-1]
	}
	if n := len(s.sells); n > 0 && p <= s.sells[n-1].StopPrice {
		sell = s.sells[n-1]
	}
	switch {
	case buy == nil:
		return sell
	case sell == nil || buy.seq < sell.seq:
		return buy
	}
	return sell
}

// all returns pending stops in arrival order (for deterministic session-end handling).
func (s *stopBook) all() []*Order {
	out := make([]*Order, 0, len(s.byID))
	out = append(out, s.buys...)
	out = append(out, s.sells...)
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out
}
