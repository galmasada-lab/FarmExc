package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

type fakeMI struct{ got marketintel.Filter }

func (f *fakeMI) Sources() []marketintel.Source { return []marketintel.Source{{ID: "wfp", On: true}} }
func (f *fakeMI) Status(context.Context) ([]marketintel.SyncStatus, error) {
	return []marketintel.SyncStatus{{Source: "wfp", Rows: 5}}, nil
}
func (f *fakeMI) Commodities(context.Context) ([]marketintel.Commodity, error) {
	return []marketintel.Commodity{{ID: "wheat", Series: 3}}, nil
}
func (f *fakeMI) Countries(context.Context) ([]marketintel.CountryCover, error) {
	return []marketintel.CountryCover{{Country: "KE", Series: 4, Sources: []string{"wfp"}, Latest: "2026-11-15"}}, nil
}
func (f *fakeMI) Latest(_ context.Context, fl marketintel.Filter, _ int) ([]marketintel.Series, error) {
	f.got = fl
	return []marketintel.Series{{Source: "eu-agrifood", Item: "Milling wheat", Latest: marketintel.Point{Period: "2026-12-07", Value: 23965}}}, nil
}
func (f *fakeMI) History(_ context.Context, fl marketintel.Filter, _ int) ([]marketintel.Point, error) {
	f.got = fl
	return []marketintel.Point{{Period: "2026-12-07", Value: 23965}}, nil
}

func TestMarketIntelRoutes(t *testing.T) {
	mi := &fakeMI{}
	ts := httptest.NewServer((&Server{MarketIntel: mi}).Handler())
	defer ts.Close()
	get := func(path string, want int) map[string]any {
		t.Helper()
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: %d, want %d", path, resp.StatusCode, want)
		}
		var env map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&env)
		return env
	}
	if d := get("/api/v1/official/sources", 200)["data"].(map[string]any); len(d["sources"].([]any)) != 1 || len(d["sync"].([]any)) != 1 {
		t.Fatalf("sources %v", d)
	}
	get("/api/v1/official/commodities", 200)
	if d := get("/api/v1/official/countries", 200)["data"].([]any); len(d) != 1 {
		t.Fatalf("countries %v", d)
	}
	get("/api/v1/official/prices", 400)
	get("/api/v1/official/prices?commodity=wheat&country=fr", 200)
	if mi.got.Commodity != "wheat" || mi.got.Country != "fr" {
		t.Fatalf("filter %+v", mi.got)
	}
	get("/api/v1/official/prices?country=KE", 200)
	if mi.got.Commodity != "" || mi.got.Country != "KE" {
		t.Fatalf("filter %+v", mi.got)
	}
	get("/api/v1/official/prices?source=fao-ffpi", 200)
	get("/api/v1/official/prices?country=KENYA", 400)
	get("/api/v1/official/history?source=eu-agrifood&country=FR", 400)
	get("/api/v1/official/history?source=eu-agrifood&country=FR&market=Rouen&item=Milling+wheat&stage=x&unit=t", 200)
	if mi.got.Market != "Rouen" || mi.got.Item != "Milling wheat" {
		t.Fatalf("filter %+v", mi.got)
	}
	off := httptest.NewServer((&Server{}).Handler())
	defer off.Close()
	resp, err := http.Get(off.URL + "/api/v1/official/commodities")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("not configured: %d", resp.StatusCode)
	}
}
