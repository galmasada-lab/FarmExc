package api

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/basis"
	"github.com/galmasada-lab/farmexc/server/internal/efp"
	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/options"
	"github.com/galmasada-lab/farmexc/server/internal/session"
)

// Exchange rules (ARCHITECTURE.md §1a): the public rulebook, spread orders, exchange for physical
// and minimum-price put quotes. Simulation only (D1).

func (s *Server) rulesRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/rules", s.rules)
	m.HandleFunc("GET /api/v1/options/puts", s.putQuotes)
	m.HandleFunc("GET /api/v1/basis", s.basisTable)
	m.HandleFunc("POST /api/v1/spreads", s.authed(s.spreadOrder))
	m.HandleFunc("GET /api/v1/efp", s.authed(s.efpList))
	m.HandleFunc("POST /api/v1/efp", s.authed(s.efpPropose))
	m.HandleFunc("POST /api/v1/efp/{id}/accept", s.authed(s.efpAccept))
	m.HandleFunc("POST /api/v1/efp/{id}/cancel", s.authed(s.efpCancel))
}

// ProductRules is one product's rulebook entry.
type ProductRules struct {
	Product        string                   `json:"product"`
	Name           string                   `json:"name"`
	Group          string                   `json:"group"`
	Hours          string                   `json:"hours"`
	LimitBps       int64                    `json:"limitBps"`
	PositionLimits contracts.PositionLimits `json:"positionLimits"`
	Delivery       contracts.Terms          `json:"delivery"`
	SpreadFamily   []string                 `json:"spreadFamily,omitempty"` // inter-commodity spread partners
	OptionVolPct   float64                  `json:"optionVolPct"`
}

// Rulebook is the public rules page.
type Rulebook struct {
	Products           []ProductRules      `json:"products"`
	Holidays           []contracts.Holiday `json:"holidays"` // this year and next
	SettlementMethod   string              `json:"settlementMethodology"`
	MinVWAPQty         int64               `json:"minVwapQty"`
	LastDayCloseUTC    string              `json:"lastDayCloseUtc"`
	ExpansionPct       int64               `json:"limitExpansionPct"`
	OptionRatePct      float64             `json:"optionRatePct"`
	TradingHoursActive bool                `json:"tradingHoursActive"`
	Simulated          bool                `json:"simulated"`
}

func (s *Server) rules(w http.ResponseWriter, _ *http.Request) {
	now := s.now()
	rb := Rulebook{SettlementMethod: session.Methodology, MinVWAPQty: session.MinVWAPQty, LastDayCloseUTC: "12:00",
		ExpansionPct: contracts.ExpansionPct, OptionRatePct: options.RatePct, TradingHoursActive: s.TradingHours, Simulated: true}
	rb.Holidays = append(contracts.Holidays(now.Year()), contracts.Holidays(now.Year()+1)...)
	for _, p := range contracts.Products {
		pr := ProductRules{Product: p.Code, Name: p.Name, Group: string(p.Group), Hours: p.Hours().String(), LimitBps: p.LimitBps(),
			PositionLimits: p.Limits(), Delivery: p.DeliveryTerms(), OptionVolPct: options.Vol[p.Group]}
		for _, q := range contracts.Products {
			if q.Code != p.Code && contracts.Family(q.Code) == contracts.Family(p.Code) {
				pr.SpreadFamily = append(pr.SpreadFamily, q.Code)
			}
		}
		rb.Products = append(rb.Products, pr)
	}
	writeJSON(w, http.StatusOK, rb, "")
}

// settlementCents reads a contract's settlement price, or 0.
func (s *Server) settlementCents(c contracts.Contract) int64 {
	sh, err := s.Router.For(c.Symbol)
	if err != nil {
		return 0
	}
	var px int64
	_ = sh.Read(func(e *book.Engine) {
		if b := e.Book(c.Symbol); b != nil {
			if v, ok := b.Settlement(); ok {
				px = c.Product.ToCents(v)
			}
		}
	})
	return px
}

