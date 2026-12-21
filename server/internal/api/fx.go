package api

import (
	"context"
	"net/http"

	"github.com/galmasada-lab/farmexc/server/internal/fx"
)

// FX serves the daily exchange rates (package fx) that turn US$ per tonne into the reader's
// own currency and unit.
type FX interface {
	Latest(ctx context.Context) (fx.Rates, error)
}

func (s *Server) fxRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/fx", s.fxLatest)
}

func (s *Server) fxLatest(w http.ResponseWriter, r *http.Request) {
	if s.FX == nil {
		fail(w, http.StatusServiceUnavailable, "exchange rates not configured")
		return
	}
	rates, err := s.FX.Latest(r.Context())
	if err != nil {
		s.logger().Warn("fx latest", "err", err)
		fail(w, http.StatusInternalServerError, "exchange rates unavailable")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeJSON(w, http.StatusOK, rates, "")
}
