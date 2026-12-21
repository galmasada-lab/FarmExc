package reports

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/delivery"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func open(t *testing.T) (*ledger.Ledger, *Service) {
	t.Helper()
	l, err := ledger.Open(context.Background(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, &Service{DB: l.DB, Now: func() time.Time { return time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC) }}
}

// G4: the table shows exactly what the daily close posted, the last close of a day winning.
func TestSettlementsEqualDailyClose(t *testing.T) {
	l, s := open(t)
	ctx := context.Background()
	day, err := s.Settlements(ctx, "")
	if err != nil || day.Date != "" || len(day.Rows) != 0 || len(day.Dates) != 0 || !strings.Contains(day.Methodology, "volume-weighted average price") || !day.Simulated {
		t.Fatalf("empty %+v %v", day, err)
	}
	d1 := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	d2 := d1.AddDate(0, 0, 1)
	posted := []ledger.Settle{
		{Shard: 0, Seq: 1, TSNanos: d1.UnixNano(), Symbol: "FX-WHT-H27", PriceCents: 21_450, Size: 50},
		{Shard: 0, Seq: 2, TSNanos: d1.UnixNano(), Symbol: "FX-WHT-SPOT", PriceCents: 21_000, Size: 50},
		{Shard: 1, Seq: 3, TSNanos: d2.UnixNano(), Symbol: "FX-WHT-H27", PriceCents: 21_600, Size: 50},
		{Shard: 1, Seq: 4, TSNanos: d2.Add(time.Hour).UnixNano(), Symbol: "FX-WHT-H27", PriceCents: 21_700, Size: 50, Method: "vwap"},
	}
	if err := l.PostBatch(ctx, 0, 2, nil, posted[:2]); err != nil {
		t.Fatal(err)
	}
	if err := l.PostBatch(ctx, 1, 4, nil, posted[2:]); err != nil {
		t.Fatal(err)
	}
	day, err = s.Settlements(ctx, "")
	if err != nil || day.Date != "2026-12-08" || strings.Join(day.Dates, ",") != "2026-12-08,2026-12-07" || len(day.Rows) != 1 {
		t.Fatalf("latest %+v %v", day, err)
	}
	if r := day.Rows[0]; r.Symbol != "FX-WHT-H27" || r.SettlementCents != 21_700 || r.Method != "vwap" || r.Product != "WHT" || r.Month != "2027-03" || r.Unit == "" || r.ProductName == "" {
		t.Fatalf("row %+v", r)
	}
	day, _ = s.Settlements(ctx, "2026-12-07")
	if len(day.Rows) != 2 || day.Rows[0].SettlementCents != 21_450 || day.Rows[1].Symbol != "FX-WHT-SPOT" || day.Rows[1].Month != "" {
		t.Fatalf("7 Dec %+v", day.Rows)
	}
	// Exactly what the ledger stored.
	var stored int64
	if err := l.DB.QueryRow(`SELECT settlement_cents FROM settlements WHERE symbol = 'FX-WHT-SPOT'`).Scan(&stored); err != nil || stored != day.Rows[1].SettlementCents {
		t.Fatalf("stored %d %v", stored, err)
	}
	if day, _ := s.Settlements(ctx, "2026-11-01"); len(day.Rows) != 0 || day.Date != "2026-11-01" {
		t.Fatalf("empty day %+v", day)
	}
	if _, err := s.Settlements(ctx, "7 Dec"); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad date accepted")
	}
}

// G5: outstanding receipts by product, grade and location; no owner or warehouse in the output.
func TestStocksAndVerified(t *testing.T) {
	l, s := open(t)
	ctx := context.Background()
	d := &delivery.Service{L: l}
	for _, r := range []delivery.Receipt{
		{Product: "WHT", Grade: "No. 2", Units: 500, Location: "Odesa", Warehouse: "Silo 4", Owner: "alice"},
		{Product: "WHT", Grade: "No. 2", Units: 250, Location: "Odesa", Warehouse: "Silo 9", Owner: "bob"},
		{Product: "WHT", Grade: "No. 1", Units: 100, Location: "Constanta", Warehouse: "Port silo", Owner: "alice"},
	} {
		if _, err := d.IssueReceipt(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.DB.Exec(`INSERT INTO receipts (product, grade, units, location, warehouse, owner, status) VALUES ('WHT', 'No. 1', 999, 'Constanta', 'x', 'carol', 'cancelled')`); err != nil {
		t.Fatal(err)
	}
	rep, err := s.Stocks(ctx)
	if err != nil || rep.Week != "2026-W50" || !rep.Simulated || len(rep.Rows) != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	if r := rep.Rows[1]; r.Grade != "No. 2" || r.Location != "Odesa" || r.Receipts != 2 || r.Units != 750 || r.Encumbered != 0 || r.ProductName == "" {
		t.Fatalf("Odesa %+v", r)
	}
	if rep.Rows[0].Units != 100 {
		t.Fatal("cancelled receipt counted")
	}
	for _, r := range rep.Rows {
		for _, bad := range []string{"alice", "bob", "Silo"} {
			if strings.Contains(r.Location+r.Grade+r.Product+r.ProductName, bad) {
				t.Fatalf("personal or warehouse data in %+v", r)
			}
		}
	}

	// G3: only approved profiles count as verified.
	for _, q := range []string{
		`INSERT INTO kyc_profiles (account, account_type, legal_name, country, beneficial_owner, owner_key, status, submitted_ms) VALUES ('alice', 'farmer', 'A', 'BD', 'A', 'k1', 'approved', 1)`,
		`INSERT INTO kyc_profiles (account, account_type, legal_name, country, beneficial_owner, owner_key, status, submitted_ms) VALUES ('bob', 'trader', 'B', 'BD', 'B', 'k2', 'submitted', 1)`,
		`INSERT INTO kyc_profiles (account, account_type, legal_name, country, beneficial_owner, owner_key, status, submitted_ms) VALUES ('coop-x', 'cooperative', 'C', 'BD', 'C', 'k3', 'approved', 1)`,
	} {
		if _, err := l.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	v, err := s.Verified(ctx, []string{"alice", "bob", "coop-x", "nobody"})
	if err != nil || len(v) != 2 || v["alice"] != "farmer" || v["coop-x"] != "cooperative" {
		t.Fatalf("%v %v", v, err)
	}
	if v, _ := s.Verified(ctx, nil); len(v) != 0 {
		t.Fatal("empty lookup")
	}
	if _, err := s.Verified(ctx, make([]string, MaxVerifiedLookup+1)); !errors.Is(err, ErrInvalid) {
		t.Fatal("too many accounts")
	}
}
