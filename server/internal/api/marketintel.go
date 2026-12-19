package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

// Official market data (package marketintel): world reference prices, local market prices,
// crop condition and world supply from FAO, WFP, the World Bank, the European Commission, USDA
// and India's Agmarknet, and FAOSTAT production and producer prices per product and country. All
// public and read-only; values are hundredths of the unit.

// MarketIntel is the official market data service.
type MarketIntel interface {
	Sources() []marketintel.Source
	Status(ctx context.Context) ([]marketintel.SyncStatus, error)
	Commodities(ctx context.Context) ([]marketintel.Commodity, error)
	Countries(ctx context.Context) ([]marketintel.CountryCover, error)
	Latest(ctx context.Context, f marketintel.Filter, limit int) ([]marketintel.Series, error)
	History(ctx context.Context, f marketintel.Filter, limit int) ([]marketintel.Point, error)
	DailyCoverage(ctx context.Context) (marketintel.Daily, error)
	FAOItem(ctx context.Context, item int) (*marketintel.FAOProduct, error)
	FAOItemCountry(ctx context.Context, item int, country string) ([]marketintel.FAOYear, error)
	FAOCountryItems(ctx context.Context, country string) ([]marketintel.FAOCountryItem, error)
}

func (s *Server) marketIntelRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/official/sources", s.miSources)
	m.HandleFunc("GET /api/v1/official/commodities", s.miCommodities)
	m.HandleFunc("GET /api/v1/official/countries", s.miCountries)
	m.HandleFunc("GET /api/v1/official/prices", s.miLatest)
	m.HandleFunc("GET /api/v1/official/history", s.miHistory)
	m.HandleFunc("GET /api/v1/official/daily", s.miDaily)
	// FAOSTAT production and producer prices for the product pages (FAO item codes).
	m.HandleFunc("GET /api/v1/products/{item}", s.miProduct)
	m.HandleFunc("GET /api/v1/products/{item}/countries/{country}", s.miProductCountry)
	m.HandleFunc("GET /api/v1/countries/{country}/products", s.miCountryProducts)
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
	fao, _ := strconv.Atoi(q.Get("fao"))
	if fao < 0 || fao > 99999 {
		fao = 0
	}
	return marketintel.Filter{Commodity: q.Get("commodity"), Source: q.Get("source"), Country: q.Get("country"),
		Market: q.Get("market"), Item: q.Get("item"), Stage: q.Get("stage"), Unit: q.Get("unit"), FAO: fao, Freq: q.Get("freq")}
}

func (s *Server) miDaily(w http.ResponseWriter, r *http.Request) {
	if !s.miReady(w) {
		return
	}
	out, err := s.MarketIntel.DailyCoverage(r.Context())
	if err != nil {
		s.logger().Warn("marketintel daily", "err", err)
		fail(w, http.StatusInternalServerError, "official data unavailable")
		return
	}
	writeJSON(w, http.StatusOK, out, "")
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
	if (f.Commodity == "" && f.Source == "" && f.Country == "" && f.FAO == 0) || len(f.Commodity) > 40 || len(f.Source) > 40 || len(f.Country) > 3 ||
		(f.Freq != "" && f.Freq != "D" && f.Freq != "W" && f.Freq != "M" && f.Freq != "Y") {
		fail(w, http.StatusBadRequest, "commodity, fao, source or country required")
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

func faoItem(r *http.Request) (int, bool) {
	v := r.PathValue("item")
	n, err := strconv.Atoi(v)
	return n, err == nil && n > 0 && n < 100000 && len(v) <= 5
}

func faoCountry(r *http.Request) (string, bool) {
	c := strings.ToUpper(r.PathValue("country"))
	if len(c) != 2 {
		return "", false
	}
	for _, ch := range c {
		if ch < 'A' || ch > 'Z' {
			return "", false
		}
	}
	return c, true
}

func (s *Server) miProduct(w http.ResponseWriter, r *http.Request) {
	if !s.miReady(w) {
		return
	}
	item, ok := faoItem(r)
	if !ok {
		fail(w, http.StatusBadRequest, "item must be a FAOSTAT item code")
		return
	}
	p, err := s.MarketIntel.FAOItem(r.Context(), item)
	if errors.Is(err, marketintel.ErrNoFAO) {
		fail(w, http.StatusNotFound, "no FAOSTAT data for this item yet")
		return
	}
	if err != nil {
		s.logger().Warn("marketintel product", "err", err)
		fail(w, http.StatusInternalServerError, "official data unavailable")
		return
	}
	writeJSON(w, http.StatusOK, p, "")
}

func (s *Server) miProductCountry(w http.ResponseWriter, r *http.Request) {
	if !s.miReady(w) {
		return
	}
	item, ok := faoItem(r)
	c, ok2 := faoCountry(r)
	if !ok || !ok2 {
		fail(w, http.StatusBadRequest, "item must be a FAOSTAT item code and country an ISO alpha-2 code")
		return
	}
	ys, err := s.MarketIntel.FAOItemCountry(r.Context(), item, c)
	if err != nil {
		s.logger().Warn("marketintel product country", "err", err)
		fail(w, http.StatusInternalServerError, "official data unavailable")
		return
	}
	writeJSON(w, http.StatusOK, ys, "")
}

func (s *Server) miCountryProducts(w http.ResponseWriter, r *http.Request) {
	if !s.miReady(w) {
		return
	}
	c, ok := faoCountry(r)
	if !ok {
		fail(w, http.StatusBadRequest, "country must be an ISO alpha-2 code")
		return
	}
	out, err := s.MarketIntel.FAOCountryItems(r.Context(), c)
	if err != nil {
		s.logger().Warn("marketintel country products", "err", err)
		fail(w, http.StatusInternalServerError, "official data unavailable")
		return
	}
	writeJSON(w, http.StatusOK, out, "")
}
