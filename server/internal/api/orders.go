package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// OrderReq is a new order. Prices are US cents per unit and must be on the contract's tick grid.
type OrderReq struct {
	Symbol         string `json:"symbol"`
	Side           string `json:"side"`           // buy | sell
	Type           string `json:"type"`           // limit | market | stop | stop_limit
	TIF            string `json:"tif"`            // gtc (default) | day | ioc | fok
	PriceCents     int64  `json:"priceCents"`     // limit and stop_limit
	StopPriceCents int64  `json:"stopPriceCents"` // stop and stop_limit
	Qty            int64  `json:"qty"`
	Display        int64  `json:"display"` // iceberg peak; 0 = fully visible
}

// AmendReq changes a resting order. Lowering only the quantity keeps queue priority.
type AmendReq struct {
	PriceCents int64 `json:"priceCents"`
	Qty        int64 `json:"qty"`
}

// OrderResp lists what happened to the caller's order(s) in this command.
type OrderResp struct {
	Events []marketdata.OrderEvent `json:"events"`
}

var (
	sides = map[string]book.Side{"buy": book.Buy, "sell": book.Sell}
	types = map[string]book.OrderType{"limit": book.Limit, "market": book.Market, "stop": book.Stop, "stop_limit": book.StopLimit}
	tifs  = map[string]book.TIF{"": book.GTC, "gtc": book.GTC, "day": book.DAY, "ioc": book.IOC, "fok": book.FOK}
)

// price converts optional cents (0 = absent) to ticks.
func price(p contracts.Product, cents int64, field string) (int64, error) {
	if cents == 0 {
		return 0, nil
	}
	t, err := p.ToTicks(cents)
	if err != nil {
		return 0, errors.New(field + " must be a positive multiple of the " + strconv.FormatInt(p.TickCents, 10) + "-cent tick")
	}
	return t, nil
}

// command validates a new-order request and turns it into an engine command. On failure it has
// already answered.
func (s *Server) command(w http.ResponseWriter, r *http.Request, cl auth.Claims) (OrderReq, *shard.Shard, contracts.Contract, book.Command, bool) {
	var req OrderReq
	var cmd book.Command
	if !decode(w, r, &req) {
		return req, nil, contracts.Contract{}, cmd, false
	}
	sh, c, ok := s.lookup(w, req.Symbol)
	if !ok {
		return req, nil, c, cmd, false
	}
	side, ok1 := sides[req.Side]
	typ, ok2 := types[req.Type]
	tif, ok3 := tifs[req.TIF]
	switch {
	case !ok1:
		fail(w, http.StatusBadRequest, "side must be buy or sell")
		return req, nil, c, cmd, false
	case !ok2:
		fail(w, http.StatusBadRequest, "type must be limit, market, stop or stop_limit")
		return req, nil, c, cmd, false
	case !ok3:
		fail(w, http.StatusBadRequest, "tif must be gtc, day, ioc or fok")
		return req, nil, c, cmd, false
	}
	px, err := price(c.Product, req.PriceCents, "priceCents")
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return req, nil, c, cmd, false
	}
	stop, err := price(c.Product, req.StopPriceCents, "stopPriceCents")
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return req, nil, c, cmd, false
	}
	cmd = book.Command{Kind: book.CmdNewOrder, Symbol: req.Symbol, Account: cl.Sub,
		Side: side, Type: typ, TIF: tif, Price: px, StopPrice: stop, Qty: req.Qty, Display: req.Display}
	return req, sh, c, cmd, true
}

func (s *Server) newOrder(w http.ResponseWriter, r *http.Request, cl auth.Claims) {
	if s.orderLimited(w, cl.Sub) {
		return
	}
	req, sh, c, cmd, ok := s.command(w, r, cl)
	if !ok || s.marketClosed(w, c) {
		return
	}
	if s.Risk != nil {
		defer s.Risk.Lock(cl.Sub)()
		if err := s.Risk.CheckNew(cl.Sub, cmd); err != nil {
			riskReject(w, req.Symbol, err)
			return
		}
	}
	s.submit(w, sh, c.Product, cl.Sub, cmd)
}

// riskReject answers 422 with a rejection event, like an engine rejection.
func riskReject(w http.ResponseWriter, symbol string, err error) {
	writeJSON(w, http.StatusUnprocessableEntity, OrderResp{Events: []marketdata.OrderEvent{{Type: book.EvRejected.String(), Symbol: symbol, Reason: err.Error()}}}, "")
}

func orderRef(w http.ResponseWriter, r *http.Request, s *Server) (*shard.Shard, contracts.Contract, uint64, bool) {
	sh, c, ok := s.lookup(w, r.PathValue("symbol"))
	if !ok {
		return nil, c, 0, false
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		fail(w, http.StatusBadRequest, "order id must be a positive integer")
		return nil, c, 0, false
	}
	return sh, c, id, true
}

func (s *Server) amend(w http.ResponseWriter, r *http.Request, cl auth.Claims) {
	if s.orderLimited(w, cl.Sub) {
		return
	}
	sh, c, id, ok := orderRef(w, r, s)
	if !ok {
		return
	}
	if s.marketClosed(w, c) {
		return
	}
	var req AmendReq
	if !decode(w, r, &req) {
		return
	}
	if req.PriceCents == 0 {
		fail(w, http.StatusBadRequest, "priceCents is required")
		return
	}
	px, err := price(c.Product, req.PriceCents, "priceCents")
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.Risk != nil {
		defer s.Risk.Lock(cl.Sub)()
		if err := s.Risk.CheckAmend(cl.Sub, c.Symbol, id, px, req.Qty); err != nil {
			riskReject(w, c.Symbol, err)
			return
		}
	}
	s.submit(w, sh, c.Product, cl.Sub, book.Command{Kind: book.CmdReplace, Symbol: c.Symbol, Account: cl.Sub, OrderID: id, Price: px, Qty: req.Qty})
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request, cl auth.Claims) {
	if s.orderLimited(w, cl.Sub) {
		return
	}
	sh, c, id, ok := orderRef(w, r, s)
	if !ok {
		return
	}
	s.submit(w, sh, c.Product, cl.Sub, book.Command{Kind: book.CmdCancel, Symbol: c.Symbol, Account: cl.Sub, OrderID: id})
}

func (s *Server) submit(w http.ResponseWriter, sh *shard.Shard, p contracts.Product, account string, cmd book.Command) {
	ev, err := sh.Submit(cmd)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "engine unavailable; order not accepted")
		return
	}
	out := marketdata.Visible(ev, account, p)
	status := http.StatusOK
	if len(out) > 0 && out[0].Type == book.EvRejected.String() {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, OrderResp{Events: out}, "")
}
