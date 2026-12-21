package session

import (
	"testing"

	"github.com/galmasada-lab/farmexc/engine/contracts"
)

func con(t *testing.T, sym string) contracts.Contract {
	t.Helper()
	c, err := contracts.ParseSymbol(sym)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDecideHierarchy(t *testing.T) {
	h27, k27, n27, u27 := con(t, "FX-WHT-H27"), con(t, "FX-WHT-K27"), con(t, "FX-WHT-N27"), con(t, "FX-WHT-U27")
	spot := con(t, "FX-WHT-SPOT")
	crn := con(t, "FX-CRN-H27")
	ins := []Input{
		// 1: 6 contracts at 920 and 930 → VWAP 925 (manipulating last trade to 940 with 1 lot does little).
		{Contract: h27, Prior: 900, Qty: 7, Ticks: 920*3 + 930*3 + 940, Limit: 100, Band: 25},
		// 2: tight market 905/909 → 907.
		{Contract: k27, Prior: 900, Bid: 905, Ask: 909, Limit: 100, Band: 25},
		// 3: one contract at 950, wide market → thin VWAP.
		{Contract: n27, Prior: 900, Qty: 1, Ticks: 950, Bid: 800, Ask: 990, Limit: 100, Band: 25},
		// 4: nothing → prior + the most active month's move (H27 settles 927, +27).
		{Contract: u27, Prior: 880, Limit: 100, Band: 25},
		// Spot with nothing keeps its prior.
		{Contract: spot, Prior: 910, Limit: 100, Band: 25},
		// 5 with limit: VWAP far above the limit settles at the limit and expands the next limit.
		{Contract: crn, Prior: 760, Qty: 10, Ticks: 10 * 900, Limit: 80, Band: 20},
	}
	r := Decide(ins)
	check := func(sym string, px int64, m string) {
		t.Helper()
		if got := r[sym]; got.Price != px || got.Method != m {
			t.Errorf("%s: %d %s, want %d %s", sym, got.Price, got.Method, px, m)
		}
	}
	check("FX-WHT-H27", 927, MethodVWAP) // (2760+2790+940)/7 = 927.1
	check("FX-WHT-K27", 907, MethodMid)
	check("FX-WHT-N27", 950, MethodThinVWAP)
	check("FX-WHT-U27", 907, MethodSpread) // 880 + (927 − 900)
	check("FX-WHT-SPOT", 910, MethodPrior)
	check("FX-CRN-H27", 840, MethodVWAP) // 760 + 80
	if !r["FX-CRN-H27"].AtLimit || r["FX-WHT-H27"].AtLimit {
		t.Fatal("limit flag")
	}
	crnP, _ := contracts.Lookup("CRN")
	if got, want := r["FX-CRN-H27"].Next.PriceLimit, crnP.DailyLimitTicks(840, true); got != want {
		t.Fatalf("expanded limit %d, want %d", got, want)
	}
	if r := Decide([]Input{{Contract: h27}}); r["FX-WHT-H27"].HasPrice || r["FX-WHT-H27"].Method != MethodNone {
		t.Fatalf("no price: %+v", r)
	}
}
