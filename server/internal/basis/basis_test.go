package basis

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/fx"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

type fakeRates struct{}

func (fakeRates) Latest(context.Context) (fx.Rates, error) {
	return fx.Rates{Rates: map[string]fx.Rate{
		"USD": {Currency: "USD", PerUSD: fx.Micro, Digits: 2},
		"EUR": {Currency: "EUR", PerUSD: 800_000, Digits: 2},    // 0.8 EUR per USD
		"TWD": {Currency: "TWD", PerUSD: 32_000_000, Digits: 2}, // 32 TWD per USD
	}, Updated: "2026-12-18", Attributions: []string{fx.ECBAttribution}}, nil
}

func TestBasisTable(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE ref_observations (source text, country text, market text, commodity text, item text, stage text,
		unit text, currency text, freq text, period date, value bigint, fetched_ms bigint, fao int)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ref_observations VALUES
		('eu-agrifood','FR','Rouen','wheat','Milling wheat','delivered port','t','EUR','W','2026-12-08',18800,0,0),
		('eu-agrifood','FR','Rouen','wheat','Milling wheat','delivered port','t','EUR','W','2026-12-15',19200,0,0),
		('tw-moa','TW','','wheat','Wheat','wholesale','kg','TWD','D','2026-12-18',900,0,0),
		('wfp','KE','Nairobi','wheat','Wheat','retail','kg','KES','M','2026-12-01',9000,0,0),
		('old','DE','','wheat','Wheat','producer','t','EUR','M','2026-01-01',15000,0,0),
		('uk','GB','','wheat','Wheat','spot','bu','USD','W','2026-12-15',600,0,0)`); err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: db, FX: fakeRates{}, Now: func() time.Time { return time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC) }}
	tb, err := s.Table(context.Background(), "WHT", "FX-WHT-H27", 23000)
	if err != nil {
		t.Fatal(err)
	}
	// FR: €192/t ÷ 0.8 = $240 → +$10 basis. TW: 9 TWD/kg ÷ 32 = $0.28125/kg → $281.25/t → +$51.25.
	// KES has no rate, the old DE price is past 120 days and bushels are not converted.
	if len(tb.Rows) != 2 {
		t.Fatalf("rows %+v", tb.Rows)
	}
	fr, tw := tb.Rows[0], tb.Rows[1]
	if fr.Country != "FR" || fr.Period != "2026-12-15" || fr.CashCents != 24000 || fr.BasisCents != 1000 {
		t.Fatalf("FR %+v", fr)
	}
	if tw.Country != "TW" || tw.CashCents != 28125 || tw.BasisCents != 5125 {
		t.Fatalf("TW %+v", tw)
	}
	if tb.FuturesCents != 23000 || tb.Futures != "FX-WHT-H27" || len(tb.Attributions) != 1 || !tb.Simulated {
		t.Fatalf("%+v", tb)
	}
	if _, err := s.Table(context.Background(), "LCT", "FX-LCT-G27", 480000); err != ErrProduct {
		t.Fatal(err)
	}
}
