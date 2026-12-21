package book

import "fmt"

// Spread orders and block trades (exchange for physical).
//
// A spread order (CmdSpread) buys Qty of Symbol and sells Qty of Symbol2 (Side = Buy), or the
// reverse (Side = Sell), all or none and immediately, if the average price difference
// (leg 1 − leg 2, in ticks) is at most Price for a buy, or at least Price for a sell. Both books
// must be in the same engine (the shard router keeps spreadable products together). The legs
// execute as two fill-or-kill limit orders at the worst price each needs, so the difference is
// guaranteed before anything trades. Price may be negative (a spread can trade below zero).
//
// A block trade (CmdBlockTrade) records a privately agreed futures trade between Account (buyer)
// and Account2 (seller) at Price, outside the book, as the futures leg of an exchange for
// physical (EFP). It must lie inside the daily price limits; it does not move the last price, the
// session VWAP or the dynamic band. Its trade event carries Reason "efp".

// sweep walks the opposite side of the book for an immediate order of qty on side, honouring the
// daily limits, the dynamic band and self-trade prevention. It returns the total ticks × qty and
// the worst price needed, or ok=false if the book cannot fill qty.
func (b *Book) sweep(side Side, account string, qty int64) (total, worst int64, ok bool) {
	lo, hi, bounded := b.limitBounds()
	bandLo, bandHi, banded := int64(0), int64(0), false
	if b.spec.DynamicBand > 0 {
		if ref, ok := b.reference(); ok {
			bandLo, bandHi, banded = ref-b.spec.DynamicBand, ref+b.spec.DynamicBand, true
		}
	}
	need := qty
	lv := b.side(-side).levels
	for i := len(lv) - 1; i >= 0 && need > 0; i-- {
		p := lv[i].price
		if bounded && (p < lo || p > hi) || banded && (p < bandLo || p > bandHi) {
			break
		}
		for m := lv[i].head; m != nil && need > 0; m = m.next {
			if m.Account == account {
				return 0, 0, false // self-trade prevention would stop the leg
			}
			q := min(need, m.Remaining())
			need -= q
			total += q * p
			worst = p
		}
	}
	return total, worst, need == 0
}

func (e *Engine) spread(c Command) []Event {
	rej := func(reason string) []Event {
		return []Event{{Type: EvRejected, Seq: c.Seq, Symbol: c.Symbol, Account: c.Account, Reason: reason}}
	}
	b1, b2 := e.books[c.Symbol], e.books[c.Symbol2]
	switch {
	case b1 == nil || b2 == nil:
		return rej("unknown instrument in spread")
	case c.Symbol == c.Symbol2:
		return rej("spread legs must differ")
	case c.Side != Buy && c.Side != Sell:
		return rej("invalid side")
	case c.Qty <= 0 || c.Qty > b1.spec.MaxOrderQty || c.Qty > b2.spec.MaxOrderQty:
		return rej("invalid spread quantity")
	case c.Account == "":
		return rej("missing account")
	case b1.status == Halted || b2.status == Halted:
		return rej("instrument halted")
	}
	t1, w1, ok1 := b1.sweep(c.Side, c.Account, c.Qty)
	t2, w2, ok2 := b2.sweep(-c.Side, c.Account, c.Qty)
	if !ok1 || !ok2 {
		return rej("spread not fillable: not enough quantity on both legs")
	}
	diff := t1 - t2 // leg 1 − leg 2, ticks × qty
	if c.Side == Buy && diff > c.Price*c.Qty || c.Side == Sell && diff < c.Price*c.Qty {
		return rej(fmt.Sprintf("spread not fillable at %d: the books give %d/%d", c.Price, diff, c.Qty))
	}
	var out []Event
	for _, leg := range []struct {
		b    *Book
		side Side
		px   int64
	}{{b1, c.Side, w1}, {b2, -c.Side, w2}} {
		leg.b.cmd, leg.b.out = c.Seq, nil
		e.ids.order++
		leg.b.newOrder(&Order{ID: e.ids.order, Account: c.Account, Side: leg.side, Type: Limit, TIF: FOK, Price: leg.px, Qty: c.Qty})
		out = append(out, leg.b.out...)
		leg.b.out = nil
	}
	return out
}

func (e *Engine) blockTrade(c Command) []Event {
	b := e.books[c.Symbol]
	rej := func(reason string) []Event {
		return []Event{{Type: EvRejected, Seq: c.Seq, Symbol: c.Symbol, Account: c.Account, Reason: reason}}
	}
	switch {
	case b == nil:
		return rej("unknown instrument")
	case c.Account == "" || c.Account2 == "" || c.Account == c.Account2:
		return rej("a block trade needs two different accounts")
	case c.Qty <= 0 || c.Qty > b.spec.MaxOrderQty:
		return rej("invalid quantity")
	case c.Price <= 0:
		return rej("price must be positive")
	case b.status == Halted:
		return rej("instrument halted")
	}
	if lo, hi, ok := b.limitBounds(); ok && (c.Price < lo || c.Price > hi) {
		return rej("price outside daily limit")
	}
	b.cmd, b.out = c.Seq, nil
	e.ids.trade++
	b.emit(Event{Type: EvTrade, TradeID: e.ids.trade, Account: c.Account, TakerSide: Buy, MakerAccount: c.Account2,
		Price: c.Price, Qty: c.Qty, Reason: "efp"})
	out := b.out
	b.out = nil
	return out
}
