package book

import (
	"testing"
)

type harness struct {
	t *testing.T
	e *Engine
	s string
}

func newHarness(t *testing.T, spec Spec) *harness {
	t.Helper()
	if spec.Symbol == "" {
		spec.Symbol = "FX-WHT"
	}
	h := &harness{t: t, e: New(nil), s: spec.Symbol}
	ev := h.do(Command{Kind: CmdAddInstrument, Symbol: spec.Symbol, Spec: &spec})
	if ev[0].Type != EvInstrumentAdded {
		t.Fatalf("add instrument: %+v", ev)
	}
	return h
}

func (h *harness) do(c Command) []Event {
	h.t.Helper()
	if c.Symbol == "" {
		c.Symbol = h.s
	}
	ev, err := h.e.Apply(c)
	if err != nil {
		h.t.Fatal(err)
	}
	return ev
}

func (h *harness) limit(acct string, side Side, price, qty int64, tif TIF) (uint64, []Event) {
	h.t.Helper()
	ev := h.do(Command{Kind: CmdNewOrder, Account: acct, Side: side, Type: Limit, TIF: tif, Price: price, Qty: qty})
	return ev[0].OrderID, ev
}

func trades(ev []Event) []Event {
	var out []Event
	for _, e := range ev {
		if e.Type == EvTrade {
			out = append(out, e)
		}
	}
	return out
}

func find(ev []Event, t EventType) (Event, bool) {
	for _, e := range ev {
		if e.Type == t {
			return e, true
		}
	}
	return Event{}, false
}

func (h *harness) depth() (bids, asks []Level) { return h.e.Book(h.s).Depth(100) }

func TestFIFOPriceTimePriority(t *testing.T) {
	h := newHarness(t, Spec{})
	s1, _ := h.limit("a", Sell, 101, 10, GTC)
	s2, _ := h.limit("b", Sell, 100, 10, GTC) // better price, later
	s3, _ := h.limit("c", Sell, 100, 10, GTC) // same price, later still
	_, ev := h.limit("x", Buy, 101, 25, GTC)
	tr := trades(ev)
	if len(tr) != 3 {
		t.Fatalf("want 3 trades, got %+v", tr)
	}
	want := []struct {
		maker uint64
		price int64
		qty   int64
	}{{s2, 100, 10}, {s3, 100, 10}, {s1, 101, 5}}
	for i, w := range want {
		if tr[i].MakerID != w.maker || tr[i].Price != w.price || tr[i].Qty != w.qty {
			t.Errorf("trade %d = %+v, want %+v", i, tr[i], w)
		}
	}
	_, asks := h.depth()
	if len(asks) != 1 || asks[0].Price != 101 || asks[0].Qty != 5 {
		t.Fatalf("asks = %+v", asks)
	}
}

func TestPartialFillRestsRemainder(t *testing.T) {
	h := newHarness(t, Spec{})
	h.limit("a", Sell, 100, 4, GTC)
	_, ev := h.limit("b", Buy, 100, 10, GTC)
	if tr := trades(ev); len(tr) != 1 || tr[0].Qty != 4 {
		t.Fatalf("trades %+v", tr)
	}
	bids, asks := h.depth()
	if len(asks) != 0 || len(bids) != 1 || bids[0].Qty != 6 {
		t.Fatalf("bids %+v asks %+v", bids, asks)
	}
}

