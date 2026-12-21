package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/land"
)

// The land desk (package land): land for sale or lease, and farm partnerships that want an
// investor. Simulation mode (D1); FarmExc verifies no title and holds no money.

func (s *Server) landRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/land/reference", s.landReference)
	m.HandleFunc("GET /api/v1/land/summary", s.landSummary)
	m.HandleFunc("GET /api/v1/land/listings", s.landList)
	m.HandleFunc("GET /api/v1/land/listings/{id}", s.landGet)
	m.HandleFunc("POST /api/v1/land/listings", s.authed(s.trader(s.landCreate)))
	m.HandleFunc("POST /api/v1/land/listings/{id}/{action}", s.authed(s.trader(s.landAction)))
	m.HandleFunc("POST /api/v1/land/inquiries/{id}/{action}", s.authed(s.trader(s.landAnswer)))
	m.HandleFunc("GET /api/v1/land/mine", s.authed(s.landMine))
}

func (s *Server) landOK(w http.ResponseWriter) bool {
	if s.Land == nil {
		fail(w, http.StatusServiceUnavailable, "land desk not configured")
		return false
	}
	return true
}

func landFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, land.ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	case errors.Is(err, land.ErrForbidden):
		fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, land.ErrState):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, land.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		fail(w, http.StatusServiceUnavailable, "land desk unavailable")
	}
}

// landReference lists the codes a land listing uses.
func (s *Server) landReference(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=86400")
	writeJSON(w, http.StatusOK, map[string]any{"kinds": land.Kinds, "water": land.Water, "titles": land.Titles,
		"structures": land.Structures, "disclaimer": land.Disclaimer}, "")
}

func (s *Server) landSummary(w http.ResponseWriter, r *http.Request) {
	if !s.landOK(w) {
		return
	}
	sum, err := s.Land.Summary(r.Context())
	if err != nil {
		landFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sum, "")
}

func (s *Server) landList(w http.ResponseWriter, r *http.Request) {
	if !s.landOK(w) {
		return
	}
	q := r.URL.Query()
	f := land.Filter{Kind: q.Get("kind"), Country: q.Get("country")}
	for key, dst := range map[string]*int{"fao": &f.FAO, "limit": &f.Limit} {
		if v := q.Get(key); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				fail(w, http.StatusBadRequest, key+" must be a number")
				return
			}
			*dst = n
		}
	}
	if v := q.Get("minHaE1"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			fail(w, http.StatusBadRequest, "minHaE1 must be a number")
			return
		}
		f.MinHaE1 = n
	}
	viewer, _ := s.viewer(r)
	ls, err := s.Land.List(r.Context(), f, viewer)
	if err != nil {
		landFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ls, "")
}

func (s *Server) landGet(w http.ResponseWriter, r *http.Request) {
	if !s.landOK(w) {
		return
	}
	viewer, op := s.viewer(r)
	l, err := s.Land.Get(r.Context(), r.PathValue("id"), viewer, op)
	if err != nil {
		landFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l, "")
}

func (s *Server) landCreate(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in land.ListingRequest
	if !s.landOK(w) || !decode(w, r, &in) {
		return
	}
	l, err := s.Land.Create(r.Context(), c.Sub, in)
	if err != nil {
		landFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l, "")
}

// landAction is withdraw, close (found a buyer, tenant or partner) or inquiries (send one).
func (s *Server) landAction(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.landOK(w) {
		return
	}
	id, action := r.PathValue("id"), r.PathValue("action")
	if action == "inquiries" {
		var in land.InquiryRequest
		if !decode(w, r, &in) {
			return
		}
		q, err := s.Land.Inquire(r.Context(), c.Sub, id, in)
		if err != nil {
			landFail(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, q, "")
		return
	}
	l, err := s.Land.Close(r.Context(), id, c.Sub, action)
	if err != nil {
		landFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l, "")
}

func (s *Server) landAnswer(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in struct {
		Reply string `json:"reply"`
	}
	if !s.landOK(w) {
		return
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	q, err := s.Land.Answer(r.Context(), c.Sub, r.PathValue("id"), r.PathValue("action"), in.Reply)
	if err != nil {
		landFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, q, "")
}

func (s *Server) landMine(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.landOK(w) {
		return
	}
	m, err := s.Land.MineFor(r.Context(), c.Sub)
	if err != nil {
		landFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m, "")
}
