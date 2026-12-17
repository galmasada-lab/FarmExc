package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/galmasada-lab/farmexc/server/internal/anchor"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/rescue"
)

// Public proofs (package anchor) and shipment passports. Every endpoint here but the two that
// change data is public: a proof shows digests only, and a passport is read by its unguessable
// code (the QR on the paperwork).

// Anchor is the blockchain anchoring service.
type Anchor interface {
	Proof(ctx context.Context, kind, ref string) (anchor.Proof, error)
	OTS(ctx context.Context, batchID int64) ([]byte, error)
	Status(ctx context.Context) (anchor.Status, error)
}

func (s *Server) proofRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/anchor/status", s.anchorStatus)
	m.HandleFunc("GET /api/v1/anchor/batches/{id}/ots", s.anchorOTS)
	m.HandleFunc("GET /api/v1/proofs/{kind}/{ref}", s.proof)
	m.HandleFunc("GET /api/v1/passports/{code}", s.passport)
	m.HandleFunc("POST /api/v1/rescue/shipments/{id}/passport", s.authed(s.issuePassport))
	m.HandleFunc("POST /api/v1/admin/rescue/shipments/{id}/customs", s.admin(s.recordCustoms))
}

func (s *Server) anchorOK(w http.ResponseWriter) bool {
	if s.Anchor == nil {
		fail(w, http.StatusServiceUnavailable, "proofs not configured")
		return false
	}
	return true
}

func (s *Server) anchorFail(w http.ResponseWriter, err error) {
	if errors.Is(err, anchor.ErrNotFound) {
		fail(w, http.StatusNotFound, "not anchored yet: records are anchored about once an hour")
		return
	}
	s.logger().Error("anchor", "err", err)
	fail(w, http.StatusServiceUnavailable, "proof service unavailable")
}

func (s *Server) anchorStatus(w http.ResponseWriter, r *http.Request) {
	if !s.anchorOK(w) {
		return
	}
	st, err := s.Anchor.Status(r.Context())
	if err != nil {
		s.anchorFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st, "")
}

func (s *Server) anchorOTS(w http.ResponseWriter, r *http.Request) {
	if !s.anchorOK(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	b, err := s.Anchor.OTS(r.Context(), id)
	if err != nil {
		s.anchorFail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="farmexc-anchor-`+strconv.FormatInt(id, 10)+`.ots"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-FarmExc-Mode", Mode)
	_, _ = w.Write(b)
}

func (s *Server) proof(w http.ResponseWriter, r *http.Request) {
	if !s.anchorOK(w) {
		return
	}
	kind, ref := r.PathValue("kind"), r.PathValue("ref")
	if !slices.Contains(anchor.Kinds, kind) || ref == "" || len(ref) > 120 {
		fail(w, http.StatusNotFound, "unknown record")
		return
	}
	p, err := s.Anchor.Proof(r.Context(), kind, ref)
	if err != nil {
		s.anchorFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p, "")
}

// PassportView is the public passport with its latest blockchain proof.
type PassportView struct {
	rescue.SignedPassport
	// Proof is the latest anchoring of this shipment's passport (nil: not anchored yet).
	Proof *anchor.Proof `json:"proof"`
	// Current: the anchored digest is this passport's digest (false: changed since, e.g. the
	// shipment moved on; the next run anchors the new version).
	Current bool `json:"current"`
}

func (s *Server) passport(w http.ResponseWriter, r *http.Request) {
	if !s.rescueOK(w) {
		return
	}
	sp, err := s.Rescue.PassportByCode(r.Context(), r.PathValue("code"))
	if err != nil {
		rescueFail(w, err)
		return
	}
	v := PassportView{SignedPassport: sp}
	if s.Anchor != nil {
		p, err := s.Anchor.Proof(r.Context(), anchor.KindPassport, sp.Passport.ShipmentID)
		switch {
		case err == nil:
			v.Proof, v.Current = &p, p.Leaf.Digest == sp.Digest
		case !errors.Is(err, anchor.ErrNotFound):
			s.logger().Error("passport proof", "err", err)
		}
	}
	writeJSON(w, http.StatusOK, v, "")
}

func (s *Server) issuePassport(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() (rescue.SignedPassport, error) {
		return s.Rescue.IssuePassport(r.Context(), c.Sub, r.PathValue("id"))
	})
}

func (s *Server) recordCustoms(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.CustomsInput
	if !decode(w, r, &in) {
		return
	}
	s.logger().Info("operator customs step", "operator", c.Sub, "id", r.PathValue("id"), "status", in.Status)
	rescueDo(s, w, http.StatusOK, func() (rescue.ShipmentView, error) {
		return s.Rescue.RecordCustoms(r.Context(), c.Sub, r.PathValue("id"), in)
	})
}
