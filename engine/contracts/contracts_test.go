package contracts

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
)

// parseMoney turns "0.25", "1,000", "12.50" into cents.
func parseMoney(t *testing.T, s string) int64 {
	t.Helper()
	s = strings.NewReplacer(",", "", "$", "", "±", "").Replace(strings.TrimSpace(s))
	whole, frac, _ := strings.Cut(s, ".")
	frac = (frac + "00")[:2]
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		t.Fatalf("money %q: %v", s, err)
	}
	return n
}

// TestRegistryMatchesArchitecture reads the contract table in ARCHITECTURE.md and checks
// every number against the code, so the document and the engine cannot drift apart.
func TestRegistryMatchesArchitecture(t *testing.T) {
	raw, err := os.ReadFile("../../ARCHITECTURE.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "| FX-") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if len(cells) != 8 {
			t.Fatalf("table row has %d cells: %q", len(cells), line)
		}
		code := strings.TrimPrefix(cells[0], "FX-")
		p, ok := Lookup(code)
		if !ok {
			t.Errorf("%s in ARCHITECTURE.md but not in registry", cells[0])
			continue
		}
		rows++
		check := func(field, doc, code string) {
			if doc != code {
				t.Errorf("%s %s: ARCHITECTURE.md %q, code %q", p.Code, field, doc, code)
			}
		}
		check("name", cells[1], p.Name)
		check("size", cells[2], p.SizeLabel)
		check("quote", cells[3], "USD/"+map[bool]string{true: "t", false: p.Unit}[p.Unit == "t"])
		tick, value, _ := strings.Cut(cells[4], "(")
		check("tick", fmt.Sprint(parseMoney(t, tick)), fmt.Sprint(p.TickCents))
		check("tick value", fmt.Sprint(parseMoney(t, strings.TrimSuffix(value, ")"))), fmt.Sprint(p.TickValueCents()))
		check("daily limit", fmt.Sprint(parseMoney(t, cells[5])), fmt.Sprint(p.LimitCents))
		check("match", cells[6], map[book.MatchAlgo]string{book.FIFO: "FIFO", book.ProRata: "Pro-rata"}[p.Algo])
		check("settlement", cells[7], p.SettleLabel)
	}
	if rows != len(Products) {
		t.Fatalf("ARCHITECTURE.md lists %d contracts, registry has %d", rows, len(Products))
	}
}

func TestTickMath(t *testing.T) {
	wht, _ := Lookup("WHT")
	if wht.TickValueCents() != 1_250 || wht.LimitTicks() != 100 {
		t.Fatalf("wheat tick value %d limit ticks %d", wht.TickValueCents(), wht.LimitTicks())
	}
	ticks, err := wht.ToTicks(23_475) // $234.75/t
	if err != nil || ticks != 939 || wht.ToCents(ticks) != 23_475 {
		t.Fatalf("ticks %d err %v", ticks, err)
	}
	if _, err := wht.ToTicks(23_470); err == nil {
		t.Fatal("off-grid price accepted")
	}
	// 3 contracts of 50 t at $234.75 = $35,212.50
	if n := wht.NotionalCents(939, 3); n != 3_521_250 {
		t.Fatalf("notional %d", n)
	}
	for _, p := range Products {
		if p.LimitCents%p.TickCents != 0 {
			t.Errorf("%s: daily limit not a whole number of ticks", p.Code)
		}
		if p.Settlement != SpotOnly && len(p.Months) == 0 {
			t.Errorf("%s: futures product without months", p.Code)
		}
	}
}

func TestLastTradingDay(t *testing.T) {
	cases := map[string]string{
		"2026-12": "2026-12-14", // Monday
		"2027-03": "2027-03-12", // 14th is Sunday -> Friday 12th
		"2027-02": "2027-02-12", // 14th is Sunday
		"2026-11": "2026-11-13", // 14th is Saturday
	}
	for ym, want := range cases {
		var y, m int
		fmt.Sscanf(ym, "%d-%d", &y, &m)
		if got := LastTradingDay(y, time.Month(m)).Format("2006-01-02"); got != want {
			t.Errorf("%s: %s, want %s", ym, got, want)
		}
	}
}

func TestListingAndSymbols(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	wht, _ := Lookup("WHT")
	var syms []string
	for _, c := range wht.Listed(now, 12) {
		syms = append(syms, c.Symbol)
	}
	want := "FX-WHT-SPOT FX-WHT-Z26 FX-WHT-H27 FX-WHT-K27 FX-WHT-N27 FX-WHT-U27"
	if got := strings.Join(syms, " "); got != want {
		t.Fatalf("listed %s\nwant   %s", got, want)
	}
	// After the December last trading day, Z26 is gone and Z27 appears at a 12-month horizon.
	later := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	got := wht.Listed(later, 12)
	if got[1].Symbol != "FX-WHT-H27" || got[len(got)-1].Symbol != "FX-WHT-Z27" {
		t.Fatalf("after expiry: %v", got)
	}
	dte, _ := Lookup("DTE")
	if l := dte.Listed(now, 12); len(l) != 1 || !l[0].IsSpot() {
		t.Fatalf("spot-only product listed futures: %v", l)
	}
	for _, c := range All(now, 12) {
		back, err := ParseSymbol(c.Symbol)
		if err != nil || back.Symbol != c.Symbol || !back.Month.Equal(c.Month) || !back.LastDay.Equal(c.LastDay) {
			t.Errorf("round trip %s: %+v %v", c.Symbol, back, err)
		}
	}
	for _, bad := range []string{"FX-WHT-Q27", "FX-DTE-Z26", "FX-NOPE-SPOT", "WHT-Z26", "FX-WHT-Z2"} {
		if _, err := ParseSymbol(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// TestSpecsTradeInEngine lists every contract into a real engine and trades one lot in each.
func TestSpecsTradeInEngine(t *testing.T) {
	e := book.New(nil)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	n := 0
	for _, c := range All(now, 12) {
		settle := c.Product.TickCents * 1_000
		spec, err := c.Spec(settle)
		if err != nil {
			t.Fatal(err)
		}
		if ev, _ := e.Apply(book.Command{Kind: book.CmdAddInstrument, Symbol: c.Symbol, Spec: &spec}); ev[0].Type != book.EvInstrumentAdded {
			t.Fatalf("%s: %+v", c.Symbol, ev)
		}
		e.Apply(book.Command{Kind: book.CmdNewOrder, Symbol: c.Symbol, Account: "s", Side: book.Sell, Type: book.Limit, TIF: book.GTC, Price: 1_001, Qty: 2})
		ev, _ := e.Apply(book.Command{Kind: book.CmdNewOrder, Symbol: c.Symbol, Account: "b", Side: book.Buy, Type: book.Limit, TIF: book.GTC, Price: 1_001, Qty: 1})
		if len(ev) != 2 || ev[1].Type != book.EvTrade {
			t.Fatalf("%s did not trade: %+v", c.Symbol, ev)
		}
		// One tick beyond the daily limit is refused.
		out := 1_000 + c.Product.LimitTicks() + 1
		if ev, _ := e.Apply(book.Command{Kind: book.CmdNewOrder, Symbol: c.Symbol, Account: "b", Side: book.Buy, Type: book.Limit, TIF: book.GTC, Price: out, Qty: 1}); ev[0].Type != book.EvRejected {
			t.Fatalf("%s accepted price beyond limit", c.Symbol)
		}
		n++
	}
	if n < 60 {
		t.Fatalf("only %d contracts listed", n)
	}
	t.Logf("%d contracts listed and traded", n)
}
