package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

// Official market data (package marketintel): world reference prices, local market prices,
// crop condition and world supply from FAO, WFP, the World Bank, the European Commission, USDA
// and India's Agmarknet. All public and read-only; values are hundredths of the unit.

// MarketIntel is the official market data service.
type MarketIntel interface {
	Sources() []marketintel.Source
	Status(ctx context.Context) ([]marketintel.SyncStatus, error)
	Commodities(ctx context.Context) ([]marketintel.Commodity, error)
	Countries(ctx context.Context) ([]marketintel.CountryCover, error)
	Latest(ctx context.Context, f marketintel.Filter, limit int) ([]marketintel.Series, error)
	History(ctx context.Context, f marketintel.Filter, limit int) ([]marketintel.Point, error)
}

func (s *Server) marketIntelRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/official/sources", s.miSources)
	m.HandleFunc("GET /api/v1/official/commodities", s.miCommodities)
	m.HandleFunc("GET /api/v1/official/countries", s.miCountries)
	m.HandleFunc("GET /api/v1/official/prices", s.miLatest)
	m.HandleFunc("GET /api/v1/official/history", s.miHistory)
}

func (s *Server) miReady(w http.ResponseWriter) bool {
	if s.MarketIntel == nil {
		fail(w, http.StatusServiceUnavailable, "official market data not configured")
		return false
	}
	return true
}

func (s *Server) miSources(w http.ResponseWriter, r *http.Request) {
	if !s.miReady(w) {
		return
	}
	st, err := s.MarketIntel.Status(r.Context())
	if err != nil {
		s.logger().Warn("marketintel status", "err", err)
		st = nil
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": s.MarketIntel.Sources(), "sync": st}, "")
}

func (s *Server) miCommodities(w http.ResponseWriter, r *http.Request) {
	if !s.miReady(w) {
		return
	}
	cs, err := s.MarketIntel.Commodities(r.Context())
	if err != nil {
		s.logger().Warn("marketintel commodities", "err", err)
		fail(w, http.StatusInternalServerError, "official data unavailable")
		return
	}
	writeJSON(w, http.StatusOK, cs, "")
}

func (s *Server) miCountries(w http.ResponseWriter, r *http.Request) {
	if !s.miReady(w) {
		return
	}
	cs, err := s.MarketIntel.Countries(r.Context())
	if err != nil {
		s.logger().Warn("marketintel countries", "err", err)
		fail(w, http.StatusInternalServerError, "official data unavailable")
		return
	}
	writeJSON(w, http.StatusOK, cs, "")
}

func miFilter(r *http.Request) marketintel.Filter {
	q := r.URL.Query()
	return marketintel.Filter{Commodity: q.Get("commodity"), Source: q.Get("source"), Country: q.Get("country"),
		Market: q.Get("market"), Item: q.Get("item"), Stage: q.Get("stage"), Unit: q.Get("unit")}
}

func miLimit(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	return n
}

func (s *Server) miLatest(w http.ResponseWriter, r *http.Request) {
	if !s.miReady(w) {
		return
	}
	f := miFilter(r)
	if (f.Commodity == "" && f.Source == "" && f.Country == "") || len(f.Commodity) > 40 || len(f.Source) > 40 || len(f.Country) > 3 {
		fail(w, http.StatusBadRequest, "commodity, source or country required")
		return
	}
	out, err := s.MarketIntel.Latest(r.Context(), f, miLimit(r))
	if err != nil {
		s.logger().Warn("marketintel latest", "err", err)
		fail(w, http.StatusInternalServerError, "official data unavailable")
		return
	}
	writeJSON(w, http.StatusOK, out, "")
}

func (s *Server) miHistory(w http.ResponseWriter, r *http.Request) {
	if !s.miReady(w) {
		return
	}
	f := miFilter(r)
	if f.Source == "" || f.Country == "" || f.Item == "" || f.Unit == "" {
		fail(w, http.StatusBadRequest, "source, country, item and unit required")
		return
	}
	out, err := s.MarketIntel.History(r.Context(), f, miLimit(r))
	if err != nil {
		s.logger().Warn("marketintel history", "err", err)
		fail(w, http.StatusInternalServerError, "official data unavailable")
		return
	}
	writeJSON(w, http.StatusOK, out, "")
}
