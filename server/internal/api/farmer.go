package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/kyc"
	"github.com/galmasada-lab/farmexc/server/internal/onboard"
)

// Easy farmer onboarding (package onboard, docs/farmer-onboarding.md): phone + one-time code,
// the ladder to verified seller, the assistant, the supply board, co-op enrollment and the SMS
// and WhatsApp webhooks.

func (s *Server) farmerRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/farmer/crops", s.farmerCrops)
	m.HandleFunc("POST /api/v1/farmer/code", s.farmerCode)
	m.HandleFunc("POST /api/v1/farmer/session", s.farmerSession)
	m.HandleFunc("GET /api/v1/farmer/me", s.authed(s.farmerMe))
	m.HandleFunc("POST /api/v1/farmer/join", s.authed(s.farmerJoin))
	m.HandleFunc("PATCH /api/v1/farmer/profile", s.authed(s.farmerProfile))
	m.HandleFunc("PUT /api/v1/farmer/supply", s.authed(s.farmerSupply))
	m.HandleFunc("POST /api/v1/farmer/chat", s.authed(s.farmerChat))
	m.HandleFunc("GET /api/v1/farmer/supply-board", s.farmerBoard)
	m.HandleFunc("GET /api/v1/org/farmers", s.authed(s.org(s.orgMembers)))
	m.HandleFunc("POST /api/v1/org/farmers", s.authed(s.org(s.orgEnroll)))
	m.HandleFunc("POST /api/v1/org/farmers/{account}/vouch", s.authed(s.org(s.orgVouch)))
	m.HandleFunc("GET /api/v1/farmer/invites/{code}", s.farmerInviteInfo)
	m.HandleFunc("GET /api/v1/farmer/orgs", s.farmerCountryOrgs)
	m.HandleFunc("POST /api/v1/farmer/invite", s.authed(s.farmerUseInvite))
	m.HandleFunc("GET /api/v1/org/invite", s.authed(s.org(s.orgInvite)))
	m.HandleFunc("GET /api/v1/admin/farmer-invites", s.admin(s.adminInvites))
	m.HandleFunc("POST /api/v1/admin/farmer-invites", s.admin(s.adminCreateInvites))
	m.HandleFunc("POST /api/v1/admin/farmer-invites/{code}/link", s.admin(s.adminLinkInvite))
	m.HandleFunc("GET /api/v1/farmer/inbound/whatsapp", s.whatsAppVerify)
	m.HandleFunc("POST /api/v1/farmer/inbound/whatsapp", s.whatsAppInbound)
	m.HandleFunc("POST /api/v1/farmer/inbound/sms/{secret}", s.smsInbound)
}

func (s *Server) farmersOK(w http.ResponseWriter) bool {
	if s.Farmers == nil {
		fail(w, http.StatusServiceUnavailable, "farmer sign-up not configured")
		return false
	}
	return true
}

func (s *Server) farmerFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, onboard.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, onboard.ErrNotFarmer):
		fail(w, http.StatusNotFound, "this account did not join with a phone number")
	case errors.Is(err, onboard.ErrCode):
		fail(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, onboard.ErrTooMany):
		fail(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, onboard.ErrNoChannel):
		fail(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, onboard.ErrNotAllowed):
		fail(w, http.StatusForbidden, err.Error())
	default:
		s.logger().Error("farmer", "err", err)
		fail(w, http.StatusServiceUnavailable, "farmer service unavailable")
	}
}

func farmerDo[T any](s *Server, w http.ResponseWriter, status int, f func() (T, error)) {
	if !s.farmersOK(w) {
		return
	}
	v, err := f()
	if err != nil {
		s.farmerFail(w, err)
		return
	}
	writeJSON(w, status, v, "")
}

func (s *Server) farmerCrops(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"crops": onboard.Crops, "langs": onboard.Langs, "bagKg": onboard.BagKg,
		"whatsappLink": s.FarmerChannels.WhatsAppLink("Hello FarmExc")}, "")
}

type farmerCodeReq struct {
	Phone string `json:"phone"`
	Lang  string `json:"lang"`
}

type farmerCodeResp struct {
	Sent bool `json:"sent"`
	// DemoCode is set only in the simulation while no SMS provider is connected.
	DemoCode string `json:"demoCode,omitempty"`
}

