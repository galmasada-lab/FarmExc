package api

import (
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
)

// Operator endpoints (ARCHITECTURE.md §8): circuit-breaker overrides and the delivery work queue.
// Every call needs an admin token; halts and resumes are engine commands, so they are journalled
// in the hash-chained command log like every order.

func (s *Server) adminRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/v1/admin/instruments/{symbol}/halt", s.admin(s.haltInstrument))
	m.HandleFunc("POST /api/v1/admin/instruments/{symbol}/resume", s.admin(s.resumeInstrument))
	m.HandleFunc("GET /api/v1/admin/escrows", s.admin(s.allEscrows))
}

type haltReq struct {
	Reason string `json:"reason"`
}

// InstrumentStatus is the reply to a halt or resume.
type InstrumentStatus struct {
	Symbol string `json:"symbol"`
	Status string `json:"status"`
}

func (s *Server) logger() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *Server) haltInstrument(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req haltReq
	if !decode(w, r, &req) {
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if n := utf8.RuneCountInString(reason); n < 3 || n > 120 || strings.ContainsAny(reason, "<>\x00\n\r") {
		fail(w, http.StatusUnprocessableEntity, "reason must be 3-120 characters on one line")
		return
	}
	s.breaker(w, r, c, book.Command{Kind: book.CmdHalt, Reason: "operator " + c.Sub + ": " + reason})
}

func (s *Server) resumeInstrument(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req struct{}
	if r.ContentLength != 0 && !decode(w, r, &req) {
		return
	}
	s.breaker(w, r, c, book.Command{Kind: book.CmdResume})
}

func (s *Server) breaker(w http.ResponseWriter, r *http.Request, c auth.Claims, cmd book.Command) {
	sym := r.PathValue("symbol")
	sh, _, ok := s.lookup(w, sym)
	if !ok {
		return
	}
	cmd.Symbol = sym
	if _, err := sh.Submit(cmd); err != nil {
		fail(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	var st book.Status
	if err := sh.Read(func(e *book.Engine) { st = e.Book(sym).Status() }); err != nil {
		fail(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	s.logger().Warn("operator breaker override", "operator", c.Sub, "symbol", sym, "command", map[book.CmdKind]string{book.CmdHalt: "halt", book.CmdResume: "resume"}[cmd.Kind], "reason", cmd.Reason, "status", statusName(st))
	writeJSON(w, http.StatusOK, InstrumentStatus{Symbol: sym, Status: statusName(st)}, "")
}

func (s *Server) allEscrows(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.delivery(w) {
		return
	}
	es, err := s.Delivery.AllEscrows(r.Context(), r.URL.Query().Get("state"))
	if err != nil {
		deliveryFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, es, "")
}
