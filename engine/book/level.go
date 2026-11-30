package book

import "sort"

// level is one price on one side: a FIFO queue of resting orders.
type level struct {
	price      int64
	head, tail *Order
	visible    int64 // sum of visible quantity
	remaining  int64 // sum of remaining quantity, hidden included
	count      int
}

func (l *level) pushBack(o *Order) {
	o.lvl = l
	o.prev = l.tail
	o.next = nil
	if l.tail != nil {
		l.tail.next = o
	} else {
		l.head = o
	}
	l.tail = o
	l.visible += o.visible
	l.remaining += o.Remaining()
	l.count++
}

func (l *level) unlink(o *Order) {
	if o.prev != nil {
		o.prev.next = o.next
	} else {
		l.head = o.next
	}
	if o.next != nil {
		o.next.prev = o.prev
	} else {
		l.tail = o.prev
	}
	l.visible -= o.visible
	l.remaining -= o.Remaining()
	l.count--
	o.prev, o.next, o.lvl = nil, nil, nil
}

// better reports whether price a is better than price c for side s.
func better(s Side, a, c int64) bool {
	if s == Buy {
		return a > c
	}
	return a < c
}

// ladder keeps levels sorted worst-first so the best level is last (O(1) access and pop).
type ladder struct {
	side   Side
	levels []*level
	index  map[int64]*level
}

func newLadder(s Side) *ladder { return &ladder{side: s, index: make(map[int64]*level)} }

func (d *ladder) best() *level {
	if n := len(d.levels); n > 0 {
		return d.levels[n-1]
	}
	return nil
}

func (d *ladder) getOrCreate(price int64) *level {
	if lv, ok := d.index[price]; ok {
		return lv
	}
	lv := &level{price: price}
	d.index[price] = lv
	n := len(d.levels)
	i := sort.Search(n, func(i int) bool { return better(d.side, d.levels[i].price, price) })
	d.levels = append(d.levels, nil)
	copy(d.levels[i+1:], d.levels[i:n])
	d.levels[i] = lv
	return lv
}

func (d *ladder) remove(lv *level) {
	delete(d.index, lv.price)
	n := len(d.levels)
	if n > 0 && d.levels[n-1] == lv {
		d.levels[n-1] = nil
		d.levels = d.levels[:n-1]
		return
	}
	i := sort.Search(n, func(i int) bool { return !better(d.side, lv.price, d.levels[i].price) })
	if i < n && d.levels[i] == lv {
		copy(d.levels[i:], d.levels[i+1:])
		d.levels[n-1] = nil
		d.levels = d.levels[:n-1]
	}
}