func TestIOCAndFOK(t *testing.T) {
	h := newHarness(t, Spec{})
	h.limit("a", Sell, 100, 5, GTC)
	h.limit("a", Sell, 102, 5, GTC)

	_, ev := h.limit("b", Buy, 101, 8, IOC)
	if tr := trades(ev); len(tr) != 1 || tr[0].Qty != 5 {
		t.Fatalf("IOC trades %+v", tr)
	}
	if c, ok := find(ev, EvCancelled); !ok || c.Qty != 3 {
		t.Fatalf("IOC remainder not cancelled: %+v", ev)
	}

	_, ev = h.limit("b", Buy, 102, 6, FOK) // only 5 left
	if len(trades(ev)) != 0 {
		t.Fatalf("FOK partially filled: %+v", ev)
	}
	if c, ok := find(ev, EvCancelled); !ok || c.Qty != 6 {
		t.Fatalf("FOK not cancelled whole: %+v", ev)
	}
	_, ev = h.limit("b", Buy, 102, 5, FOK)
	if tr := trades(ev); len(tr) != 1 || tr[0].Qty != 5 {
		t.Fatalf("FOK fill %+v", tr)
	}
	bids, asks := h.depth()
	if len(bids)+len(asks) != 0 {
		t.Fatalf("book not empty: %+v %+v", bids, asks)
	}
}

func TestMarketOrderProtection(t *testing.T) {
	h := newHarness(t, Spec{MarketProtection: 5})
	h.limit("a", Sell, 100, 5, GTC)
	h.limit("a", Sell, 104, 5, GTC)
	h.limit("a", Sell, 120, 5, GTC) // beyond protection
	ev := h.do(Command{Kind: CmdNewOrder, Account: "b", Side: Buy, Type: Market, Qty: 20})
	tr := trades(ev)
	if len(tr) != 2 || tr[1].Price != 104 {
		t.Fatalf("trades %+v", tr)
	}
	if c, ok := find(ev, EvCancelled); !ok || c.Qty != 10 {
		t.Fatalf("market remainder %+v", ev)
	}
}

func TestIcebergRefillLosesPriority(t *testing.T) {
	h := newHarness(t, Spec{})
	ice := h.do(Command{Kind: CmdNewOrder, Account: "a", Side: Sell, Type: Limit, TIF: GTC, Price: 100, Qty: 30, Display: 10})[0].OrderID
	other, _ := h.limit("b", Sell, 100, 10, GTC)
	_, asks := h.depth()
	if asks[0].Qty != 20 {
		t.Fatalf("visible qty %d, want 20 (10 iceberg peak + 10)", asks[0].Qty)
	}
	_, ev := h.limit("x", Buy, 100, 15, IOC)
	tr := trades(ev)
	if len(tr) != 2 || tr[0].MakerID != ice || tr[0].Qty != 10 || tr[1].MakerID != other || tr[1].Qty != 5 {
		t.Fatalf("trades %+v", tr)
	}
	// iceberg refilled behind "other"
	_, ev = h.limit("x", Buy, 100, 6, IOC)
	tr = trades(ev)
	if tr[0].MakerID != other || tr[0].Qty != 5 || tr[1].MakerID != ice || tr[1].Qty != 1 {
		t.Fatalf("after refill trades %+v", tr)
	}
}

func TestProRataAllocation(t *testing.T) {
	h := newHarness(t, Spec{Algo: ProRata})
	a, _ := h.limit("a", Sell, 100, 100, GTC)
	b, _ := h.limit("b", Sell, 100, 300, GTC)
	c, _ := h.limit("c", Sell, 100, 1, GTC)
	_, ev := h.limit("x", Buy, 100, 201, IOC)
	got := map[uint64]int64{}
	var total int64
	for _, tr := range trades(ev) {
		got[tr.MakerID] += tr.Qty
		total += tr.Qty
	}
	// floor: a=201*100/401=50, b=150, c=0; leftover 1 goes FIFO to a.
	if total != 201 || got[a] != 51 || got[b] != 150 || got[c] != 0 {
		t.Fatalf("allocation %+v total %d", got, total)
	}
}

