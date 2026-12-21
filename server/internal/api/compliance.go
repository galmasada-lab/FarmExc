package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/kyc"
	"github.com/galmasada-lab/farmexc/server/internal/surveillance"
)

// Participant profiles, the identity (KYC) review queue and surveillance alerts
// (ARCHITECTURE.md §8). Simulation mode: profiles hold no documents or ID numbers.

// Profiles is the participant profile store (package kyc).
type Profiles interface {
	Get(ctx context.Context, account string) (kyc.Profile, error)
	Submit(ctx context.Context, account string, in kyc.Input) (kyc.Profile, error)
	Queue(ctx context.Context, status string) ([]kyc.Profile, error)
	Decide(ctx context.Context, operator, account string, approve bool, note string) (kyc.Profile, error)
}

// Alerts is the surveillance alert store.
type Alerts interface {
	List(ctx context.Context, status string) ([]surveillance.Alert, error)
	Review(ctx context.Context, operator string, id int64, outcome, note string) (surveillance.Alert, error)
}

func (s *Server) complianceRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/profile", s.authed(s.profile))
	m.HandleFunc("PUT /api/v1/profile", s.authed(s.submitProfile))
	m.HandleFunc("GET /api/v1/admin/kyc", s.admin(s.kycQueue))
	m.HandleFunc("POST /api/v1/admin/kyc/{account}/decide", s.admin(s.kycDecide))
	m.HandleFunc("GET /api/v1/admin/alerts", s.admin(s.alerts))
	m.HandleFunc("POST /api/v1/admin/alerts/{id}/review", s.admin(s.reviewAlert))
}

func complianceFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, kyc.ErrNotFound), errors.Is(err, surveillance.ErrNotFound):
		fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, kyc.ErrState), errors.Is(err, surveillance.ErrState), errors.Is(err, kyc.ErrScreening):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, kyc.ErrInvalid), errors.Is(err, surveillance.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		fail(w, http.StatusServiceUnavailable, "compliance service unavailable")
	}
}

func (s *Server) profiles(w http.ResponseWriter) bool {
	if s.Profiles == nil {
		fail(w, http.StatusServiceUnavailable, "profile service not configured")
		return false
	}
	return true
}

func (s *Server) profile(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.profiles(w) {
		return
	}
	p, err := s.Profiles.Get(r.Context(), c.Sub)
	if err != nil {
		complianceFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p, "")
}

func (s *Server) submitProfile(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if c.Role != auth.RoleTrader {
		fail(w, http.StatusForbidden, "only participant accounts have a profile")
		return
	}
	var in kyc.Input
	if !s.profiles(w) || !decode(w, r, &in) {
		return
	}
	p, err := s.Profiles.Submit(r.Context(), c.Sub, in)
	if err != nil {
		complianceFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p, "")
}

func (s *Server) kycQueue(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.profiles(w) {
		return
	}
	ps, err := s.Profiles.Queue(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		complianceFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ps, "")
}

type decideReq struct {
	Decision string `json:"decision"` // approve | reject
	Note     string `json:"note"`
}

func (s *Server) kycDecide(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req decideReq
	if !s.profiles(w) || !decode(w, r, &req) {
		return
	}
	if req.Decision != "approve" && req.Decision != "reject" {
		fail(w, http.StatusBadRequest, "decision must be approve or reject")
		return
	}
	p, err := s.Profiles.Decide(r.Context(), c.Sub, r.PathValue("account"), req.Decision == "approve", req.Note)
	if err != nil {
		complianceFail(w, err)
		return
	}
	s.logger().Info("operator identity decision", "operator", c.Sub, "account", p.Account, "decision", req.Decision)
	writeJSON(w, http.StatusOK, p, "")
}

func (s *Server) alertStore(w http.ResponseWriter) bool {
	if s.Alerts == nil {
		fail(w, http.StatusServiceUnavailable, "surveillance not configured")
		return false
	}
	return true
}

func (s *Server) alerts(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.alertStore(w) {
		return
	}
	as, err := s.Alerts.List(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		complianceFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, as, "")
}

type reviewReq struct {
	Outcome string `json:"outcome"` // dismissed | escalated
	Note    string `json:"note"`
}

func (s *Server) reviewAlert(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req reviewReq
	if !s.alertStore(w) || !decode(w, r, &req) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusNotFound, "alert not found")
		return
	}
	a, err := s.Alerts.Review(r.Context(), c.Sub, id, req.Outcome, req.Note)
	if err != nil {
		complianceFail(w, err)
		return
	}
	s.logger().Info("operator alert review", "operator", c.Sub, "alert", a.ID, "kind", a.Kind, "outcome", a.Status)
	writeJSON(w, http.StatusOK, a, "")
}
