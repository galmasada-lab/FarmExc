package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/reports"
)

// Reports serves public market data (G4 settlements, G5 stock report) and the
// G3 verified badge lookup (package reports).
type Reports interface {
	Settlements(ctx context.Context, date string) (reports.SettlementDay, error)
	Stocks(ctx context.Context) (reports.StockReport, error)
	Verified(ctx context.Context, accounts []string) (map[string]string, error)
}

func (s *Server) reportsRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/settlements", s.getSettlements)
	m.HandleFunc("GET /api/v1/reports/stocks", s.getStocks)
	m.HandleFunc("GET /api/v1/participants/verified", s.authed(s.getVerified))
}

func (s *Server) reportsStore(w http.ResponseWriter) bool {
	if s.Reports == nil {
		fail(w, http.StatusServiceUnavailable, "reports not configured")
		return false
	}
	return true
}

func (s *Server) reportsErr(w http.ResponseWriter, err error) {
	if errors.Is(err, reports.ErrInvalid) {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	s.logger().Error("reports", "err", err)
	fail(w, http.StatusServiceUnavailable, "reports unavailable")
}

// getSettlements is public: one UTC day's settlement prices (default: latest day).
func (s *Server) getSettlements(w http.ResponseWriter, r *http.Request) {
	if !s.reportsStore(w) {
		return
	}
	d, err := s.Reports.Settlements(r.Context(), r.URL.Query().Get("date"))
	if err != nil {
		s.reportsErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d, "")
}

// getStocks is public: receipts outstanding by product, grade and location. No account names.
func (s *Server) getStocks(w http.ResponseWriter, r *http.Request) {
	if !s.reportsStore(w) {
		return
	}
	rep, err := s.Reports.Stocks(r.Context())
	if err != nil {
		s.reportsErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep, "")
}

// getVerified returns participant type for the approved accounts among ?accounts=a,b.
// Unapproved or unknown accounts are simply absent.
func (s *Server) getVerified(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.reportsStore(w) {
		return
	}
	var ids []string
	for _, a := range strings.Split(r.URL.Query().Get("accounts"), ",") {
		if a = strings.TrimSpace(a); a != "" {
			ids = append(ids, a)
		}
	}
	if len(ids) > reports.MaxVerifiedLookup {
		fail(w, http.StatusUnprocessableEntity, "too many accounts")
		return
	}
	v, err := s.Reports.Verified(r.Context(), ids)
	if err != nil {
		s.reportsErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"verified": v}, "")
}
