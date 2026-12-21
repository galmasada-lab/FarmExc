package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/apikeys"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/board"
)

// The offer and request board (package board): any product, now or before harvest, with a full
// deal card and a negotiation thread per counterparty. Simulation mode (D1).

// Board is the offer and request board.
type Board interface {
	Create(ctx context.Context, owner string, r board.ListingRequest) (board.Listing, error)
	List(ctx context.Context, f board.Filter, viewer string) ([]board.Listing, error)
	Get(ctx context.Context, id, viewer string, operator bool) (board.Listing, error)
	Withdraw(ctx context.Context, id, actor string) (board.Listing, error)
	Bid(ctx context.Context, actor, listingID string, r board.BidRequest) (board.Bid, error)
	Answer(ctx context.Context, actor, bidID, action string) (board.Bid, *board.Deal, error)
	Thread(ctx context.Context, listingID, viewer string) ([]board.Bid, error)
	MineFor(ctx context.Context, account string) (board.Mine, error)
}

func (s *Server) boardRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/board/quality", s.boardQuality)
	m.HandleFunc("GET /api/v1/board/listings", s.boardList)
	m.HandleFunc("GET /api/v1/board/listings/{id}", s.boardGet)
	m.HandleFunc("POST /api/v1/board/listings", s.authed(s.trader(s.boardCreate)))
	m.HandleFunc("POST /api/v1/board/listings/{id}/withdraw", s.authed(s.boardWithdraw))
	m.HandleFunc("GET /api/v1/board/listings/{id}/bids", s.authed(s.boardThread))
	m.HandleFunc("POST /api/v1/board/listings/{id}/bids", s.authed(s.trader(s.boardBid)))
	m.HandleFunc("POST /api/v1/board/bids/{id}/{action}", s.authed(s.trader(s.boardAnswer)))
	m.HandleFunc("GET /api/v1/board/mine", s.authed(s.boardMine))
}

func (s *Server) boardOK(w http.ResponseWriter) bool {
	if s.Board == nil {
		fail(w, http.StatusServiceUnavailable, "offer board not configured")
		return false
	}
	return true
}

func boardFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, board.ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	case errors.Is(err, board.ErrForbidden):
		fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, board.ErrState):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, board.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		fail(w, http.StatusServiceUnavailable, "offer board unavailable")
	}
}

// viewer returns the account of an optional bearer token on a public endpoint ("" if none or
// invalid: public endpoints never fail on a bad token).
func (s *Server) viewer(r *http.Request) (string, bool) {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || s.Signer == nil {
		return "", false
	}
	if apikeys.IsKey(tok) {
		if s.APIKeys == nil {
			return "", false
		}
		account, _, err := s.APIKeys.Resolve(r.Context(), tok)
		if err != nil {
			return "", false
		}
		return account, false
	}
	c, err := s.Signer.Verify(tok)
	if err != nil {
		return "", false
	}
	return c.Sub, c.Role == auth.RoleAdmin
}

// boardQuality serves the quality form: one product's (?fao=) or every group's.
func (s *Server) boardQuality(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if v := r.URL.Query().Get("fao"); v != "" {
		fao, err := strconv.Atoi(v)
		sp, ok := board.SpecFor(fao)
		if err != nil || !ok {
			fail(w, http.StatusNotFound, "unknown product")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"spec": sp, "product": board.ProductName(fao), "certifications": board.Certifications,
			"incoterms": board.Incoterms, "packaging": board.Packaging}, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": board.Groups(), "certifications": board.Certifications,
		"incoterms": board.Incoterms, "packaging": board.Packaging}, "")
}

func (s *Server) boardList(w http.ResponseWriter, r *http.Request) {
	if !s.boardOK(w) {
		return
	}
	q := r.URL.Query()
	f := board.Filter{Side: q.Get("side"), Country: q.Get("country"), Forward: q.Get("forward")}
	if v := q.Get("fao"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			fail(w, http.StatusBadRequest, "fao must be a product code")
			return
		}
		f.FAO = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			fail(w, http.StatusBadRequest, "limit must be a number")
			return
		}
		f.Limit = n
	}
	viewer, _ := s.viewer(r)
	ls, err := s.Board.List(r.Context(), f, viewer)
	if err != nil {
		boardFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ls, "")
}

func (s *Server) boardGet(w http.ResponseWriter, r *http.Request) {
	if !s.boardOK(w) {
		return
	}
	viewer, op := s.viewer(r)
	l, err := s.Board.Get(r.Context(), r.PathValue("id"), viewer, op)
	if err != nil {
		boardFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l, "")
}

func (s *Server) boardCreate(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in board.ListingRequest
	if !s.boardOK(w) || !decode(w, r, &in) {
		return
	}
	if in.Side == board.Sell && s.Farmers != nil {
		farmer, ok, next, err := s.Farmers.CanSell(r.Context(), c.Sub)
		if err != nil {
			s.farmerFail(w, err)
			return
		}
		if farmer && !ok {
			fail(w, http.StatusForbidden, "only verified sellers list produce for sale. "+next)
			return
		}
	}
	l, err := s.Board.Create(r.Context(), c.Sub, in)
	if err != nil {
		boardFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l, "")
}

func (s *Server) boardWithdraw(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.boardOK(w) {
		return
	}
	l, err := s.Board.Withdraw(r.Context(), r.PathValue("id"), c.Sub)
	if err != nil {
		boardFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l, "")
}

func (s *Server) boardThread(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.boardOK(w) {
		return
	}
	bs, err := s.Board.Thread(r.Context(), r.PathValue("id"), c.Sub)
	if err != nil {
		boardFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bs, "")
}

func (s *Server) boardBid(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in board.BidRequest
	if !s.boardOK(w) || !decode(w, r, &in) {
		return
	}
	b, err := s.Board.Bid(r.Context(), c.Sub, r.PathValue("id"), in)
	if err != nil {
		boardFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, b, "")
}

func (s *Server) boardAnswer(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.boardOK(w) {
		return
	}
	b, d, err := s.Board.Answer(r.Context(), c.Sub, r.PathValue("id"), r.PathValue("action"))
	if err != nil {
		boardFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bid": b, "deal": d}, "")
}

func (s *Server) boardMine(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.boardOK(w) {
		return
	}
	m, err := s.Board.MineFor(r.Context(), c.Sub)
	if err != nil {
		boardFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m, "")
}
