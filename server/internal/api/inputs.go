package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/inputs"
)

// The farm inputs desk, input vouchers and input credit (package inputs). Simulation mode (D1):
// nothing is paid or lent.

func (s *Server) inputsRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/inputs/reference", s.inputsReference)
	m.HandleFunc("GET /api/v1/inputs/offers", s.inputsList)
	m.HandleFunc("POST /api/v1/inputs/offers", s.authed(s.trader(s.inputsCreate)))
	m.HandleFunc("POST /api/v1/inputs/offers/{id}/withdraw", s.authed(s.trader(s.inputsWithdraw)))
	m.HandleFunc("POST /api/v1/inputs/offers/{id}/orders", s.authed(s.trader(s.inputsOrder)))
	m.HandleFunc("POST /api/v1/inputs/orders/{id}/{action}", s.authed(s.trader(s.inputsOrderAction)))
	m.HandleFunc("POST /api/v1/inputs/vouchers", s.authed(s.trader(s.inputsVoucher)))
	m.HandleFunc("GET /api/v1/inputs/mine", s.authed(s.inputsMine))
	m.HandleFunc("GET /api/v1/finance/requests", s.financeList)
	m.HandleFunc("POST /api/v1/finance/requests", s.authed(s.trader(s.financeRequest)))
	m.HandleFunc("POST /api/v1/finance/requests/{id}/withdraw", s.authed(s.trader(s.financeWithdraw)))
	m.HandleFunc("POST /api/v1/finance/requests/{id}/offers", s.authed(s.trader(s.financeOffer)))
	m.HandleFunc("POST /api/v1/finance/offers/{id}/{action}", s.authed(s.trader(s.financeAnswer)))
	m.HandleFunc("GET /api/v1/finance/mine", s.authed(s.financeMine))
}

func inputsFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, inputs.ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	case errors.Is(err, inputs.ErrForbidden):
		fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, inputs.ErrState):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, inputs.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		fail(w, http.StatusServiceUnavailable, "inputs desk unavailable")
	}
}

// inputsDo runs one service call when the desk is configured and writes its result.
func inputsDo[T any](s *Server, w http.ResponseWriter, status int, f func() (T, error)) {
	if s.Inputs == nil {
		fail(w, http.StatusServiceUnavailable, "inputs desk not configured")
		return
	}
	v, err := f()
	if err != nil {
		inputsFail(w, err)
		return
	}
	writeJSON(w, status, v, "")
}

func (s *Server) inputsReference(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=86400")
	writeJSON(w, http.StatusOK, map[string]any{"categories": inputs.Categories, "units": inputs.Units,
		"maxAdvancePct": inputs.MaxAdvancePct, "disclaimer": inputs.Disclaimer}, "")
}

func limitParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	v := r.URL.Query().Get("limit")
	if v == "" {
		return 0, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		fail(w, http.StatusBadRequest, "limit must be a number")
		return 0, false
	}
	return n, true
}

func (s *Server) inputsList(w http.ResponseWriter, r *http.Request) {
	n, ok := limitParam(w, r)
	if !ok {
		return
	}
	viewer, _ := s.viewer(r)
	f := inputs.OfferFilter{Category: r.URL.Query().Get("category"), Country: r.URL.Query().Get("country"), Limit: n}
	inputsDo(s, w, http.StatusOK, func() ([]inputs.Offer, error) { return s.Inputs.ListOffers(r.Context(), f, viewer) })
}

func (s *Server) inputsCreate(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in inputs.OfferRequest
	if !decode(w, r, &in) {
		return
	}
	inputsDo(s, w, http.StatusCreated, func() (inputs.Offer, error) { return s.Inputs.CreateOffer(r.Context(), c.Sub, in) })
}

func (s *Server) inputsWithdraw(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	inputsDo(s, w, http.StatusOK, func() (inputs.Offer, error) { return s.Inputs.WithdrawOffer(r.Context(), r.PathValue("id"), c.Sub) })
}

func (s *Server) inputsOrder(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in inputs.OrderRequest
	if !decode(w, r, &in) {
		return
	}
	inputsDo(s, w, http.StatusCreated, func() (inputs.Order, error) { return s.Inputs.Order(r.Context(), c.Sub, r.PathValue("id"), in) })
}

func (s *Server) inputsOrderAction(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	inputsDo(s, w, http.StatusOK, func() (inputs.Order, error) {
		return s.Inputs.OrderAction(r.Context(), c.Sub, r.PathValue("id"), r.PathValue("action"))
	})
}

func (s *Server) inputsVoucher(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in inputs.VoucherRequest
	if !decode(w, r, &in) {
		return
	}
	inputsDo(s, w, http.StatusCreated, func() (inputs.Voucher, error) { return s.Inputs.CreateVoucher(r.Context(), c.Sub, in) })
}

func (s *Server) inputsMine(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	inputsDo(s, w, http.StatusOK, func() (inputs.Desk, error) { return s.Inputs.DeskFor(r.Context(), c.Sub) })
}

func (s *Server) financeList(w http.ResponseWriter, r *http.Request) {
	n, ok := limitParam(w, r)
	if !ok {
		return
	}
	viewer, _ := s.viewer(r)
	inputsDo(s, w, http.StatusOK, func() ([]inputs.FinanceRequest, error) { return s.Inputs.ListFinance(r.Context(), viewer, n) })
}

func (s *Server) financeRequest(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in inputs.FinanceRequestBody
	if !decode(w, r, &in) {
		return
	}
	inputsDo(s, w, http.StatusCreated, func() (inputs.FinanceRequest, error) { return s.Inputs.RequestFinance(r.Context(), c.Sub, in) })
}

func (s *Server) financeWithdraw(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	inputsDo(s, w, http.StatusOK, func() (inputs.FinanceRequest, error) {
		return s.Inputs.WithdrawFinance(r.Context(), c.Sub, r.PathValue("id"))
	})
}

func (s *Server) financeOffer(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in inputs.FinanceOfferBody
	if !decode(w, r, &in) {
		return
	}
	inputsDo(s, w, http.StatusCreated, func() (inputs.FinanceOffer, error) {
		return s.Inputs.OfferFinance(r.Context(), c.Sub, r.PathValue("id"), in)
	})
}

func (s *Server) financeAnswer(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	inputsDo(s, w, http.StatusOK, func() (inputs.FinanceOffer, error) {
		return s.Inputs.AnswerFinance(r.Context(), c.Sub, r.PathValue("id"), r.PathValue("action"))
	})
}

func (s *Server) financeMine(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	inputsDo(s, w, http.StatusOK, func() (inputs.FinanceDesk, error) { return s.Inputs.FinanceDeskFor(r.Context(), c.Sub) })
}
