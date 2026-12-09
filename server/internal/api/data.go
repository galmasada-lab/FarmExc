package api

import (
	"context"
	"net/http"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/consent"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
)

// Data choices (BACKLOG G1) and the public fee schedule (G2).

// Consents is the data-choice store (package consent).
type Consents interface {
	Get(ctx context.Context, account string) (consent.Choices, error)
	Set(ctx context.Context, account string, c consent.Choices) (consent.Choices, error)
}

// FeeView is the public fee schedule. It is rendered from the same schedule the ledger charges.
type FeeView struct {
	TakerCents int64 `json:"takerCents"` // per contract, charged to the side that took liquidity
	MakerCents int64 `json:"makerCents"` // per contract, charged to the resting side
	// MembershipCents is the yearly membership fee. Every account is on the free plan (D10); farmers
	// keep it free for their first year after launch.
	MembershipCents int64  `json:"membershipCents"`
	FarmerFreeYears int64  `json:"farmerFreeYears"`
	Plan            string `json:"plan"`
	// Escrow is the fee on escrowed deals and No Harvest Wasted sales (the unified fee engine),
	// or nil if the escrow layer is off. The exchange's per-contract fees above are separate.
	Escrow *EscrowConfig `json:"escrow"`
}

func (s *Server) dataRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/profile/consent", s.authed(s.getConsent))
	m.HandleFunc("PUT /api/v1/profile/consent", s.authed(s.putConsent))
	m.HandleFunc("GET /api/v1/fees", s.fees)
}

func (s *Server) consentStore(w http.ResponseWriter) bool {
	if s.Consents == nil {
		fail(w, http.StatusServiceUnavailable, "data choices not configured")
		return false
	}
	return true
}

func (s *Server) getConsent(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.consentStore(w) {
		return
	}
	ch, err := s.Consents.Get(r.Context(), c.Sub)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "data choices unavailable")
		return
	}
	writeJSON(w, http.StatusOK, ch, "")
}

func (s *Server) putConsent(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if c.Role != auth.RoleTrader {
		fail(w, http.StatusForbidden, "only participant accounts have data choices")
		return
	}
	var in struct {
		ShareWithBuyers   *bool `json:"shareWithBuyers"`
		ContactByPartners *bool `json:"contactByPartners"`
	}
	if !s.consentStore(w) || !decode(w, r, &in) {
		return
	}
	if in.ShareWithBuyers == nil || in.ContactByPartners == nil {
		fail(w, http.StatusBadRequest, "send both shareWithBuyers and contactByPartners")
		return
	}
	ch, err := s.Consents.Set(r.Context(), c.Sub, consent.Choices{ShareWithBuyers: *in.ShareWithBuyers, ContactByPartners: *in.ContactByPartners})
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "data choices unavailable")
		return
	}
	writeJSON(w, http.StatusOK, ch, "")
}

func (s *Server) fees(w http.ResponseWriter, _ *http.Request) {
	f := s.Fees
	if f == nil {
		f = &ledger.DefaultFees
	}
	v := FeeView{TakerCents: f.TakerCents, MakerCents: f.MakerCents, MembershipCents: 0, FarmerFreeYears: 1, Plan: "free"}
	if s.Escrow != nil {
		c := s.escrowConfigView()
		v.Escrow = &c
	}
	writeJSON(w, http.StatusOK, v, "")
}
