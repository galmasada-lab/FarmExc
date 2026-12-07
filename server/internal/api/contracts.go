package api

import (
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// Contract wizard (ARCHITECTURE.md §8): the operator lists a further futures month of a product
// beyond the standing listing (which covers the next 12 months), up to MaxListMonths ahead, on the
// product's own month cycle and with the specification in ARCHITECTURE.md §1. New products need
// a specification in §1 and a code change (a test keeps the document and the code in sync), so
// the wizard never invents one.

// MaxListMonths is how far ahead a contract month may be listed.
const MaxListMonths = 36

// ListableMonth is a contract the operator may list.
type ListableMonth struct {
	Symbol         string `json:"symbol"`
	Month          string `json:"month"`          // YYYY-MM
	LastTradingDay string `json:"lastTradingDay"` // YYYY-MM-DD
	// SuggestedCents is the opening settlement price offered: the furthest listed month's
	// settlement, or the spot settlement.
	SuggestedCents int64 `json:"suggestedCents"`
}

// ContractSpec is the specification the wizard shows before listing.
type ContractSpec struct {
	Product        string          `json:"product"`
	Name           string          `json:"name"`
	Size           int64           `json:"size"`
	Unit           string          `json:"unit"`
	TickCents      int64           `json:"tickCents"`
	TickValueCents int64           `json:"tickValueCents"`
	LimitCents     int64           `json:"limitCents"`
	Match          string          `json:"match"`
	Settlement     string          `json:"settlement"`
	Listed         []string        `json:"listed"`
	Listable       []ListableMonth `json:"listable"`
}

type listReq struct {
	Symbol       string `json:"symbol"`
	OpeningCents int64  `json:"openingCents"`
}

func (s *Server) contractRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/admin/contracts/{product}", s.admin(s.listable))
	m.HandleFunc("POST /api/v1/admin/contracts", s.admin(s.listContract))
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// productBooks returns the product's listed symbols and the settlement (ticks) of each.
func (s *Server) productBooks(p contracts.Product) (map[string]int64, error) {
	out := map[string]int64{}
	for _, sym := range s.Router.Symbols() {
		c, err := contracts.ParseSymbol(sym)
		if err != nil || c.Product.Code != p.Code {
			continue
		}
		sh, err := s.Router.For(sym)
		if err != nil {
			continue
		}
		var st int64
		if err := sh.Read(func(e *book.Engine) {
			if b := e.Book(sym); b != nil {
				st, _ = b.Settlement()
			}
		}); err != nil {
			return nil, err
		}
		out[sym] = st
	}
	return out, nil
}

func (s *Server) spec(p contracts.Product) (ContractSpec, error) {
	books, err := s.productBooks(p)
	if err != nil {
		return ContractSpec{}, err
	}
	sp := ContractSpec{Product: p.Code, Name: p.Name, Size: p.Size, Unit: p.Unit, TickCents: p.TickCents,
		TickValueCents: p.TickValueCents(), LimitCents: p.LimitCents, Match: "fifo", Settlement: p.SettleLabel,
		Listed: []string{}, Listable: []ListableMonth{}}
	if p.Algo == book.ProRata {
		sp.Match = "pro-rata"
	}
	suggest, furthest := books[p.SpotSymbol()], time.Time{}
	for sym, st := range books {
		sp.Listed = append(sp.Listed, sym)
		if c, err := contracts.ParseSymbol(sym); err == nil && !c.IsSpot() && c.Month.After(furthest) && st > 0 {
			furthest, suggest = c.Month, st
		}
	}
	sort.Strings(sp.Listed)
	if p.Settlement == contracts.SpotOnly {
		return sp, nil
	}
	for _, c := range p.Listed(s.now(), MaxListMonths) {
		if c.IsSpot() {
			continue
		}
		if _, listed := books[c.Symbol]; listed {
			continue
		}
		sp.Listable = append(sp.Listable, ListableMonth{Symbol: c.Symbol, Month: c.Month.Format("2006-01"),
			LastTradingDay: c.LastDay.Format("2006-01-02"), SuggestedCents: p.ToCents(suggest)})
	}
	return sp, nil
}

func (s *Server) listable(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	p, ok := contracts.Lookup(r.PathValue("product"))
	if !ok {
		fail(w, http.StatusNotFound, "unknown product")
		return
	}
	sp, err := s.spec(p)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	writeJSON(w, http.StatusOK, sp, "")
}

func (s *Server) listContract(w http.ResponseWriter, r *http.Request, cl auth.Claims) {
	var req listReq
	if !decode(w, r, &req) {
		return
	}
	c, err := contracts.ParseSymbol(req.Symbol)
	if err != nil || c.IsSpot() {
		fail(w, http.StatusUnprocessableEntity, "symbol must be a futures contract such as FX-WHT-Z28 on the product's month cycle")
		return
	}
	sp, err := s.spec(c.Product)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	var m *ListableMonth
	for i := range sp.Listable {
		if sp.Listable[i].Symbol == c.Symbol {
			m = &sp.Listable[i]
		}
	}
	if m == nil {
		for _, l := range sp.Listed {
			if l == c.Symbol {
				fail(w, http.StatusConflict, "already listed")
				return
			}
		}
		fail(w, http.StatusUnprocessableEntity, "this month cannot be listed: it has expired or is more than 36 months ahead")
		return
	}
	if _, err := c.Product.ToTicks(req.OpeningCents); err != nil {
		fail(w, http.StatusUnprocessableEntity, "openingCents must be a positive multiple of the tick")
		return
	}
	if m.SuggestedCents > 0 && (req.OpeningCents*2 < m.SuggestedCents || req.OpeningCents > 2*m.SuggestedCents) {
		fail(w, http.StatusUnprocessableEntity, "the opening price must be within half and double the suggested price")
		return
	}
	// The contract with its last trading day (ParseSymbol fills it in from the symbol).
	if err := s.Router.List(c, req.OpeningCents); err != nil {
		if errors.Is(err, shard.ErrListed) {
			fail(w, http.StatusConflict, "already listed")
			return
		}
		fail(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	s.logger().Warn("operator listed a contract", "operator", cl.Sub, "symbol", c.Symbol, "openingCents", req.OpeningCents)
	writeJSON(w, http.StatusOK, *m, "")
}
