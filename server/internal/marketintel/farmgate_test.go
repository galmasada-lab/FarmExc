package marketintel

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func TestStagePrices(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	s := New(Config{}, db, nil, func() time.Time { return now }, nil)
	ctx := context.Background()
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	obs := []Obs{
		// Two wholesale markets, KES per 90 kg bag and per kg: 4,500/bag = 50/kg; 54/kg.
		{Source: "wfp", Country: "KE", Market: "Nairobi", Commodity: "maize", Item: "Maize (white)", Stage: "Wholesale", Unit: "90 KG", Currency: "KES", Freq: "W", Period: "2026-12-14", Value: 450000, FAO: 56},
		{Source: "wfp", Country: "KE", Market: "Eldoret", Commodity: "maize", Item: "Maize (white)", Stage: "Wholesale", Unit: "KG", Currency: "KES", Freq: "W", Period: "2026-12-07", Value: 5400, FAO: 56},
		// Retail at 70/kg; a price per piece is skipped; an old one is out of the window.
		{Source: "wfp", Country: "KE", Market: "Nairobi", Commodity: "maize", Item: "Maize flour", Stage: "Retail", Unit: "KG", Currency: "KES", Freq: "W", Period: "2026-12-14", Value: 7000, FAO: 56},
		{Source: "wfp", Country: "KE", Market: "Nairobi", Commodity: "maize", Item: "Maize cob", Stage: "Retail", Unit: "Unit", Currency: "KES", Freq: "W", Period: "2026-12-14", Value: 2000, FAO: 56},
		{Source: "wfp", Country: "KE", Market: "Kisumu", Commodity: "maize", Item: "Maize (white)", Stage: "Wholesale", Unit: "KG", Currency: "KES", Freq: "W", Period: "2026-06-01", Value: 9900, FAO: 56},
		// Another country does not leak in.
		{Source: "wfp", Country: "UG", Market: "Kampala", Commodity: "maize", Item: "Maize", Stage: "Wholesale", Unit: "KG", Currency: "UGX", Freq: "W", Period: "2026-12-14", Value: 120000, FAO: 56},
	}
	if _, err := s.store(ctx, obs, now); err != nil {
		t.Fatal(err)
	}
	ps, err := s.StagePrices(ctx, "ke", 56, 45)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].Stage != "wholesale" || ps[1].Stage != "retail" {
		t.Fatalf("stages %+v", ps)
	}
	if ps[0].Currency != "KES" || ps[0].MinorPerKg != 5200 || ps[0].Series != 2 || ps[0].Newest != "2026-12-14" {
		t.Fatalf("wholesale %+v", ps[0])
	}
	if ps[1].MinorPerKg != 7000 || ps[1].Series != 1 {
		t.Fatalf("retail %+v", ps[1])
	}
	ug, _ := s.StagePrices(ctx, "UG", 56, 45)
	if len(ug) != 1 || ug[0].MinorPerKg != 1200 { // UGX has no minor digits: 1,200 shillings
		t.Fatalf("uganda %+v", ug)
	}
}

func TestKgOfNotAWeight(t *testing.T) {
	for _, u := range []string{"Unit", "bunch", "Head", "litre", "dozen"} {
		if kg, ok := kgOf(u); ok {
			t.Errorf("%q read as %v kg", u, kg)
		}
	}
	for u, want := range map[string]float64{"KG": 1, "90 KG": 90, "100kg": 100, "$/caja 18 kg": 18, "t": 1000, "quintal": 100, "50 Kg bag": 50} {
		if kg, ok := kgOf(u); !ok || kg != want {
			t.Errorf("%q = %v %v, want %v", u, kg, ok, want)
		}
	}
}