func (s *Server) farmerCode(w http.ResponseWriter, r *http.Request) {
	var req farmerCodeReq
	if !s.farmersOK(w) || !decode(w, r, &req) {
		return
	}
	code, err := s.Farmers.StartSignIn(r.Context(), req.Phone, req.Lang)
	if err != nil {
		s.farmerFail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, farmerCodeResp{Sent: code == "", DemoCode: code}, "")
}

type farmerSessionReq struct {
	Phone  string `json:"phone"`
	Code   string `json:"code"`
	Invite string `json:"invite,omitempty"` // the organisation invite the farmer came through
}

func (s *Server) farmerSession(w http.ResponseWriter, r *http.Request) {
	var req farmerSessionReq
	if !s.farmersOK(w) || !decode(w, r, &req) {
		return
	}
	acct, err := s.Farmers.FinishSignIn(r.Context(), req.Phone, strings.TrimSpace(req.Code))
	if err != nil {
		s.farmerFail(w, err)
		return
	}
	if req.Invite != "" {
		if _, err := s.Farmers.UseInvite(r.Context(), acct, req.Invite); err != nil && !errors.Is(err, onboard.ErrInvalid) {
			s.farmerFail(w, err)
			return
		}
	}
	tok, c, err := s.Signer.Issue(acct, auth.RoleTrader)
	if err != nil {
		fail(w, http.StatusInternalServerError, "internal error")
		return
	}
	if s.Accounts != nil {
		if err := s.Accounts.Open(r.Context(), c.Sub); err != nil {
			fail(w, http.StatusServiceUnavailable, "account service unavailable")
			return
		}
	}
	writeJSON(w, http.StatusOK, sessionResp{Token: tok, Account: c.Sub, Role: c.Role, Expires: time.Unix(c.Exp, 0).UTC().Format(time.RFC3339)}, "")
}

func (s *Server) farmerMe(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	farmerDo(s, w, http.StatusOK, func() (onboard.View, error) { return s.Farmers.Me(r.Context(), c.Sub) })
}

func (s *Server) farmerJoin(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in onboard.JoinInput
	if !s.farmersOK(w) || !decode(w, r, &in) {
		return
	}
	farmerDo(s, w, http.StatusOK, func() (onboard.View, error) { return s.Farmers.Join(r.Context(), c.Sub, in) })
}

func (s *Server) farmerProfile(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in onboard.ProfileInput
	if !s.farmersOK(w) || !decode(w, r, &in) {
		return
	}
	farmerDo(s, w, http.StatusOK, func() (onboard.View, error) { return s.Farmers.Update(r.Context(), c.Sub, in) })
}

func (s *Server) farmerSupply(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in onboard.Supply
	if !s.farmersOK(w) || !decode(w, r, &in) {
		return
	}
	farmerDo(s, w, http.StatusOK, func() (onboard.View, error) { return s.Farmers.PutSupply(r.Context(), c.Sub, in) })
}

func (s *Server) farmerChat(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in onboard.Inbound
	if !s.farmersOK(w) || !decode(w, r, &in) {
		return
	}
	in.Channel = onboard.ChannelWeb
	farmerDo(s, w, http.StatusOK, func() (onboard.Reply, error) { return s.Farmers.Chat(r.Context(), c.Sub, in) })
}

func (s *Server) farmerBoard(w http.ResponseWriter, r *http.Request) {
	farmerDo(s, w, http.StatusOK, func() (map[string]any, error) {
		rows, err := s.Farmers.Board(r.Context())
		return map[string]any{"rows": rows, "minFarmers": onboard.MinFarmers}, err
	})
}

