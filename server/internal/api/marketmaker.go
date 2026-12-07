package api

import (
	"net/http"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/marketmaker"
)

// MarketMaker is the simulated market maker as the operator desk sees it.
type MarketMaker interface {
	Status() marketmaker.Status
	Update(s marketmaker.Settings, operator string) error
}

func (s *Server) marketMakerRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/admin/market-maker", s.admin(s.mmStatus))
	m.HandleFunc("PUT /api/v1/admin/market-maker", s.admin(s.mmUpdate))
}

func (s *Server) mmStatus(w http.ResponseWriter, _ *http.Request, _ auth.Claims) {
	if s.MarketMaker == nil {
		fail(w, http.StatusServiceUnavailable, "market maker not running")
		return
	}
	writeJSON(w, http.StatusOK, s.MarketMaker.Status(), "")
}

func (s *Server) mmUpdate(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if s.MarketMaker == nil {
		fail(w, http.StatusServiceUnavailable, "market maker not running")
		return
	}
	var req marketmaker.Settings
	if !decode(w, r, &req) {
		return
	}
	if req.Paused == nil {
		req.Paused = []string{}
	}
	if err := req.Validate(); err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := s.MarketMaker.Update(req, c.Sub); err != nil {
		fail(w, http.StatusServiceUnavailable, "could not save the settings")
		return
	}
	writeJSON(w, http.StatusOK, s.MarketMaker.Status(), "")
}
