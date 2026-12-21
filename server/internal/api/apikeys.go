package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/apikeys"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
)

// API keys for buyers' and traders' own systems (package apikeys, ARCHITECTURE.md §14). A key
// goes in the same header as a session token: "Authorization: Bearer fxk_…".

func (s *Server) apiKeyRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/apikeys", s.authed(s.sessionOnly(s.apiKeyList)))
	m.HandleFunc("POST /api/v1/apikeys", s.authed(s.sessionOnly(s.trader(s.apiKeyCreate))))
	m.HandleFunc("POST /api/v1/apikeys/{id}/revoke", s.authed(s.sessionOnly(s.apiKeyRevoke)))
}

// keyAuthed runs h as the key's account. A read key may only make GET and HEAD requests.
func (s *Server) keyAuthed(w http.ResponseWriter, r *http.Request, key string, h authedHandler) {
	if s.APIKeys == nil {
		fail(w, http.StatusUnauthorized, "API keys are not enabled")
		return
	}
	account, scope, err := s.APIKeys.Resolve(r.Context(), key)
	if errors.Is(err, apikeys.ErrBadKey) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="farmexc", error="invalid_token"`)
		fail(w, http.StatusUnauthorized, "invalid or revoked API key")
		return
	}
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "API key check unavailable")
		return
	}
	if scope == apikeys.Read && r.Method != http.MethodGet && r.Method != http.MethodHead {
		fail(w, http.StatusForbidden, "this API key is read-only; make a trade key to bid, order or list")
		return
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	h(w, r, auth.Claims{Sub: account, Role: auth.RoleTrader, Exp: now().Add(time.Minute).Unix(), Mode: Mode})
}

// sessionOnly refuses API keys: keys are made, listed and revoked by a signed-in person.
func (s *Server) sessionOnly(h authedHandler) authedHandler {
	return func(w http.ResponseWriter, r *http.Request, c auth.Claims) {
		if apikeys.IsKey(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")) {
			fail(w, http.StatusForbidden, "API keys cannot manage API keys; sign in on the site")
			return
		}
		h(w, r, c)
	}
}

func apiKeyFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, apikeys.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, apikeys.ErrLimit):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, apikeys.ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	default:
		fail(w, http.StatusServiceUnavailable, "API keys unavailable")
	}
}

func (s *Server) apiKeysOK(w http.ResponseWriter) bool {
	if s.APIKeys == nil {
		fail(w, http.StatusServiceUnavailable, "API keys are not enabled")
		return false
	}
	return true
}

func (s *Server) apiKeyList(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.apiKeysOK(w) {
		return
	}
	ks, err := s.APIKeys.List(r.Context(), c.Sub)
	if err != nil {
		apiKeyFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ks, "")
}

func (s *Server) apiKeyCreate(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if !s.apiKeysOK(w) || !decode(w, r, &in) {
		return
	}
	k, err := s.APIKeys.Create(r.Context(), c.Sub, in.Name, in.Scope)
	if err != nil {
		apiKeyFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, k, "")
}

func (s *Server) apiKeyRevoke(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.apiKeysOK(w) {
		return
	}
	k, err := s.APIKeys.Revoke(r.Context(), c.Sub, r.PathValue("id"))
	if err != nil {
		apiKeyFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, k, "")
}