func TestStopTriggerAndCascade(t *testing.T) {
	h := newHarness(t, Spec{})
	h.limit("mm", Buy, 98, 5, GTC)
	h.limit("mm", Buy, 95, 5, GTC)
	stop := h.do(Command{Kind: CmdNewOrder, Account: "s", Side: Sell, Type: Stop, StopPrice: 99, Qty: 5})[0].OrderID
	stop2 := h.do(Command{Kind: CmdNewOrder, Account: "s2", Side: Sell, Type: StopLimit, StopPrice: 98, Price: 90, TIF: GTC, Qty: 5})[0].OrderID
	h.limit("mm", Sell, 100, 1, GTC)
	_, ev := h.limit("t", Buy, 100, 1, GTC) // trade at 100: no trigger
	if _, ok := find(ev, EvTriggered); ok {
		t.Fatal("stop triggered too early")
	}
	h.limit("u", Buy, 99, 1, GTC)
	_, ev = h.limit("v", Sell, 99, 1, GTC) // trade at 99 triggers stop (sells into 98), which triggers stop2 (sells into 95)
	var trig []uint64
	for _, e := range ev {
		if e.Type == EvTriggered {
			trig = append(trig, e.OrderID)
		}
	}
	if len(trig) != 2 || trig[0] != stop || trig[1] != stop2 {
		t.Fatalf("triggers %v events %+v", trig, ev)
	}
	tr := trades(ev)
	if tr[len(tr)-1].Price != 95 {
		t.Fatalf("cascade last trade %+v", tr)
	}
}

func TestSelfTradePrevention(t *testing.T) {
	h := newHarness(t, Spec{})
	h.limit("a", Sell, 100, 5, GTC)
	h.limit("b", Sell, 100, 5, GTC)
	_, ev := h.limit("b", Buy, 100, 10, GTC)
	tr := trades(ev)
	if len(tr) != 1 || tr[0].MakerAccount != "a" {
		t.Fatalf("trades %+v", tr)
	}
	if c, ok := find(ev, EvCancelled); !ok || c.Reason != "self-trade prevention" || c.Qty != 5 {
		t.Fatalf("stp %+v", ev)
	}
	// FOK must not count own liquidity
	_, ev = h.limit("b", Buy, 100, 1, FOK)
	if len(trades(ev)) != 0 {
		t.Fatalf("FOK traded against self %+v", ev)
	}
}

func TestPriceLimitsAndCircuitBreaker(t *testing.T) {
	h := newHarness(t, Spec{PriceLimit: 20, DynamicBand: 5, Settlement: 100})
	if _, ev := h.limit("a", Buy, 121, 1, GTC); ev[0].Type != EvRejected {
		t.Fatalf("price above limit accepted: %+v", ev)
	}
	h.limit("a", Sell, 103, 5, GTC)
	h.limit("a", Sell, 110, 5, GTC)
	_, ev := h.limit("b", Buy, 115, 10, GTC)
	if tr := trades(ev); len(tr) != 1 || tr[0].Price != 103 {
		t.Fatalf("trades %+v", tr)
	}
	if _, ok := find(ev, EvHalted); !ok {
		t.Fatalf("breaker did not trip: %+v", ev)
	}
	if _, ev := h.limit("c", Buy, 100, 1, GTC); ev[0].Reason != "instrument halted" {
		t.Fatalf("order accepted while halted: %+v", ev)
	}
	h.do(Command{Kind: CmdResume, Reason: "admin", Price: 108})
	if _, ev := h.limit("c", Buy, 110, 5, GTC); len(trades(ev)) != 1 {
		t.Fatalf("after resume %+v", ev)
	}
}

