package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/sanctions"
)

// Sanctions screening (ARCHITECTURE.md §8a, package sanctions). Operator only: participants are
// never told that a screening matched (their identity review simply waits), so the list details
// stay on the operator desk.

func (s *Server) sanctionsRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/admin/sanctions", s.admin(s.sanctionsStatus))
	m.HandleFunc("POST /api/v1/admin/sanctions/refresh", s.admin(s.sanctionsRefresh))
	m.HandleFunc("POST /api/v1/admin/sanctions/check", s.admin(s.sanctionsCheck))
	m.HandleFunc("GET /api/v1/admin/sanctions/screenings", s.admin(s.sanctionsQueue))
	m.HandleFunc("GET /api/v1/admin/sanctions/accounts/{account}", s.admin(s.sanctionsAccount))
	m.HandleFunc("POST /api/v1/admin/sanctions/screenings/{id}/review", s.admin(s.sanctionsReview))
}

func (s *Server) sanctionsOn(w http.ResponseWriter) bool {
	if s.Sanctions == nil {
		fail(w, http.StatusServiceUnavailable, "sanctions screening not configured")
		return false
	}
	return true
}

func (s *Server) sanctionsFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sanctions.ErrNotFound):
		fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, sanctions.ErrState):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, sanctions.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		s.logger().Error("sanctions", "err", err)
		fail(w, http.StatusServiceUnavailable, "sanctions service unavailable")
	}
}

func (s *Server) sanctionsStatus(w http.ResponseWriter, _ *http.Request, _ auth.Claims) {
	if !s.sanctionsOn(w) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"live": s.Sanctions.Config.Live, "lists": s.Sanctions.Status(),
		"sources": map[string]string{sanctions.UN: sanctions.UNURL, sanctions.EU: sanctions.EUURL, sanctions.OFAC: sanctions.OFACURL}}, "")
}

// sanctionsRefresh starts a download of every list in the background (it can take minutes).
func (s *Server) sanctionsRefresh(w http.ResponseWriter, _ *http.Request, c auth.Claims) {
	if !s.sanctionsOn(w) {
		return
	}
	s.logger().Info("operator sanctions refresh", "operator", c.Sub)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		s.Sanctions.Refresh(ctx)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true}, "")
}

type sanctionsCheckReq struct {
	Names   []string `json:"names"`
	Country string   `json:"country,omitempty"`
}

func (s *Server) sanctionsCheck(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	var req sanctionsCheckReq
	if !s.sanctionsOn(w) || !decode(w, r, &req) {
		return
	}
	if len(req.Names) == 0 || len(req.Names) > 5 {
		fail(w, http.StatusUnprocessableEntity, "names must hold 1 to 5 names")
		return
	}
	for _, n := range req.Names {
		if len(n) > 120 {
			fail(w, http.StatusUnprocessableEntity, "each name is at most 120 characters")
			return
		}
	}
	hits := s.Sanctions.Check(req.Names, req.Country)
	if hits == nil {
		hits = []sanctions.Hit{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits, "lists": s.Sanctions.Status()}, "")
}

func (s *Server) sanctionsQueue(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.sanctionsOn(w) {
		return
	}
	q, err := s.Sanctions.Queue(r.Context(), r.URL.Query().Get("review"))
	if err != nil {
		s.sanctionsFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, q, "")
}

func (s *Server) sanctionsAccount(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.sanctionsOn(w) {
		return
	}
	sc, ok, err := s.Sanctions.Latest(r.Context(), r.PathValue("account"))
	if err != nil {
		s.sanctionsFail(w, err)
		return
	}
	if !ok {
		fail(w, http.StatusNotFound, "no screening for this account")
		return
	}
	writeJSON(w, http.StatusOK, sc, "")
}

type sanctionsReviewReq struct {
	Outcome string `json:"outcome"` // false_positive | confirmed
	Note    string `json:"note"`
}

func (s *Server) sanctionsReview(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.sanctionsOn(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusNotFound, "screening not found")
		return
	}
	var req sanctionsReviewReq
	if !decode(w, r, &req) {
		return
	}
	sc, err := s.Sanctions.Review(r.Context(), c.Sub, id, req.Outcome, req.Note)
	if err != nil {
		s.sanctionsFail(w, err)
		return
	}
	s.logger().Info("operator sanctions review", "operator", c.Sub, "account", sc.Account, "outcome", sc.Review)
	writeJSON(w, http.StatusOK, sc, "")
}
