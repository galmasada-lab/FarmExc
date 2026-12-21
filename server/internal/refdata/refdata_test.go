package refdata

import (
	"context"
	"database/sql"
	"testing"

	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func TestEveryProductHasAnOnGridPrice(t *testing.T) {
	if len(OpeningCents) != len(contracts.Products) {
		t.Fatalf("%d prices for %d products", len(OpeningCents), len(contracts.Products))
	}
	for _, p := range contracts.Products {
		c, ok := OpeningCents[p.Code]
		if !ok {
			t.Fatalf("%s: no opening price", p.Code)
		}
		ticks, err := p.ToTicks(c)
		if err != nil {
			t.Fatal(err)
		}
		if ticks <= p.LimitTicks() {
			t.Errorf("%s: opening price %d ticks is not above the daily limit %d", p.Code, ticks, p.LimitTicks())
		}
	}
}

func TestOfficialOpening(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE ref_observations (source text, country text, market text, commodity text, item text, stage text,
		unit text, currency text, freq text, period date, value bigint, fetched_ms bigint)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ref_observations VALUES
		('worldbank-pink','WLD','','wheat','Wheat, US HRW','world','mt','USD','M','2026-10-01',24013,0),
		('worldbank-pink','WLD','','wheat','Wheat, US HRW','world','mt','USD','M','2026-11-01',25190,0),
		('worldbank-pink','WLD','','coffee','Coffee, Arabica','world','kg','USD','M','2026-11-01',812,0),
		('worldbank-pink','WLD','','cocoa','Cocoa','world','kg','USD','M','2026-11-01',99999,0)`); err != nil {
		t.Fatal(err)
	}
	refs, err := Official(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if r := refs["WHT"]; r.Cents != 25175 || r.Period != "2026-11-01" || r.OutOfRange { // $251.90 down to the 25-cent tick
		t.Fatalf("wheat %+v", r)
	}
	if r := refs["KCA"]; r.Cents != 812_000 || r.OutOfRange {
		t.Fatalf("coffee %+v", r)
	}
	if r := refs["CCO"]; !r.OutOfRange { // $999.99/kg is not a cocoa price
		t.Fatalf("cocoa %+v", r)
	}
	open := OpeningWith(refs)
	for sym, want := range map[string]int64{"FX-WHT-H27": 25175, "FX-CCO-H27": OpeningCents["CCO"], "FX-LCT-G27": OpeningCents["LCT"]} {
		c, _ := contracts.ParseSymbol(sym)
		if got := open(c); got != want {
			t.Errorf("%s opens at %d, want %d", sym, got, want)
		}
	}
}
