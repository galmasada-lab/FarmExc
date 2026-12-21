package api

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/tradedocs"
)

// Escrow provider layer (ARCHITECTURE.md §6a). The sandbox provider holds no money; operator
// endpoints drive deal escrows through their states, providers report through the webhook.
// The exchange's own spot escrows (/api/v1/escrows) and rescue escrows are unchanged.

const maxWebhookBody = 64 << 10

func (s *Server) escrowRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/escrow/config", s.escrowConfig)
	m.HandleFunc("GET /api/v1/escrow/quote", s.escrowQuote)
	m.HandleFunc("POST /api/v1/webhooks/escrow/{provider}", s.escrowWebhook)
	m.HandleFunc("GET /api/v1/admin/deal-escrows", s.admin(s.dealEscrows))
	m.HandleFunc("POST /api/v1/admin/deal-escrows", s.admin(s.createDealEscrow))
	m.HandleFunc("GET /api/v1/admin/deal-escrows/{id}", s.admin(s.dealEscrow))
	m.HandleFunc("GET /api/v1/admin/deal-escrows/{id}/events", s.admin(s.dealEscrowEvents))
	m.HandleFunc("POST /api/v1/admin/deal-escrows/{id}/{action}", s.admin(s.dealEscrowAction))
}

func (s *Server) escrowOn(w http.ResponseWriter) bool {
	if s.Escrow == nil {
		fail(w, http.StatusServiceUnavailable, "escrow layer not configured")
		return false
	}
	return true
}

// escrowFail maps escrow errors; anything unexpected is logged and answered without detail.
func (s *Server) escrowFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, escrow.ErrNotFound):
		fail(w, http.StatusNotFound, "escrow not found")
	case errors.Is(err, escrow.ErrState), errors.Is(err, escrow.ErrConflict):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, escrow.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, escrow.ErrProvider):
		s.logger().Error("escrow provider", "err", err)
		fail(w, http.StatusBadGateway, err.Error())
	default:
		s.logger().Error("escrow layer", "err", err)
		fail(w, http.StatusServiceUnavailable, "escrow service unavailable")
	}
}

// EscrowConfig is the public description of the escrow layer.
type EscrowConfig struct {
	Provider      string `json:"provider"`
	Live          bool   `json:"live"` // false: no real money moves
	FeeBps        int64  `json:"platformFeeBps"`
	BuyerSharePct int64  `json:"platformFeeBuyerSharePct"`
	// ProviderFee is the payment/escrow provider's own fee, apart from the platform fee.
	ProviderFee escrow.ProviderFee `json:"providerFee"`
	// FarmerWaiver: the seller's platform fee on No Harvest Wasted sales is waived for farmers in
	// their first year; FarmerFreeUntil is its end ("" = launch date not set, waiver on).
	FarmerWaiver    bool     `json:"farmerWaiver"`
	FarmerFreeUntil string   `json:"farmerFreeUntil"`
	Currencies      []string `json:"currencies"`
	Webhooks        bool     `json:"webhooks"`
}

// escrowConfigView describes the layer; Fees uses it for the public fee page.
func (s *Server) escrowConfigView() EscrowConfig {
	cur := make([]string, 0, len(escrow.MinorDigits))
	for c := range escrow.MinorDigits {
		cur = append(cur, c)
	}
	sort.Strings(cur)
	f := s.Escrow.Records.Fees
	hooks := false
	if a, ok := s.Escrow.Webhooks.Adapters[s.Escrow.Provider.Name()].(interface{ Configured() bool }); ok {
		hooks = a.Configured()
	}
	pf := f.Provider
	if pf.PaidBy == "" {
		pf.PaidBy = escrow.PaidByPlatform
	}
	until := ""
	if !f.FarmerFreeUntil.IsZero() {
		until = f.FarmerFreeUntil.UTC().Format("2006-01-02")
	}
	return EscrowConfig{Provider: s.Escrow.Provider.Name(), Live: s.Escrow.Provider.Live(), FeeBps: f.Bps,
		BuyerSharePct: f.BuyerSharePct, ProviderFee: pf, FarmerWaiver: f.FarmerWaiverActive(s.now()), FarmerFreeUntil: until,
		Currencies: cur, Webhooks: hooks}
}

func (s *Server) escrowConfig(w http.ResponseWriter, _ *http.Request) {
	if !s.escrowOn(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.escrowConfigView(), "")
}

// escrowQuote answers GET /api/v1/escrow/quote?amountMinor=&currency=&kind= with the split
// (kind is the deal's reference kind; rescue_sale shows the farmers' waiver).
func (s *Server) escrowQuote(w http.ResponseWriter, r *http.Request) {
	if !s.escrowOn(w) {
		return
	}
	amt, err := strconv.ParseInt(r.URL.Query().Get("amountMinor"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "amountMinor must be an integer (minor units, e.g. cents)")
		return
	}
	cur := strings.ToUpper(r.URL.Query().Get("currency"))
	if cur == "" {
		cur = "USD"
	}
	if _, ok := escrow.MinorDigits[cur]; !ok {
		fail(w, http.StatusUnprocessableEntity, "currency not supported")
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "direct"
	}
	if !slices.Contains(escrow.ReferenceKinds, kind) {
		fail(w, http.StatusUnprocessableEntity, "kind must be one of "+strings.Join(escrow.ReferenceKinds, ", "))
		return
	}
	split, err := s.Escrow.Records.Quote(amt, kind, nil)
	if err != nil {
		s.escrowFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"currency": cur, "kind": kind, "split": split}, "")
}

