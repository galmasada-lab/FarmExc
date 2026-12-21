package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/fx"
)

func TestFXRoute(t *testing.T) {
	svc := fx.New(fx.Config{}, nil, nil, nil, nil)
	if err := svc.Put(context.Background(), map[string]fx.Rate{"KES": {Currency: "KES", Day: "2026-12-19", PerUSD: 129_250_000, Source: "erapi"}}); err != nil {
		t.Fatal(err)
	}
	s := &Server{FX: svc}
	h := http.NewServeMux()
	s.fxRoutes(h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/fx", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var env struct {
		Mode string   `json:"mode"`
		Data fx.Rates `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Mode != "simulation" || env.Data.Rates["KES"].PerUSD != 129_250_000 || env.Data.Rates["USD"].PerUSD != fx.Micro || env.Data.Countries["KE"] != "KES" {
		t.Fatalf("body %s", rec.Body)
	}
	rec = httptest.NewRecorder()
	(&Server{}).fxLatest(rec, httptest.NewRequest("GET", "/api/v1/fx", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured: %d", rec.Code)
	}
}
