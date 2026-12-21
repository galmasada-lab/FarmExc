package book

import "testing"

func spreadEngine(t *testing.T) *Engine {
	t.Helper()
	e := New(nil)
	for _, s := range []string{"A", "B"} {
		sp := Spec{Symbol: s, PriceLimit: 100, DynamicBand: 50, Settlement: 1000}
		e.Apply(Command{Kind: CmdAddInstrument, Symbol: s, Spec: &sp})
	}
	rest := func(sym, acct string, side Side, px, qty int64) {
		ev, _ := e.Apply(Command{Kind: CmdNewOrder, Symbol: sym, Account: acct, Side: side, Type: Limit, TIF: GTC, Price: px, Qty: qty})
		if ev[0].Type != EvAccepted {
			t.Fatalf("%+v", ev)
		}
	}
	rest("A", "mm", Sell, 1010, 2)
	rest("A", "mm", Sell, 1012, 3)
	rest("B", "mm", Buy, 1000, 5)
	return e
}

func TestSpreadAllOrNone(t *testing.T) {
	e := spreadEngine(t)
	// Buying 5 A and selling 5 B costs (2×1010 + 3×1012) − 5×1000 = 56 → average 11.2.
	ev, _ := e.Apply(Command{Kind: CmdSpread, Symbol: "A", Symbol2: "B", Account: "x", Side: Buy, Qty: 5, Price: 11})
	if len(ev) != 1 || ev[0].Type != EvRejected {
		t.Fatalf("limit 11 should refuse: %+v", ev)
	}
	if ev, _ = e.Apply(Command{Kind: CmdSpread, Symbol: "A", Symbol2: "B", Account: "x", Side: Buy, Qty: 6, Price: 20}); ev[0].Type != EvRejected {
		t.Fatalf("not enough quantity: %+v", ev)
	}
	ev, _ = e.Apply(Command{Kind: CmdSpread, Symbol: "A", Symbol2: "B", Account: "x", Side: Buy, Qty: 5, Price: 12})
	var boughtA, soldB int64
	for _, v := range ev {
		if v.Type == EvTrade && v.Symbol == "A" && v.Account == "x" && v.TakerSide == Buy {
			boughtA += v.Qty
		}
		if v.Type == EvTrade && v.Symbol == "B" && v.Account == "x" && v.TakerSide == Sell {
			soldB += v.Qty
		}
	}
	if boughtA != 5 || soldB != 5 {
		t.Fatalf("legs %d %d: %+v", boughtA, soldB, ev)
	}
	// Self-trade prevention: mm cannot spread against itself.
	e2 := spreadEngine(t)
	if ev, _ := e2.Apply(Command{Kind: CmdSpread, Symbol: "A", Symbol2: "B", Account: "mm", Side: Buy, Qty: 1, Price: 50}); ev[0].Type != EvRejected {
		t.Fatalf("self trade: %+v", ev)
	}
}

func TestBlockTrade(t *testing.T) {
	e := spreadEngine(t)
	ev, _ := e.Apply(Command{Kind: CmdBlockTrade, Symbol: "A", Account: "buyer", Account2: "seller", Qty: 7, Price: 1050, Reason: "efp"})
	if len(ev) != 1 || ev[0].Type != EvTrade || ev[0].Reason != "efp" || ev[0].Account != "buyer" || ev[0].MakerAccount != "seller" || ev[0].Qty != 7 {
		t.Fatalf("%+v", ev)
	}
	if _, ok := e.Book("A").Last(); ok {
		t.Fatal("a block trade must not set the last price")
	}
	if q, _ := e.Book("A").SessionVolume(); q != 0 {
		t.Fatal("a block trade must not count in the settlement VWAP")
	}
	for _, c := range []Command{
		{Kind: CmdBlockTrade, Symbol: "A", Account: "b", Account2: "b", Qty: 1, Price: 1000},
		{Kind: CmdBlockTrade, Symbol: "A", Account: "b", Account2: "s", Qty: 1, Price: 1200},
	} {
		if ev, _ := e.Apply(c); ev[0].Type != EvRejected {
			t.Fatalf("%+v accepted", c)
		}
	}
	// Replay from a snapshot keeps trade ids moving.
	s := e.Snapshot()
	r, _ := Restore(s)
	ev, _ = r.Apply(Command{Kind: CmdBlockTrade, Symbol: "A", Account: "b", Account2: "s", Qty: 1, Price: 1000})
	if ev[0].TradeID != s.TradeID+1 {
		t.Fatalf("trade id %d after %d", ev[0].TradeID, s.TradeID)
	}
}
