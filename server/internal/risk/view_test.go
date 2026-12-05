package risk

import (
	"errors"
	"math/rand"
	"testing"

	"github.com/galmasada-lab/farmexc/engine/book"
)

func TestOpenOrdersAndPreview(t *testing.T) {
	g := newRig(t, t.TempDir(), nil)
	g.risk.Deposit("alice", 10_000_00)
	g.risk.Deposit("mm-sim-1", 10_000_000_00)
	const fut = "FX-WHT-H27"

	if got := g.risk.OpenOrders("alice"); len(got) != 0 {
		t.Fatalf("new account has orders: %+v", got)
	}
	cmd := book.Command{Kind: book.CmdNewOrder, Symbol: fut, Account: "alice", Side: book.Buy, Type: book.Limit, TIF: book.GTC, Price: ticks(t, fut, 23000), Qty: 7}
	pv, err := g.risk.PreviewNew("alice", cmd)
	if err != nil {
		t.Fatal(err)
	}
	// 7 × 50 t × $230 = $80,500 notional; initial margin 7 × $1,375; fee at most 7 × $1.50.
	if pv.NotionalCents != 7*50*23000 || pv.MaxFeeCents != 7*150 || pv.Decision != nil {
		t.Fatalf("preview %+v", pv)
	}
	if pv.Now.Initial != 0 || pv.After.Initial != 7*137_500 || pv.After.Available != 10_000_00-7*137_500 {
		t.Fatalf("preview figures %+v", pv)
	}
	// The preview changed nothing.
	if f, _ := g.risk.Summary("alice"); f.Initial != 0 || len(g.risk.OpenOrders("alice")) != 0 {
		t.Fatalf("preview left state behind: %+v", f)
	}

	if _, err := g.place(t, "alice", fut, book.Buy, book.Limit, 23000, 7); err != nil {
		t.Fatal(err)
	}
	pv, err = g.risk.PreviewNew("alice", book.Command{Symbol: fut, Side: book.Buy, Type: book.Limit, Price: ticks(t, fut, 23000), Qty: 1})
	if err != nil || !errors.Is(pv.Decision, ErrInsufficient) {
		t.Fatalf("8th contract preview: %+v, %v", pv, err)
	}
	// A market order has no notional but still a fee.
	pv, err = g.risk.PreviewNew("alice", book.Command{Symbol: fut, Side: book.Sell, Type: book.Market, Qty: 2})
	if err != nil || pv.NotionalCents != 0 || pv.MaxFeeCents != 300 || pv.Decision != nil {
		t.Fatalf("market sell preview: %+v, %v", pv, err)
	}
	if _, err := g.risk.PreviewNew("alice", book.Command{Symbol: "FX-NOPE-H27", Side: book.Buy, Type: book.Limit, Price: 1, Qty: 1}); err == nil {
		t.Fatal("unknown symbol previewed")
	}
	if _, err := g.risk.PreviewNew("alice", book.Command{Symbol: fut, Side: book.Buy, Type: book.Limit, Price: 1, Qty: 0}); err == nil {
		t.Fatal("zero quantity previewed")
	}

	// Partly filled: 3 of 7 trade with the market maker.
	if _, err := g.place(t, "mm-sim-1", fut, book.Sell, book.Limit, 23000, 3); err != nil {
		t.Fatal(err)
	}
	oo := g.risk.OpenOrders("alice")
	if len(oo) != 1 || oo[0].Symbol != fut || oo[0].Side != book.Buy || oo[0].PriceCents != 23000 || oo[0].Qty != 7 || oo[0].Filled != 3 || oo[0].ID == 0 {
		t.Fatalf("open orders %+v", oo)
	}
	// Fully filled orders disappear.
	if _, err := g.place(t, "mm-sim-1", fut, book.Sell, book.Limit, 23000, 4); err != nil {
		t.Fatal(err)
	}
	if oo := g.risk.OpenOrders("alice"); len(oo) != 0 {
		t.Fatalf("filled order still open: %+v", oo)
	}
}

// The preview's decision is the pre-trade check's decision, for random accounts and orders.
func TestPreviewAgreesWithCheck(t *testing.T) {
	g := newRig(t, t.TempDir(), nil)
	rng := rand.New(rand.NewSource(7))
	syms := []string{"FX-WHT-H27", "FX-CRN-H27", "FX-KCA-H27", "FX-WHT-SPOT", "FX-CRN-K27"}
	mid := map[string]int64{"FX-WHT-H27": 23000, "FX-CRN-H27": 19000, "FX-KCA-H27": 850000, "FX-WHT-SPOT": 23000, "FX-CRN-K27": 19000}
	accts := []string{"a1", "a2", "a3"}
	for _, a := range accts {
		g.risk.Deposit(a, int64(rng.Intn(200_000_00)+1_000_00))
	}
	for i := 0; i < 600; i++ {
		a := accts[rng.Intn(len(accts))]
		sym := syms[rng.Intn(len(syms))]
		c, _ := product(sym)
		side := book.Side(rng.Intn(2))
		typ := book.Limit
		var price int64
		if rng.Intn(5) == 0 {
			typ = book.Market
		} else {
			off := int64(rng.Intn(9)-4) * c.Product.TickCents
			price = ticks(t, sym, mid[sym]+off)
		}
		qty := int64(rng.Intn(6) + 1)
		cmd := book.Command{Kind: book.CmdNewOrder, Symbol: sym, Account: a, Side: side, Type: typ, TIF: book.GTC, Price: price, Qty: qty}
		pv, err := g.risk.PreviewNew(a, cmd)
		if err != nil {
			t.Fatal(err)
		}
		unlock := g.risk.Lock(a)
		chk := g.risk.CheckNew(a, cmd)
		if (chk == nil) != (pv.Decision == nil) {
			unlock()
			t.Fatalf("step %d: preview %v, check %v", i, pv.Decision, chk)
		}
		if pv.After.Initial < 0 || pv.Now.Initial < 0 || pv.MaxFeeCents != qty*150 {
			unlock()
			t.Fatalf("step %d: figures %+v", i, pv)
		}
		if chk == nil {
			sh, _ := g.r.For(sym)
			if _, err := sh.Submit(cmd); err != nil {
				unlock()
				t.Fatal(err)
			}
		}
		unlock()
	}
	// Every open order the risk engine lists has quantity left and sorted keys.
	for _, a := range accts {
		oo := g.risk.OpenOrders(a)
		for i, o := range oo {
			if o.Qty-o.Filled <= 0 || (i > 0 && (oo[i-1].Symbol > o.Symbol || (oo[i-1].Symbol == o.Symbol && oo[i-1].ID >= o.ID))) {
				t.Fatalf("%s open orders %+v", a, oo)
			}
		}
	}
}
