package api

import (
	"net/http"
	"strconv"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
)

// The language-model assistant (package assistant) answers inside the farmer chat; the operator
// reads its spending here.

func (s *Server) assistantRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/admin/assistant", s.admin(s.adminAssistant))
}

// adminAssistant reports whether the assistant is on, its caps, today's spend and daily usage
// (?days=30).
func (s *Server) adminAssistant(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if s.Assistant == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false}, "")
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	rep, err := s.Assistant.Usage(r.Context(), days)
	if err != nil {
		fail(w, http.StatusInternalServerError, "usage unavailable")
		return
	}
	writeJSON(w, http.StatusOK, rep, "")
}
