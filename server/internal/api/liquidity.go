package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/liquidity"
)

// Liquidity is the liquidity dashboard and order-book opening rule (package liquidity).
type Liquidity interface {
	Status(ctx context.Context) ([]liquidity.BookStatus, error)
	Dashboard(ctx context.Context) ([]liquidity.Metrics, error)
	Evaluate(ctx context.Context) ([]liquidity.Metrics, error)
	SetMode(ctx context.Context, operator, product, mode, reason string) (liquidity.BookStatus, error)
}

func (s *Server) liquidityRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/markets/status", s.marketsStatus)
	m.HandleFunc("GET /api/v1/admin/liquidity", s.admin(s.liquidityDashboard))
	m.HandleFunc("POST /api/v1/admin/liquidity/evaluate", s.admin(s.liquidityEvaluate))
	m.HandleFunc("POST /api/v1/admin/liquidity/{product}/mode", s.admin(s.liquidityMode))
}

func liquidityDo[T any](s *Server, w http.ResponseWriter, f func() (T, error)) {
	if s.Liquidity == nil {
		fail(w, http.StatusServiceUnavailable, "liquidity service not configured")
		return
	}
	v, err := f()
	switch {
	case errors.Is(err, liquidity.ErrNotFound):
		fail(w, http.StatusNotFound, "unknown product")
	case errors.Is(err, liquidity.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	case err != nil:
		fail(w, http.StatusServiceUnavailable, "liquidity service unavailable")
	default:
		writeJSON(w, http.StatusOK, v, "")
	}
}

// marketsStatus is public: each product's order book is "live" or "building" (D11).
func (s *Server) marketsStatus(w http.ResponseWriter, r *http.Request) {
	liquidityDo(s, w, func() ([]liquidity.BookStatus, error) { return s.Liquidity.Status(r.Context()) })
}

func (s *Server) liquidityDashboard(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	liquidityDo(s, w, func() ([]liquidity.Metrics, error) { return s.Liquidity.Dashboard(r.Context()) })
}

func (s *Server) liquidityEvaluate(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	s.logger().Info("operator liquidity evaluation", "operator", c.Sub)
	liquidityDo(s, w, func() ([]liquidity.Metrics, error) { return s.Liquidity.Evaluate(r.Context()) })
}

type modeReq struct {
	Mode   string `json:"mode"`
	Reason string `json:"reason"`
}

func (s *Server) liquidityMode(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req modeReq
	if !decode(w, r, &req) {
		return
	}
	s.logger().Warn("operator order-book mode", "operator", c.Sub, "product", r.PathValue("product"), "mode", req.Mode, "reason", req.Reason)
	liquidityDo(s, w, func() (liquidity.BookStatus, error) {
		return s.Liquidity.SetMode(r.Context(), c.Sub, r.PathValue("product"), req.Mode, req.Reason)
	})
}