func TestCancelReplaceAndSession(t *testing.T) {
	h := newHarness(t, Spec{})
	first, _ := h.limit("a", Buy, 100, 10, GTC)
	second, _ := h.limit("b", Buy, 100, 10, GTC)
	ev := h.do(Command{Kind: CmdReplace, Account: "a", OrderID: first, Price: 100, Qty: 4})
	if ev[0].Reason != "priority kept" {
		t.Fatalf("%+v", ev)
	}
	_, ev = h.limit("x", Sell, 100, 4, IOC)
	if tr := trades(ev); tr[0].MakerID != first {
		t.Fatalf("priority lost on reduction: %+v", tr)
	}
	ev = h.do(Command{Kind: CmdReplace, Account: "b", OrderID: second, Price: 101, Qty: 10})
	if ev[0].Reason != "priority reset" {
		t.Fatalf("%+v", ev)
	}
	if ev := h.do(Command{Kind: CmdCancel, Account: "zzz", OrderID: second}); ev[0].Reason != "not order owner" {
		t.Fatalf("foreign cancel %+v", ev)
	}
	day, _ := h.limit("d", Sell, 200, 3, DAY)
	ev = h.do(Command{Kind: CmdEndSession, Settlement: 101})
	if c, ok := find(ev, EvCancelled); !ok || c.OrderID != day {
		t.Fatalf("DAY order survived session end: %+v", ev)
	}
	if ev := h.do(Command{Kind: CmdCancel, Account: "b", OrderID: second}); ev[0].Type != EvCancelled || ev[0].Qty != 10 {
		t.Fatalf("cancel %+v", ev)
	}
	bids, asks := h.depth()
	if len(bids)+len(asks) != 0 {
		t.Fatalf("book not empty %+v %+v", bids, asks)
	}
}

func TestValidation(t *testing.T) {
	h := newHarness(t, Spec{})
	bad := []Command{
		{Kind: CmdNewOrder, Account: "a", Side: Buy, Type: Limit, TIF: GTC, Price: 100, Qty: 0},
		{Kind: CmdNewOrder, Account: "a", Side: Buy, Type: Limit, TIF: GTC, Price: 0, Qty: 1},
		{Kind: CmdNewOrder, Account: "", Side: Buy, Type: Limit, TIF: GTC, Price: 1, Qty: 1},
		{Kind: CmdNewOrder, Account: "a", Side: 0, Type: Limit, TIF: GTC, Price: 1, Qty: 1},
		{Kind: CmdNewOrder, Account: "a", Side: Buy, Type: Market, Price: 5, Qty: 1},
		{Kind: CmdNewOrder, Account: "a", Side: Buy, Type: Limit, TIF: IOC, Price: 5, Qty: 10, Display: 2},
		{Kind: CmdNewOrder, Account: "a", Side: Buy, Type: Stop, TIF: FOK, StopPrice: 5, Qty: 1},
		{Kind: CmdNewOrder, Account: "a", Side: Buy, Type: Limit, TIF: GTC, Price: 1, Qty: MaxQty + 1},
		{Kind: CmdNewOrder, Symbol: "NOPE", Account: "a", Side: Buy, Type: Limit, TIF: GTC, Price: 1, Qty: 1},
	}
	for i, c := range bad {
		if ev := h.do(c); ev[0].Type != EvRejected {
			t.Errorf("case %d accepted: %+v", i, ev)
		}
	}
}

func TestAccessors(t *testing.T) {
	h := newHarness(t, Spec{Symbol: "FX-CRN-SPOT", Settlement: 800})
	b := h.e.Book(h.s)
	if b.Symbol() != "FX-CRN-SPOT" {
		t.Fatalf("symbol %q", b.Symbol())
	}
	if s, ok := b.Settlement(); !ok || s != 800 {
		t.Fatalf("settlement %d %v", s, ok)
	}
	h.do(Command{Kind: CmdEndSession, Settlement: 810})
	if s, _ := b.Settlement(); s != 810 {
		t.Fatalf("settlement after session %d", s)
	}
	if _, ok := newHarness(t, Spec{}).e.Book("FX-WHT").Settlement(); ok {
		t.Fatal("no settlement expected")
	}
}