func (s *Server) escrowWebhook(w http.ResponseWriter, r *http.Request) {
	if !s.escrowOn(w) {
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		fail(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	res, err := s.Escrow.Webhooks.Handle(r.Context(), r.PathValue("provider"), r.Header, body)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, res, "")
	case errors.Is(err, escrow.ErrUnknownProvider):
		fail(w, http.StatusNotFound, "unknown provider")
	case errors.Is(err, escrow.ErrWebhookOff):
		fail(w, http.StatusServiceUnavailable, "webhooks are not configured")
	case errors.Is(err, escrow.ErrSignature):
		fail(w, http.StatusUnauthorized, "invalid signature")
	case errors.Is(err, escrow.ErrInvalid):
		fail(w, http.StatusBadRequest, err.Error())
	default:
		s.logger().Error("escrow webhook", "provider", r.PathValue("provider"), "err", err)
		fail(w, http.StatusServiceUnavailable, "temporarily unavailable; retry")
	}
}

func (s *Server) dealEscrows(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.escrowOn(w) {
		return
	}
	st := escrow.Status(r.URL.Query().Get("status"))
	out, err := s.Escrow.Records.Store.List(r.Context(), st, 500)
	if err != nil {
		s.escrowFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out, "")
}

func (s *Server) createDealEscrow(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.escrowOn(w) {
		return
	}
	var req escrow.CreateRequest
	if !decode(w, r, &req) {
		return
	}
	req.Actor = "operator:" + c.Sub
	// A corridor adds the trade documents it needs to the release conditions (package tradedocs).
	if _, err := tradedocs.ApplyCorridor(&req); err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	d, err := s.Escrow.Provider.CreateEscrow(r.Context(), req)
	if err != nil {
		s.escrowFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, d, "")
}

func (s *Server) dealEscrow(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.escrowOn(w) {
		return
	}
	d, err := s.Escrow.Provider.Status(r.Context(), r.PathValue("id"))
	if err != nil {
		s.escrowFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d, "")
}

func (s *Server) dealEscrowEvents(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.escrowOn(w) {
		return
	}
	evs, ok, err := s.Escrow.Records.Store.Events(r.Context(), r.PathValue("id"))
	if err != nil {
		s.escrowFail(w, err)
		return
	}
	if !ok {
		s.logger().Error("escrow audit chain does not verify", "escrow", r.PathValue("id"))
	}
	writeJSON(w, http.StatusOK, map[string]any{"verified": ok, "events": evs}, "")
}

// dealEscrowActionReq is the body of every operator action; each action uses its own fields.
type dealEscrowActionReq struct {
	Ref         string `json:"ref,omitempty"`         // fund, milestone
	AmountMinor int64  `json:"amountMinor,omitempty"` // fund; partial-release and resolve settle: goods to the seller
	Currency    string `json:"currency,omitempty"`    // fund
	Kind        string `json:"kind,omitempty"`        // milestone
	Passed      bool   `json:"passed,omitempty"`      // milestone
	Note        string `json:"note,omitempty"`        // milestone, partial-release, release, resolve
	Reason      string `json:"reason,omitempty"`      // dispute, refund, cancel
	Outcome     string `json:"outcome,omitempty"`     // resolve: release | refund | settle
}

func (s *Server) dealEscrowAction(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.escrowOn(w) {
		return
	}
	var req dealEscrowActionReq
	if r.ContentLength != 0 && !decode(w, r, &req) {
		return
	}
	p, id, actor := s.Escrow.Provider, r.PathValue("id"), "operator:"+c.Sub
	ctx := r.Context()
	var d escrow.Deal
	var err error
	switch r.PathValue("action") {
	case "fund":
		d, err = p.MarkFunded(ctx, id, escrow.Funding{Actor: actor, Ref: req.Ref, AmountMinor: req.AmountMinor, Currency: req.Currency})
	case "milestone":
		d, err = p.ConfirmMilestone(ctx, id, escrow.Milestone{Actor: actor, Kind: req.Kind, Passed: req.Passed, Note: req.Note, Ref: req.Ref})
	case "partial-release":
		d, err = p.PartialRelease(ctx, id, actor, req.AmountMinor, req.Note)
	case "release":
		d, err = p.Release(ctx, id, actor, req.Note)
	case "refund":
		d, err = p.Refund(ctx, id, actor, req.Reason)
	case "dispute":
		d, err = p.OpenDispute(ctx, id, actor, req.Reason)
	case "resolve":
		d, err = p.ResolveDispute(ctx, id, actor, escrow.Resolution{Outcome: req.Outcome, SellerMinor: req.AmountMinor, Note: req.Note})
	case "cancel":
		d, err = p.Cancel(ctx, id, actor, req.Reason)
	default:
		fail(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.escrowFail(w, err)
		return
	}
	if r.PathValue("action") == "fund" && s.TradeDocs != nil {
		// Documents the buyer accepted before funding become escrow milestones now.
		if err := s.TradeDocs.Sync(ctx, id); err != nil {
			s.logger().Error("trade documents sync", "escrow", id, "err", err)
		} else if d2, err := p.Status(ctx, id); err == nil {
			d = d2
		}
	}
	if r.PathValue("action") == "fund" && s.TradeDocs != nil {
		// Documents the buyer accepted before funding become escrow milestones now.
		if err := s.TradeDocs.Sync(ctx, id); err != nil {
			s.logger().Error("trade documents sync", "escrow", id, "err", err)
		} else if d2, err := p.Status(ctx, id); err == nil {
			d = d2
		}
	}
	writeJSON(w, http.StatusOK, d, "")
}