// org lets approved co-ops and institutions (participant profile) enroll and vouch for farmers.
func (s *Server) org(h authedHandler) authedHandler {
	return func(w http.ResponseWriter, r *http.Request, c auth.Claims) {
		if s.Profiles == nil {
			fail(w, http.StatusServiceUnavailable, "participant profiles not configured")
			return
		}
		p, err := s.Profiles.Get(r.Context(), c.Sub)
		if err != nil && !errors.Is(err, kyc.ErrNotFound) {
			s.logger().Error("profile for organisation check", "account", c.Sub, "err", err)
			fail(w, http.StatusInternalServerError, "internal error")
			return
		}
		if p.AccountType != "cooperative" && p.AccountType != "institution" {
			fail(w, http.StatusForbidden, "only cooperative and institution accounts enroll farmers; choose one in your participant profile")
			return
		}
		if p.Status != kyc.Approved {
			fail(w, http.StatusForbidden, "your organisation's profile must be approved before it can enroll or vouch for farmers")
			return
		}
		h(w, r, c)
	}
}

func (s *Server) orgMembers(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	farmerDo(s, w, http.StatusOK, func() ([]onboard.Member, error) { return s.Farmers.Members(r.Context(), c.Sub) })
}

type enrollReq struct {
	Farmers []onboard.EnrollRow `json:"farmers"`
}

// maxListBody fits MaxEnroll farmers or MaxInvites organisations.
const maxListBody = 512 << 10

// decodeBig is decode for the list uploads.
func decodeBig(w http.ResponseWriter, r *http.Request, v any) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		fail(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxListBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			fail(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		}
		return false
	}
	return true
}

func (s *Server) orgEnroll(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.farmersOK(w) {
		return
	}
	var req enrollReq
	if !decodeBig(w, r, &req) {
		return
	}
	farmerDo(s, w, http.StatusOK, func() (map[string]any, error) {
		res, err := s.Farmers.Enroll(r.Context(), c.Sub, req.Farmers)
		if err != nil {
			return nil, err
		}
		n := map[string]int{}
		for _, x := range res {
			n[x.Status]++
		}
		s.logger().Info("farmers enrolled", "org", c.Sub, "added", n["added"], "updated", n["updated"], "invalid", n["invalid"])
		return map[string]any{"results": res, "counts": n}, nil
	})
}

type vouchReq struct {
	Vouch bool `json:"vouch"`
}

func (s *Server) orgVouch(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req vouchReq
	if !s.farmersOK(w) || !decode(w, r, &req) {
		return
	}
	acct := r.PathValue("account")
	if !onboard.IsFarmerAccount(acct) {
		fail(w, http.StatusUnprocessableEntity, "farmer code must look like f-0123456789ab")
		return
	}
	farmerDo(s, w, http.StatusOK, func() (onboard.Member, error) { return s.Farmers.Vouch(r.Context(), c.Sub, acct, req.Vouch) })
}

// --- invite links ---

func (s *Server) farmerInviteInfo(w http.ResponseWriter, r *http.Request) {
	farmerDo(s, w, http.StatusOK, func() (onboard.PublicInvite, error) {
		return s.Farmers.InviteInfo(r.Context(), r.PathValue("code"))
	})
}

// farmerCountryOrgs lists a country's organisations with their join links (country pages).
func (s *Server) farmerCountryOrgs(w http.ResponseWriter, r *http.Request) {
	farmerDo(s, w, http.StatusOK, func() ([]onboard.CountryOrg, error) {
		xs, err := s.Farmers.CountryOrgs(r.Context(), r.URL.Query().Get("country"))
		for i := range xs {
			xs[i].WhatsApp = s.FarmerChannels.WhatsAppLink("JOIN " + xs[i].Code)
		}
		return xs, err
	})
}

type useInviteReq struct {
	Code string `json:"code"`
}

func (s *Server) farmerUseInvite(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req useInviteReq
	if !s.farmersOK(w) || !decode(w, r, &req) {
		return
	}
	farmerDo(s, w, http.StatusOK, func() (onboard.PublicInvite, error) { return s.Farmers.UseInvite(r.Context(), c.Sub, req.Code) })
}

// orgInvite returns the organisation's own invite link, to forward to its farmers.
func (s *Server) orgInvite(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	farmerDo(s, w, http.StatusOK, func() (onboard.Invite, error) {
		p, err := s.Profiles.Get(r.Context(), c.Sub)
		if err != nil {
			return onboard.Invite{}, err
		}
		name := p.Organisation
		if name == "" {
			name = p.LegalName
		}
		x, err := s.Farmers.OrgInvite(r.Context(), c.Sub, name, p.Country)
		x.WhatsApp = s.FarmerChannels.WhatsAppLink("JOIN " + x.Code)
		return x, err
	})
}

