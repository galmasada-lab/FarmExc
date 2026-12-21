package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/suppliers"
	"github.com/galmasada-lab/farmexc/server/internal/tradedocs"
)

// Trade documents for deal escrows (ARCHITECTURE.md §6c, package tradedocs). The catalog and the
// corridor rules are public; a deal's checklist is open to its buyer, its seller and the
// operator. The seller hands documents in, the buyer (or the operator) accepts or rejects them,
// and release waits for every required one.

func (s *Server) tradeDocRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/trade-docs/catalog", s.tradeDocCatalog)
	m.HandleFunc("GET /api/v1/trade-docs/requirements", s.tradeDocRequirements)
	m.HandleFunc("GET /api/v1/deals", s.authed(s.myDeals))
	m.HandleFunc("GET /api/v1/deals/{id}/documents", s.authed(s.dealDocuments))
	m.HandleFunc("POST /api/v1/deals/{id}/documents", s.authed(s.submitDealDocument))
	m.HandleFunc("POST /api/v1/deals/{id}/documents/{doc}/decide", s.authed(s.decideDealDocument))
	m.HandleFunc("GET /api/v1/suppliers/{account}", s.supplierProfile)
}

func (s *Server) tradeDocCatalog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"documents": tradedocs.Catalog, "categories": tradedocs.Categories}, "")
}

// tradeDocRequirements answers GET /api/v1/trade-docs/requirements?origin=BD&destination=MY&product=Potatoes
// [&category=fresh_produce][&organic=true].
func (s *Server) tradeDocRequirements(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cat := q.Get("category")
	if cat != "" && !tradedocs.ValidCategory(cat) {
		fail(w, http.StatusUnprocessableEntity, "unknown category")
		return
	}
	product := strings.TrimSpace(q.Get("product"))
	if len(product) > 80 {
		fail(w, http.StatusUnprocessableEntity, "product is at most 80 characters")
		return
	}
	lane := tradedocs.Lane{Origin: strings.ToUpper(q.Get("origin")), Destination: strings.ToUpper(q.Get("destination")),
		Product: product, Category: tradedocs.Category(cat), Organic: q.Get("organic") == "true"}
	reqs, err := tradedocs.Required(lane)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if lane.Category == "" {
		lane.Category = tradedocs.CategoryOf(product)
	}
	if reqs == nil {
		reqs = []tradedocs.Requirement{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"origin": lane.Origin, "destination": lane.Destination, "category": lane.Category,
		"documents": reqs, "note": "FarmExc's default checklist; the importing country's authority has the final word and the buyer may require more."}, "")
}

func (s *Server) tradeDocsOn(w http.ResponseWriter) bool {
	if s.TradeDocs == nil || s.Escrow == nil {
		fail(w, http.StatusServiceUnavailable, "trade documents not configured")
		return false
	}
	return true
}

func (s *Server) tradeDocFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tradedocs.ErrNotFound):
		fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, tradedocs.ErrState):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, tradedocs.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		s.escrowFail(w, err)
	}
}

// dealParty loads the deal and returns the caller's role in it: buyer, seller or operator. Anyone
// else gets 404, so deal ids cannot be probed.
func (s *Server) dealParty(w http.ResponseWriter, r *http.Request, c auth.Claims) (escrow.Deal, string, bool) {
	d, err := s.Escrow.Provider.Status(r.Context(), r.PathValue("id"))
	if err != nil {
		s.tradeDocFail(w, err)
		return d, "", false
	}
	if c.Role == auth.RoleAdmin {
		return d, "operator", true
	}
	role := tradedocs.Role(d, c.Sub)
	if role == "" {
		fail(w, http.StatusNotFound, "escrow not found")
		return d, "", false
	}
	return d, role, true
}

// myDeals lists the deal escrows the caller buys or sells in, newest first.
func (s *Server) myDeals(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.tradeDocsOn(w) {
		return
	}
	all, err := s.Escrow.Records.Store.List(r.Context(), "", 500)
	if err != nil {
		s.escrowFail(w, err)
		return
	}
	out := []escrow.Deal{}
	for _, d := range all {
		if d.Buyer == c.Sub || d.Seller == c.Sub {
			out = append(out, d)
		}
	}
	writeJSON(w, http.StatusOK, out, "")
}

func (s *Server) dealDocuments(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.tradeDocsOn(w) {
		return
	}
	if _, _, ok := s.dealParty(w, r, c); !ok {
		return
	}
	cl, err := s.TradeDocs.Checklist(r.Context(), r.PathValue("id"))
	if err != nil {
		s.tradeDocFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cl, "")
}

func (s *Server) submitDealDocument(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.tradeDocsOn(w) {
		return
	}
	var in tradedocs.Input
	if !decode(w, r, &in) {
		return
	}
	_, role, ok := s.dealParty(w, r, c)
	if !ok {
		return
	}
	actor := c.Sub
	switch role {
	case "seller":
	case "operator":
		actor = "operator:" + c.Sub
	default:
		fail(w, http.StatusForbidden, "only the seller hands in documents")
		return
	}
	doc, err := s.TradeDocs.Submit(r.Context(), r.PathValue("id"), actor, in)
	if err != nil {
		s.tradeDocFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, doc, "")
}

type decideDocReq struct {
	Accept bool   `json:"accept"`
	Note   string `json:"note,omitempty"`
}

func (s *Server) decideDealDocument(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.tradeDocsOn(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("doc"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusNotFound, "document not found")
		return
	}
	var req decideDocReq
	if !decode(w, r, &req) {
		return
	}
	_, role, ok := s.dealParty(w, r, c)
	if !ok {
		return
	}
	actor := c.Sub
	switch role {
	case "buyer":
	case "operator":
		actor = "operator:" + c.Sub
	default:
		fail(w, http.StatusForbidden, "only the buyer or the operator accepts documents")
		return
	}
	doc, err := s.TradeDocs.Decide(r.Context(), r.PathValue("id"), id, actor, req.Accept, req.Note)
	if err != nil {
		s.tradeDocFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc, "")
}

// supplierProfile answers GET /api/v1/suppliers/{account}: the public supplier profile.
func (s *Server) supplierProfile(w http.ResponseWriter, r *http.Request) {
	if s.Suppliers == nil {
		fail(w, http.StatusServiceUnavailable, "supplier profiles not configured")
		return
	}
	p, err := s.Suppliers.Get(r.Context(), r.PathValue("account"))
	if errors.Is(err, suppliers.ErrNotFound) {
		fail(w, http.StatusNotFound, "supplier not found")
		return
	}
	if err != nil {
		s.logger().Error("supplier profile", "err", err)
		fail(w, http.StatusServiceUnavailable, "supplier profiles unavailable")
		return
	}
	writeJSON(w, http.StatusOK, p, "")
}
