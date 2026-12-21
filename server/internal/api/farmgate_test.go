package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/fx"
	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

type fakeStages struct {
	fakeMI
	stages []marketintel.StagePrice
}

func (f *fakeStages) StagePrices(_ context.Context, _ string, _, _ int) ([]marketintel.StagePrice, error) {
	return f.stages, nil
}

func TestFarmGate(t *testing.T) {
	rates := fx.New(fx.Config{}, nil, nil, nil, nil)
	rates.Put(context.Background(), map[string]fx.Rate{"KES": {Currency: "KES", Day: "2026-12-19", PerUSD: 130_000_000, Source: "erapi"}})
	mi := &fakeStages{stages: []marketintel.StagePrice{{Stage: "wholesale", Currency: "KES", MinorPerKg: 5200, Series: 2}}}
	ts := httptest.NewServer((&Server{MarketIntel: mi, FX: rates}).Handler())
	defer ts.Close()
	get := func(q string) (int, FarmGate) {
		resp, err := http.Get(ts.URL + "/api/v1/farmgate?" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var env struct {
			Data FarmGate `json:"data"`
		}
		json.NewDecoder(resp.Body).Decode(&env)
		return resp.StatusCode, env.Data
	}
	code, fg := get("fao=56&country=KE&km=100&loadKg=5000&commissionPct=5")
	// Truck: $100 + 100 km × $0.90 = $190 for 26 t; a 5 t load pays a quarter: $47.50 = KES 6,175;
	// per kg 1.235 → 124 cents (rounded); commission 5% of 52.00 = 2.60.
	if code != 200 || fg.Basis != "wholesale" || fg.TransportPerKg != 124 || fg.CommissionPerKg != 260 || fg.NetPerKg != 5200-124-260 || fg.FarmExcFeePerKg != 0 {
		t.Fatalf("%d %+v", code, fg)
	}
	if code, _ := get("fao=56&country=KE&km=99999"); code != 400 {
		t.Fatalf("bad km: %d", code)
	}
	if code, _ := get("country=KE"); code != 400 {
		t.Fatalf("no product: %d", code)
	}
	// A published producer price is the farm-gate price itself.
	mi.stages = append([]marketintel.StagePrice{{Stage: "producer", Currency: "KES", MinorPerKg: 4300}}, mi.stages...)
	if _, fg := get("fao=56&country=KE"); fg.Basis != "producer" || fg.NetPerKg != 4300 || fg.TransportPerKg != 0 {
		t.Fatalf("producer %+v", fg)
	}
	mi.stages = nil
	if code, _ := get("fao=56&country=KE"); code != 404 {
		t.Fatalf("no data: %d", code)
	}
}