// putQuotes: GET /api/v1/options/puts?symbol=FX-WHT-N27[&strikeCents=21000]. Without a strike it
// returns the chain from 80% to 100% of the futures settlement in 2% steps.
func (s *Server) putQuotes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	c, err := contracts.ParseSymbol(q.Get("symbol"))
	if err != nil {
		fail(w, http.StatusBadRequest, "symbol must be a futures contract, e.g. FX-WHT-N27")
		return
	}
	f := s.settlementCents(c)
	if f == 0 {
		fail(w, http.StatusNotFound, "contract not listed or no settlement price yet")
		return
	}
	var out []options.Quote
	if k := q.Get("strikeCents"); k != "" {
		v, err := strconv.ParseInt(k, 10, 64)
		if err != nil || v <= 0 || v%c.Product.TickCents != 0 || v > 3*f {
			fail(w, http.StatusBadRequest, "strikeCents must be on the tick grid and at most 3× the futures price")
			return
		}
		one, err := options.Price(c, f, v, s.now())
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		out = []options.Quote{one}
	} else if out, err = options.Chain(c, f, s.now()); err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"quotes": out, "unit": c.Product.Unit, "size": c.Product.Size, "simulated": true,
		"note": "Quote only, from the simulated settlement price and a design volatility; real options need a licensed exchange."}, "")
}

// SpreadReq buys (side=buy) Qty of Leg1 and sells Qty of Leg2 if the average difference
// leg1 − leg2 is at most PriceCents per unit; side=sell is the reverse, at least PriceCents.
type SpreadReq struct {
	Leg1       string `json:"leg1"`
	Leg2       string `json:"leg2"`
	Side       string `json:"side"`
	Qty        int64  `json:"qty"`
	PriceCents int64  `json:"priceCents"` // may be zero or negative
}

func (s *Server) spreadOrder(w http.ResponseWriter, r *http.Request, cl auth.Claims) {
	if s.orderLimited(w, cl.Sub) {
		return
	}
	var req SpreadReq
	if !decode(w, r, &req) {
		return
	}
	c1, err1 := contracts.ParseSymbol(req.Leg1)
	c2, err2 := contracts.ParseSymbol(req.Leg2)
	if err1 != nil || err2 != nil {
		fail(w, http.StatusNotFound, "unknown instrument")
		return
	}
	side, ok := sides[req.Side]
	switch {
	case !ok:
		fail(w, http.StatusBadRequest, "side must be buy or sell")
		return
	case req.Qty <= 0:
		fail(w, http.StatusBadRequest, "qty must be positive")
		return
	case req.PriceCents%c1.Product.TickCents != 0:
		fail(w, http.StatusBadRequest, "priceCents must be a multiple of the "+strconv.FormatInt(c1.Product.TickCents, 10)+"-cent tick")
		return
	}
	if err := contracts.CheckSpread(c1, c2); err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	sh, err := s.Router.For(c1.Symbol)
	if _, err2 := s.Router.For(c2.Symbol); err != nil || err2 != nil {
		fail(w, http.StatusNotFound, "unknown instrument")
		return
	}
	if !s.Router.SameShard(c1.Product.Code, c2.Product.Code) {
		fail(w, http.StatusUnprocessableEntity, "these products are kept in different engines on this server; send the legs as two orders")
		return
	}
	if s.marketClosed(w, c1) || s.marketClosed(w, c2) {
		return
	}
	if s.Risk != nil {
		defer s.Risk.Lock(cl.Sub)()
		for _, leg := range []struct {
			sym  string
			side book.Side
		}{{c1.Symbol, side}, {c2.Symbol, -side}} {
			cmd := book.Command{Kind: book.CmdNewOrder, Symbol: leg.sym, Account: cl.Sub, Side: leg.side, Type: book.Market, TIF: book.IOC, Qty: req.Qty}
			if err := s.Risk.CheckNew(cl.Sub, cmd); err != nil {
				riskReject(w, leg.sym, err)
				return
			}
		}
	}
	ev, err := sh.Submit(book.Command{Kind: book.CmdSpread, Symbol: c1.Symbol, Symbol2: c2.Symbol, Account: cl.Sub, Side: side,
		Qty: req.Qty, Price: req.PriceCents / c1.Product.TickCents})
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "engine unavailable; order not accepted")
		return
	}
	var leg1, leg2 []book.Event
	for _, e := range ev {
		if e.Symbol == c2.Symbol {
			leg2 = append(leg2, e)
		} else {
			leg1 = append(leg1, e)
		}
	}
	out := append(marketdata.Visible(leg1, cl.Sub, c1.Product), marketdata.Visible(leg2, cl.Sub, c2.Product)...)
	status := http.StatusOK
	if len(out) > 0 && out[0].Type == book.EvRejected.String() {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, map[string]any{"kind": contracts.SpreadKind(c1, c2), "events": out}, "")
}

