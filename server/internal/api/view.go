package api

import (
	"errors"
	"net/http"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/risk"
)

// RiskView is implemented by a Risk that can also answer "what if" questions and list open
// orders (the farmexcd risk engine does). Without it the two endpoints answer 503.
type RiskView interface {
	PreviewNew(account string, cmd book.Command) (risk.Preview, error)
	OpenOrders(account string) []risk.OpenOrder
}

// Figures are an account's margin numbers in US cents (paper money).
type Figures struct {
	EquityCents      int64 `json:"equityCents"`
	InitialCents     int64 `json:"initialMarginCents"`
	MaintenanceCents int64 `json:"maintenanceMarginCents"`
	SpotReserveCents int64 `json:"spotReserveCents"`
	AvailableCents   int64 `json:"availableCents"`
}

func figures(f risk.Figures) Figures {
	return Figures{EquityCents: f.Equity, InitialCents: f.Initial, MaintenanceCents: f.Maintenance,
		SpotReserveCents: f.SpotReserve, AvailableCents: f.Available}
}

// PreviewResp is the body of POST /api/v1/orders/preview: the account's figures now and with the
// order added, and whether the pre-trade check would accept it right now. Advisory only: the
// check runs again when the order is submitted.
type PreviewResp struct {
	Symbol        string  `json:"symbol"`
	Accepted      bool    `json:"accepted"`
	Reason        string  `json:"reason,omitempty"`
	NotionalCents int64   `json:"notionalCents"`
	MaxFeeCents   int64   `json:"maxFeeCents"`
	Before        Figures `json:"before"`
	After         Figures `json:"after"`
}

// OpenOrder is one entry of GET /api/v1/orders.
type OpenOrder struct {
	Symbol     string `json:"symbol"`
	OrderID    uint64 `json:"orderId"`
	Side       string `json:"side"`
	Type       string `json:"type"`
	PriceCents int64  `json:"priceCents,omitempty"`
	Qty        int64  `json:"qty"`
	FilledQty  int64  `json:"filledQty"`
}

var typeNames = map[book.OrderType]string{book.Limit: "limit", book.Market: "market", book.Stop: "stop", book.StopLimit: "stop_limit"}

func (s *Server) riskView(w http.ResponseWriter) (RiskView, bool) {
	v, ok := s.Risk.(RiskView)
	if !ok || v == nil {
		fail(w, http.StatusServiceUnavailable, "risk service not configured")
		return nil, false
	}
	return v, true
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request, cl auth.Claims) {
	v, ok := s.riskView(w)
	if !ok {
		return
	}
	req, _, _, cmd, ok := s.command(w, r, cl)
	if !ok {
		return
	}
	if req.Qty <= 0 {
		fail(w, http.StatusBadRequest, "qty must be a positive number of contracts")
		return
	}
	pv, err := v.PreviewNew(cl.Sub, cmd)
	if err != nil {
		if errors.Is(err, risk.ErrOverflow) {
			fail(w, http.StatusBadRequest, "order too large to evaluate")
			return
		}
		fail(w, http.StatusServiceUnavailable, "risk service unavailable")
		return
	}
	out := PreviewResp{Symbol: req.Symbol, Accepted: pv.Decision == nil, NotionalCents: pv.NotionalCents,
		MaxFeeCents: pv.MaxFeeCents, Before: figures(pv.Now), After: figures(pv.After)}
	if pv.Decision != nil {
		out.Reason = pv.Decision.Error()
	}
	writeJSON(w, http.StatusOK, out, "")
}

func (s *Server) openOrders(w http.ResponseWriter, _ *http.Request, cl auth.Claims) {
	v, ok := s.riskView(w)
	if !ok {
		return
	}
	list := v.OpenOrders(cl.Sub)
	out := make([]OpenOrder, 0, len(list))
	for _, o := range list {
		out = append(out, OpenOrder{Symbol: o.Symbol, OrderID: o.ID, Side: o.Side.String(), Type: typeNames[o.Type],
			PriceCents: o.PriceCents, Qty: o.Qty, FilledQty: o.Filled})
	}
	writeJSON(w, http.StatusOK, out, "")
}