func TestRestingOrdersInPriorityOrder(t *testing.T) {
	h := newHarness(t, Spec{})
	b1, _ := h.limit("a", Buy, 100, 5, GTC)
	b2, _ := h.limit("b", Buy, 101, 3, GTC)
	b3, _ := h.limit("c", Buy, 100, 2, GTC)
	ev := h.do(Command{Kind: CmdNewOrder, Account: "d", Side: Sell, Type: Limit, TIF: GTC, Price: 105, Qty: 10, Display: 4})
	a1 := ev[0].OrderID
	got := h.e.Book(h.s).Resting()
	want := []RestingOrder{{b2, Buy, 101, 3, 0}, {b1, Buy, 100, 5, 0}, {b3, Buy, 100, 2, 0}, {a1, Sell, 105, 4, 0}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		want[i].Priority = got[i].Priority
		if got[i] != want[i] {
			t.Fatalf("got %+v want %+v", got, want)
		}
	}
	if !(got[1].Priority < got[2].Priority) {
		t.Fatalf("queue priority not increasing within a level: %+v", got)
	}
	// Visible quantities agree with aggregated depth.
	bids, asks := h.depth()
	var sum int64
	for _, l := range append(bids, asks...) {
		sum += l.Qty
	}
	var sum2 int64
	for _, o := range got {
		sum2 += o.Visible
	}
	if sum != sum2 {
		t.Fatalf("depth %d vs resting %d", sum, sum2)
	}
	// An iceberg refill loses priority even though its displayed size is unchanged.
	before := got[3].Priority
	h.limit("e", Sell, 105, 1, GTC)
	h.do(Command{Kind: CmdNewOrder, Account: "f", Side: Buy, Type: Limit, TIF: IOC, Price: 105, Qty: 4})
	after := h.e.Book(h.s).Resting()
	last := after[len(after)-1]
	if last.ID != a1 || last.Visible != 4 || last.Priority <= before {
		t.Fatalf("iceberg refill: %+v (priority before %d)", after, before)
	}
}

func TestSessionVolumeAndLimitsFollowSettlement(t *testing.T) {
	e := New(nil)
	sp := Spec{Symbol: "X", PriceLimit: 10, DynamicBand: 5, MarketProtection: 2, Settlement: 100}
	e.Apply(Command{Kind: CmdAddInstrument, Symbol: "X", Spec: &sp})
	e.Apply(Command{Kind: CmdNewOrder, Symbol: "X", Account: "a", Side: Sell, Type: Limit, TIF: GTC, Price: 102, Qty: 3})
	e.Apply(Command{Kind: CmdNewOrder, Symbol: "X", Account: "b", Side: Buy, Type: Limit, TIF: GTC, Price: 102, Qty: 1})
	e.Apply(Command{Kind: CmdNewOrder, Symbol: "X", Account: "a", Side: Sell, Type: Limit, TIF: GTC, Price: 104, Qty: 1})
	e.Apply(Command{Kind: CmdNewOrder, Symbol: "X", Account: "b", Side: Buy, Type: Limit, TIF: GTC, Price: 104, Qty: 3})
	b := e.Book("X")
	if q, ticks := b.SessionVolume(); q != 4 || ticks != 102*3+104 {
		t.Fatalf("session volume %d %d", q, ticks)
	}
	snap := e.Snapshot()
	r, err := Restore(snap)
	if err != nil {
		t.Fatal(err)
	}
	if q, _ := r.Book("X").SessionVolume(); q != 4 {
		t.Fatal("session volume not in snapshot")
	}
	next := Spec{PriceLimit: 20, DynamicBand: 6, MarketProtection: 3}
	ev, _ := e.Apply(Command{Kind: CmdEndSession, Symbol: "X", Settlement: 103, Reason: "vwap", Spec: &next})
	if ev[len(ev)-1].Type != EvSessionEnded || ev[len(ev)-1].Reason != "vwap" || ev[len(ev)-1].Price != 103 {
		t.Fatalf("event %+v", ev)
	}
	if q, _ := b.SessionVolume(); q != 0 {
		t.Fatal("session volume not reset")
	}
	if s := b.Spec(); s.PriceLimit != 20 || s.DynamicBand != 6 || s.MarketProtection != 3 {
		t.Fatalf("limits %+v", s)
	}
	// A sell at 82 is outside 103 − 20.
	ev, _ = e.Apply(Command{Kind: CmdNewOrder, Symbol: "X", Account: "a", Side: Sell, Type: Limit, TIF: GTC, Price: 82, Qty: 1})
	if ev[0].Type != EvRejected {
		t.Fatalf("outside the new limit: %+v", ev)
	}
}