// ---- Exchange for physical ----

// EFPReq proposes an EFP: the proposer's futures side, the counterparty account, the agreed
// futures price and quantity, and a description of the physical deal.
type EFPReq struct {
	Symbol       string `json:"symbol"`
	Side         string `json:"side"` // the proposer's futures side: buy or sell
	Qty          int64  `json:"qty"`
	PriceCents   int64  `json:"priceCents"`
	Counterparty string `json:"counterparty"`
	Physical     string `json:"physical"`
}

var efpAccept sync.Mutex // one acceptance at a time: check, trade and close happen together

func (s *Server) efp(w http.ResponseWriter) bool {
	if s.EFP == nil {
		fail(w, http.StatusServiceUnavailable, "exchange for physical not configured")
		return false
	}
	return true
}

func efpFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, efp.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, efp.ErrNotFound):
		fail(w, http.StatusNotFound, "request not found")
	case errors.Is(err, efp.ErrForbidden):
		fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, efp.ErrState):
		fail(w, http.StatusConflict, err.Error())
	default:
		fail(w, http.StatusServiceUnavailable, "exchange for physical unavailable")
	}
}

func (s *Server) efpList(w http.ResponseWriter, r *http.Request, cl auth.Claims) {
	if !s.efp(w) {
		return
	}
	l, err := s.EFP.List(r.Context(), cl.Sub)
	if err != nil {
		efpFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l, "")
}

func (s *Server) efpPropose(w http.ResponseWriter, r *http.Request, cl auth.Claims) {
	if !s.efp(w) {
		return
	}
	var req EFPReq
	if !decode(w, r, &req) {
		return
	}
	c, err := contracts.ParseSymbol(req.Symbol)
	if err != nil || c.IsSpot() {
		fail(w, http.StatusBadRequest, "symbol must be a futures contract (the physical leg is the deal itself)")
		return
	}
	if _, err := s.Router.For(c.Symbol); err != nil {
		fail(w, http.StatusNotFound, "unknown instrument")
		return
	}
	if req.Side != "buy" && req.Side != "sell" {
		fail(w, http.StatusBadRequest, "side must be buy or sell")
		return
	}
	if _, err := c.Product.ToTicks(req.PriceCents); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.EFP.Propose(r.Context(), cl.Sub, strings.ToLower(strings.TrimSpace(req.Counterparty)), c.Symbol, req.Side == "buy", req.Qty, req.PriceCents, req.Physical)
	if err != nil {
		efpFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out, "")
}

func efpID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "id must be a positive integer")
		return 0, false
	}
	return id, true
}

func (s *Server) efpCancel(w http.ResponseWriter, r *http.Request, cl auth.Claims) {
	id, ok := efpID(w, r)
	if !ok || !s.efp(w) {
		return
	}
	req, err := s.EFP.Get(r.Context(), cl.Sub, id)
	if err != nil {
		efpFail(w, err)
		return
	}
	note := "withdrawn by the proposer"
	if cl.Sub == req.Counterparty {
		note = "declined by the counterparty"
	}
	if err := s.EFP.Close(r.Context(), id, efp.Cancelled, 0, note); err != nil {
		efpFail(w, err)
		return
	}
	req.Status, req.Note = efp.Cancelled, note
	writeJSON(w, http.StatusOK, req, "")
}

