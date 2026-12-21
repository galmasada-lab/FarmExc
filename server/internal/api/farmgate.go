package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

// Farm-gate net price: "what would I actually get at my farm today?" The official market price
// of the product in the farmer's country, less trucking to that market (the logistics road
// table, an estimate) and the market's commission. Everything in the farmer's currency, integers.

type stagePricer interface {
	StagePrices(ctx context.Context, country string, fao, days int) ([]marketintel.StagePrice, error)
}

// FarmGate is the body of GET /api/v1/farmgate.
type FarmGate struct {
	Country  string `json:"country"`
	FAO      int    `json:"fao"`
	Currency string `json:"currency"`
	// Basis is the stage the net price starts from: producer (a published farm-gate price) or
	// wholesale (a market price, less costs).
	Basis           string                   `json:"basis"`
	MarketPerKg     int64                    `json:"marketMinorPerKg"`
	TransportPerKg  int64                    `json:"transportMinorPerKg"`
	CommissionPerKg int64                    `json:"commissionMinorPerKg"`
	FarmExcFeePerKg int64                    `json:"farmexcFeeMinorPerKg"` // 0: farmers' first year is free
	NetPerKg        int64                    `json:"netMinorPerKg"`
	Km              int64                    `json:"km"`
	LoadKg          int64                    `json:"loadKg"`
	CommissionPct   int64                    `json:"commissionPct"`
	Stages          []marketintel.StagePrice `json:"stages"`
	FXNote          string                   `json:"fxNote,omitempty"`
	Estimate        string                   `json:"estimate"`
}

func (s *Server) farmGateRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/farmgate", s.farmGate)
}

func qInt(r *http.Request, k string, def, lo, hi int64) (int64, bool) {
	v := r.URL.Query().Get(k)
	if v == "" {
		return def, true
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil && n >= lo && n <= hi
}

func (s *Server) farmGate(w http.ResponseWriter, r *http.Request) {
	sp, ok := s.MarketIntel.(stagePricer)
	if s.MarketIntel == nil || !ok {
		fail(w, http.StatusServiceUnavailable, "official market data not configured")
		return
	}
	q := r.URL.Query()
	country := q.Get("country")
	fao, err := strconv.Atoi(q.Get("fao"))
	if err != nil || fao <= 0 || len(country) != 2 {
		fail(w, http.StatusBadRequest, "fao (product code) and country (ISO alpha-2) are required")
		return
	}
	km, ok1 := qInt(r, "km", 50, 0, 2000)
	load, ok2 := qInt(r, "loadKg", 5000, 100, 30000)
	comm, ok3 := qInt(r, "commissionPct", 5, 0, 30)
	if !ok1 || !ok2 || !ok3 {
		fail(w, http.StatusBadRequest, "km must be 0-2000, loadKg 100-30000, commissionPct 0-30")
		return
	}
	stages, err := sp.StagePrices(r.Context(), country, fao, 45)
	if err != nil {
		s.logger().Warn("farmgate", "err", err)
		fail(w, http.StatusInternalServerError, "official data unavailable")
		return
	}
	out := FarmGate{Country: country, FAO: fao, Km: km, LoadKg: load, CommissionPct: comm, Stages: stages,
		Estimate: "Trucking is an estimate from FarmExc's road rate table; the market price is the median of official prices in the last 45 days."}
	var base *marketintel.StagePrice
	for i := range stages {
		if stages[i].Stage == "producer" && base == nil {
			base = &stages[i]
		}
	}
	if base == nil {
		for i := range stages {
			if stages[i].Stage == "wholesale" {
				base = &stages[i]
			}
		}
	}
	if base == nil {
		fail(w, http.StatusNotFound, "no official producer or wholesale price for this product in this country yet")
		return
	}
	out.Basis, out.Currency, out.MarketPerKg = base.Stage, base.Currency, base.MinorPerKg
	if base.Stage == "wholesale" {
		// One hired vehicle for the load: a full truck's cost scaled to the load, at least a
		// quarter of it (small trucks are not proportionally cheaper).
		road := logistics.DefaultRoad()
		truckUSD := road.FixedCents + km*road.CentsPerKm
		share := load * 1000 / road.LoadKg
		if share < 250 {
			share = 250
		}
		if share > 1000 {
			share = 1000
		}
		costUSD := truckUSD * share / 1000
		local := costUSD
		if out.Currency != "USD" {
			converted := false
			if s.FX != nil {
				if rates, err := s.FX.Latest(r.Context()); err == nil {
					if v, err := rates.Convert(costUSD, "USD", out.Currency); err == nil {
						local, converted = v, true
					}
				}
			}
			if !converted {
				local = 0
				out.FXNote = "no exchange rate for " + out.Currency + " yet: trucking is not deducted"
			}
		}
		out.TransportPerKg = (local + load/2) / load
		out.CommissionPerKg = (out.MarketPerKg*comm + 50) / 100
	}
	out.NetPerKg = out.MarketPerKg - out.TransportPerKg - out.CommissionPerKg - out.FarmExcFeePerKg
	if out.NetPerKg < 0 {
		out.NetPerKg = 0
	}
	writeJSON(w, http.StatusOK, out, "")
}
