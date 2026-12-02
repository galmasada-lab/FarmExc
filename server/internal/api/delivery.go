package api

import (
	"errors"
	"net/http"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/delivery"
)

// Physical settlement endpoints (ARCHITECTURE.md §6). Traders see and act on their own escrows;
// receipts issuance, inspection and dispute resolution are for the exchange operator (admin).

func (s *Server) deliveryRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/receipts", s.authed(s.receipts))
	m.HandleFunc("GET /api/v1/escrows", s.authed(s.escrows))
	m.HandleFunc("GET /api/v1/escrows/{id}", s.authed(s.escrow))
	m.HandleFunc("POST /api/v1/escrows/{id}/ship", s.authed(s.ship))
	m.HandleFunc("POST /api/v1/escrows/{id}/accept", s.authed(s.accept))
	m.HandleFunc("POST /api/v1/escrows/{id}/dispute", s.authed(s.dispute))
	m.HandleFunc("POST /api/v1/admin/receipts", s.admin(s.issueReceipt))
	m.HandleFunc("POST /api/v1/admin/escrows/{id}/inspect", s.admin(s.inspect))
	m.HandleFunc("POST /api/v1/admin/escrows/{id}/resolve", s.admin(s.resolve))
}

// admin wraps a handler that only the exchange operator may call.
func (s *Server) admin(h authedHandler) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request, c auth.Claims) {
		if c.Role != auth.RoleAdmin {
			fail(w, http.StatusForbidden, "admin only")
			return
		}
		h(w, r, c)
	})
}

func (s *Server) delivery(w http.ResponseWriter) bool {
	if s.Delivery == nil {
		fail(w, http.StatusServiceUnavailable, "delivery service not configured")
		return false
	}
	return true
}

func deliveryFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, delivery.ErrNotFound):
		fail(w, http.StatusNotFound, "escrow not found")
	case errors.Is(err, delivery.ErrForbidden):
		fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, delivery.ErrState):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, delivery.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		fail(w, http.StatusServiceUnavailable, "delivery service unavailable")
	}
}

func (s *Server) receipts(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.delivery(w) {
		return
	}
	rs, err := s.Delivery.Receipts(r.Context(), c.Sub)
	if err != nil {
		deliveryFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rs, "")
}

func (s *Server) escrows(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.delivery(w) {
		return
	}
	es, err := s.Delivery.Escrows(r.Context(), c.Sub)
	if err != nil {
		deliveryFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, es, "")
}

func (s *Server) escrow(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.delivery(w) {
		return
	}
	who := c.Sub
	if c.Role == auth.RoleAdmin {
		who = ""
	}
	e, err := s.Delivery.Get(r.Context(), who, r.PathValue("id"))
	if err != nil {
		deliveryFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e, "")
}

func (s *Server) after(w http.ResponseWriter, r *http.Request, c auth.Claims, err error) {
	if err != nil {
		deliveryFail(w, err)
		return
	}
	s.escrow(w, r, c)
}

type shipReq struct {
	ReceiptID int64 `json:"receiptId"`
}

func (s *Server) ship(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req shipReq
	if !s.delivery(w) || !decode(w, r, &req) {
		return
	}
	s.after(w, r, c, s.Delivery.Ship(r.Context(), c.Sub, r.PathValue("id"), req.ReceiptID))
}

func (s *Server) accept(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.delivery(w) {
		return
	}
	s.after(w, r, c, s.Delivery.Accept(r.Context(), c.Sub, r.PathValue("id")))
}

type disputeReq struct {
	Reason string `json:"reason"`
}

func (s *Server) dispute(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req disputeReq
	if !s.delivery(w) || !decode(w, r, &req) {
		return
	}
	s.after(w, r, c, s.Delivery.Dispute(r.Context(), c.Sub, r.PathValue("id"), req.Reason))
}

type receiptReq struct {
	Product   string `json:"product"`
	Grade     string `json:"grade"`
	Units     int64  `json:"units"`
	Location  string `json:"location"`
	Warehouse string `json:"warehouse"`
	Owner     string `json:"owner"`
}

func (s *Server) issueReceipt(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	var in receiptReq
	if !s.delivery(w) || !decode(w, r, &in) {
		return
	}
	req := delivery.Receipt{Product: in.Product, Grade: in.Grade, Units: in.Units, Location: in.Location, Warehouse: in.Warehouse, Owner: in.Owner}
	if !auth.ValidAccount(req.Owner, auth.RoleTrader) && !auth.ValidAccount(req.Owner, auth.RoleMM) {
		fail(w, http.StatusUnprocessableEntity, "owner must be a valid account name")
		return
	}
	rc, err := s.Delivery.IssueReceipt(r.Context(), req)
	if err != nil {
		deliveryFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rc, "")
}

type inspectReq struct {
	Passed       bool   `json:"passed"`
	Grade        string `json:"grade"`
	Notes        string `json:"notes"`
	ReportSHA256 string `json:"reportSha256"`
}

func (s *Server) inspect(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req inspectReq
	if !s.delivery(w) || !decode(w, r, &req) {
		return
	}
	s.after(w, r, c, s.Delivery.Inspect(r.Context(), c.Sub, r.PathValue("id"),
		delivery.Inspection{Passed: req.Passed, Grade: req.Grade, Notes: req.Notes, ReportSHA256: req.ReportSHA256}))
}

type resolveReq struct {
	Outcome string `json:"outcome"` // release | refund
	Note    string `json:"note"`
}

func (s *Server) resolve(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req resolveReq
	if !s.delivery(w) || !decode(w, r, &req) {
		return
	}
	if req.Outcome != "release" && req.Outcome != "refund" {
		fail(w, http.StatusBadRequest, "outcome must be release or refund")
		return
	}
	s.after(w, r, c, s.Delivery.Resolve(r.Context(), c.Sub, r.PathValue("id"), req.Outcome == "release", req.Note))
}