// efpAccept: the counterparty accepts; both accounts pass the pre-trade check (position limits
// and margin) and the engine records the futures leg as a block trade.
func (s *Server) efpAccept(w http.ResponseWriter, r *http.Request, cl auth.Claims) {
	id, ok := efpID(w, r)
	if !ok || !s.efp(w) {
		return
	}
	efpAccept.Lock()
	defer efpAccept.Unlock()
	req, err := s.EFP.Get(r.Context(), cl.Sub, id)
	if err != nil {
		efpFail(w, err)
		return
	}
	if req.Counterparty != cl.Sub {
		efpFail(w, efp.ErrForbidden)
		return
	}
	if req.Status != efp.Pending {
		efpFail(w, efp.ErrState)
		return
	}
	c, err := contracts.ParseSymbol(req.Symbol)
	if err != nil {
		efpFail(w, err)
		return
	}
	if s.marketClosed(w, c) {
		return
	}
	ticks, err := c.Product.ToTicks(req.PriceCents)
	if err != nil {
		efpFail(w, err)
		return
	}
	sh, err := s.Router.For(c.Symbol)
	if err != nil {
		fail(w, http.StatusNotFound, "unknown instrument")
		return
	}
	reject := func(why string) {
		_ = s.EFP.Close(r.Context(), id, efp.Failed, 0, why)
		riskReject(w, c.Symbol, errors.New(why))
	}
	if s.Risk != nil {
		accts := []string{req.Buyer, req.Seller}
		sort.Strings(accts) // lock in a fixed order
		for _, a := range accts {
			defer s.Risk.Lock(a)()
		}
		for _, leg := range []struct {
			acct string
			side book.Side
		}{{req.Buyer, book.Buy}, {req.Seller, book.Sell}} {
			cmd := book.Command{Kind: book.CmdNewOrder, Symbol: c.Symbol, Account: leg.acct, Side: leg.side, Type: book.Limit, TIF: book.IOC, Price: ticks, Qty: req.Qty}
			if err := s.Risk.CheckNew(leg.acct, cmd); err != nil {
				reject(leg.acct + ": " + err.Error())
				return
			}
		}
	}
	ev, err := sh.Submit(book.Command{Kind: book.CmdBlockTrade, Symbol: c.Symbol, Account: req.Buyer, Account2: req.Seller, Qty: req.Qty, Price: ticks, Reason: "efp"})
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "engine unavailable; nothing traded")
		return
	}
	if len(ev) != 1 || ev[0].Type != book.EvTrade {
		why := "refused by the engine"
		if len(ev) > 0 && ev[0].Reason != "" {
			why = ev[0].Reason
		}
		reject(why)
		return
	}
	if err := s.EFP.Close(r.Context(), id, efp.Done, int64(ev[0].TradeID), "futures leg recorded as a block trade"); err != nil {
		s.logger().Error("efp traded but not closed", "id", id, "trade", ev[0].TradeID, "err", err)
	}
	req.Status, req.TradeID, req.ClosedMs = efp.Done, int64(ev[0].TradeID), time.Now().UnixMilli()
	writeJSON(w, http.StatusOK, req, "")
}

// nearestFutures is the product's nearest futures month that is still trading and has a
// settlement price.
func (s *Server) nearestFutures(code string) (contracts.Contract, int64, bool) {
	p, ok := contracts.Lookup(code)
	if !ok {
		return contracts.Contract{}, 0, false
	}
	now := s.now()
	for _, c := range p.Listed(now, 24) {
		if c.IsSpot() || c.Expired(now) {
			continue
		}
		if px := s.settlementCents(c); px > 0 {
			return c, px, true
		}
	}
	return contracts.Contract{}, 0, false
}

// basisTable: GET /api/v1/basis?product=WHT — official local cash prices against the nearest
// futures settlement (package basis).
func (s *Server) basisTable(w http.ResponseWriter, r *http.Request) {
	if s.Basis == nil {
		fail(w, http.StatusServiceUnavailable, "basis not configured")
		return
	}
	code := strings.ToUpper(r.URL.Query().Get("product"))
	if _, ok := basis.Commodities[code]; !ok {
		fail(w, http.StatusBadRequest, "product must be one of the products with official cash prices (e.g. WHT, CRN, SOY)")
		return
	}
	c, fut, ok := s.nearestFutures(code)
	if !ok {
		fail(w, http.StatusNotFound, basis.ErrFutures.Error())
		return
	}
	t, err := s.Basis.Table(r.Context(), code, c.Symbol, fut)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "basis unavailable")
		return
	}
	writeJSON(w, http.StatusOK, t, "")
}