func (s *Server) adminInvites(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	farmerDo(s, w, http.StatusOK, func() ([]onboard.Invite, error) {
		xs, err := s.Farmers.Invites(r.Context())
		for i := range xs {
			xs[i].WhatsApp = s.FarmerChannels.WhatsAppLink("JOIN " + xs[i].Code)
		}
		return xs, err
	})
}

type createInvitesReq struct {
	Organisations []onboard.InviteInput `json:"organisations"`
}

// adminCreateInvites makes invite links for organisations on the outreach list (ref = outreach
// record id; repeating a ref returns the same invite).
func (s *Server) adminCreateInvites(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req createInvitesReq
	if !s.farmersOK(w) || !decodeBig(w, r, &req) {
		return
	}
	farmerDo(s, w, http.StatusOK, func() ([]onboard.Invite, error) {
		xs, err := s.Farmers.CreateInvites(r.Context(), req.Organisations)
		for i := range xs {
			xs[i].WhatsApp = s.FarmerChannels.WhatsAppLink("JOIN " + xs[i].Code)
		}
		if err == nil {
			s.logger().Info("farmer invites created", "operator", c.Sub, "count", len(xs))
		}
		return xs, err
	})
}

type linkInviteReq struct {
	Account string `json:"account"`
}

func (s *Server) adminLinkInvite(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var req linkInviteReq
	if !s.farmersOK(w) || !decode(w, r, &req) {
		return
	}
	if !auth.ValidAccount(req.Account, auth.RoleTrader) || onboard.IsFarmerAccount(req.Account) {
		fail(w, http.StatusUnprocessableEntity, "account must be the organisation's FarmExc account")
		return
	}
	farmerDo(s, w, http.StatusOK, func() (onboard.Invite, error) {
		x, err := s.Farmers.LinkInvite(r.Context(), r.PathValue("code"), req.Account)
		if err == nil {
			s.logger().Info("farmer invite linked", "operator", c.Sub, "code", x.Code, "org", req.Account)
		}
		return x, err
	})
}

// --- webhooks ---

// whatsAppVerify answers Meta's webhook subscription check.
func (s *Server) whatsAppVerify(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cfg := s.FarmerChannels
	if !cfg.WhatsAppOn() || q.Get("hub.mode") != "subscribe" || q.Get("hub.verify_token") != cfg.WAVerifyToken {
		fail(w, http.StatusForbidden, "verification failed")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, q.Get("hub.challenge"))
}

func (s *Server) whatsAppInbound(w http.ResponseWriter, r *http.Request) {
	cfg := s.FarmerChannels
	if !s.farmersOK(w) {
		return
	}
	if !cfg.WhatsAppOn() {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	if !onboard.VerifyWhatsAppSignature(cfg.WAAppSecret, body, r.Header.Get("X-Hub-Signature-256")) {
		fail(w, http.StatusUnauthorized, "bad signature")
		return
	}
	msgs, err := onboard.ParseWhatsApp(body)
	if err != nil {
		fail(w, http.StatusBadRequest, "unreadable webhook")
		return
	}
	for _, m := range msgs {
		if _, err := s.Farmers.HandleInbound(r.Context(), m); err != nil {
			s.logger().Error("whatsapp inbound", "err", err)
		}
	}
	// Meta retries anything that is not a 200, so errors above are logged, not returned.
	writeJSON(w, http.StatusOK, map[string]int{"messages": len(msgs)}, "")
}

func (s *Server) smsInbound(w http.ResponseWriter, r *http.Request) {
	cfg := s.FarmerChannels
	if !s.farmersOK(w) {
		return
	}
	if !cfg.SMSOn() || cfg.InboundSecret == "" || !constEq(r.PathValue("secret"), cfg.InboundSecret) {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	form, err := url.ParseQuery(string(b))
	if err != nil {
		fail(w, http.StatusBadRequest, "unreadable form")
		return
	}
	in, err := onboard.ParseSMS(form)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if _, err := s.Farmers.HandleInbound(r.Context(), in); err != nil {
		s.logger().Error("sms inbound", "err", err)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true}, "")
}

func constEq(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}
