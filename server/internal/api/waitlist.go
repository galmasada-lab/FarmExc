package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/waitlist"
)

// Waitlist is the launch waitlist store (package waitlist).
type Waitlist interface {
	Join(ctx context.Context, in waitlist.Input) (bool, error)
	List(ctx context.Context) ([]waitlist.Signup, error)
	Delete(ctx context.Context, id int64) error
}

func (s *Server) waitlistRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/v1/waitlist", s.joinWaitlist)
	m.HandleFunc("GET /api/v1/admin/waitlist", s.admin(s.listWaitlist))
	m.HandleFunc("DELETE /api/v1/admin/waitlist/{id}", s.admin(s.deleteWaitlist))
}

func (s *Server) waitlistStore(w http.ResponseWriter) bool {
	if s.Waitlist == nil {
		fail(w, http.StatusServiceUnavailable, "waitlist not configured")
		return false
	}
	return true
}

// joinWaitlist is public. New sign-ups, repeats and bots all get the same answer.
func (s *Server) joinWaitlist(w http.ResponseWriter, r *http.Request) {
	var in waitlist.Input
	if !s.waitlistStore(w) || !decode(w, r, &in) {
		return
	}
	if _, err := s.Waitlist.Join(r.Context(), in); err != nil {
		if errors.Is(err, waitlist.ErrInvalid) {
			fail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		s.logger().Error("waitlist", "err", err)
		fail(w, http.StatusServiceUnavailable, "waitlist unavailable")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "on the list"}, "")
}

type waitlistView struct {
	Total     int               `json:"total"`
	ByCountry map[string]int    `json:"byCountry"`
	ByRole    map[string]int    `json:"byRole"`
	Signups   []waitlist.Signup `json:"signups"`
}

func (s *Server) listWaitlist(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.waitlistStore(w) {
		return
	}
	xs, err := s.Waitlist.List(r.Context())
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "waitlist unavailable")
		return
	}
	v := waitlistView{Total: len(xs), ByCountry: map[string]int{}, ByRole: map[string]int{}, Signups: xs}
	for _, x := range xs {
		v.ByCountry[x.Country]++
		v.ByRole[x.Role]++
	}
	writeJSON(w, http.StatusOK, v, "")
}

func (s *Server) deleteWaitlist(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.waitlistStore(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "id must be a positive integer")
		return
	}
	if err := s.Waitlist.Delete(r.Context(), id); err != nil {
		if errors.Is(err, waitlist.ErrNotFound) {
			fail(w, http.StatusNotFound, err.Error())
			return
		}
		fail(w, http.StatusServiceUnavailable, "waitlist unavailable")
		return
	}
	s.logger().Info("operator removed a waitlist sign-up", "operator", c.Sub, "id", id)
	writeJSON(w, http.StatusOK, map[string]int64{"deleted": id}, "")
}
