package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
)

// MaxFillsPage is the largest page GET /api/v1/fills returns.
const MaxFillsPage = 500

// FillHistory is the account's own trade history (the ledger's trades table).
type FillHistory interface {
	AccountFills(ctx context.Context, account, symbol string, before ledger.FillCursor, limit int) ([]ledger.AccountFill, ledger.FillCursor, error)
}

// FillsPage is the body of GET /api/v1/fills: the caller's trades, newest first. Next, when not
// empty, is the `before` value for the following page.
type FillsPage struct {
	Fills []ledger.AccountFill `json:"fills"`
	Next  string               `json:"next,omitempty"`
}

// fills serves GET /api/v1/fills?symbol=&limit=&before= (own trades only; counterparties are never shown).
func (s *Server) fills(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if s.Fills == nil {
		fail(w, http.StatusServiceUnavailable, "trade history not configured")
		return
	}
	q := r.URL.Query()
	limit := 100
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxFillsPage {
			fail(w, http.StatusBadRequest, "limit must be an integer from 1 to "+strconv.Itoa(MaxFillsPage))
			return
		}
		limit = n
	}
	sym := q.Get("symbol")
	if sym != "" {
		if _, err := contracts.ParseSymbol(sym); err != nil {
			fail(w, http.StatusBadRequest, "unknown instrument")
			return
		}
	}
	before, err := ledger.ParseFillCursor(q.Get("before"))
	if err != nil {
		fail(w, http.StatusBadRequest, "before must be a cursor from a previous page")
		return
	}
	fs, next, err := s.Fills.AccountFills(r.Context(), c.Sub, sym, before, limit)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "trade history unavailable")
		return
	}
	if fs == nil {
		fs = []ledger.AccountFill{}
	}
	writeJSON(w, http.StatusOK, FillsPage{Fills: fs, Next: next.String()}, "")
}
