package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/rescue"
)

// No Harvest Wasted (ARCHITECTURE.md §12, D11). Simulation mode: every lot, option, plan and
// impact figure is simulated; no goods or money move.

// Rescue is the surplus rescue service (package rescue).
type Rescue interface {
	Submit(ctx context.Context, owner string, in rescue.LotInput) (rescue.LotView, error)
	Mine(ctx context.Context, owner string) ([]rescue.LotView, error)
	Withdraw(ctx context.Context, owner, id string) (rescue.LotView, error)
	Options(ctx context.Context, owner, id string) (rescue.Valuation, error)
	Feed(ctx context.Context, product string) ([]rescue.FeedItem, error)
	LatestImpact(ctx context.Context) (rescue.PublicImpact, error)
	Destinations(ctx context.Context) ([]rescue.Destination, error)
	PutDestination(ctx context.Context, operator string, d rescue.Destination) error
	RunPlan(ctx context.Context, operator string) (*rescue.Plan, rescue.Impact, error)

	CreateOffer(ctx context.Context, owner, lotID string, in rescue.OfferInput) (rescue.OfferView, error)
	LotOffers(ctx context.Context, owner, lotID string) ([]rescue.OfferView, error)
	OpenOffers(ctx context.Context, buyer string) ([]rescue.OfferView, error)
	Accept(ctx context.Context, buyer, offerID string) (rescue.Deal, error)
	PlaceStanding(ctx context.Context, buyer string, in rescue.StandingInput) (rescue.StandingView, error)
	MyStanding(ctx context.Context, buyer string) ([]rescue.StandingView, error)
	CancelStanding(ctx context.Context, buyer, id string) (rescue.StandingView, error)
	SellToStanding(ctx context.Context, owner, lotID string, in rescue.SellInput) (rescue.Deal, error)
	Shipments(ctx context.Context, account string) ([]rescue.ShipmentView, error)
	AdvanceShipment(ctx context.Context, operator, id, to, note string) (rescue.ShipmentView, error)
	Inspect(ctx context.Context, buyer, id string, in rescue.InspectionInput) (rescue.ShipmentView, error)
	Resolve(ctx context.Context, operator, id string, r rescue.Resolution) (rescue.ShipmentView, error)
	Disputes(ctx context.Context) ([]rescue.ShipmentView, error)
	MyScore(ctx context.Context, account string) (rescue.Score, error)
	Members(ctx context.Context, coop string) ([]rescue.Member, error)
	PutMember(ctx context.Context, coop string, in rescue.MemberInput) (rescue.Member, error)
	RemoveMember(ctx context.Context, coop, id string) (rescue.Member, error)
	PostTender(ctx context.Context, buyer string, in rescue.TenderInput) (rescue.Tender, error)
	MyTenders(ctx context.Context, buyer string) ([]rescue.Tender, error)
	OpenTenders(ctx context.Context, seller string) ([]rescue.Tender, error)
	PlaceBid(ctx context.Context, seller, tenderID string, in rescue.BidInput) (rescue.Bid, error)
	Award(ctx context.Context, buyer, tenderID, bidID string) (rescue.Deal, error)
	CloseTender(ctx context.Context, buyer, id string) (rescue.Tender, error)
	Alerts(ctx context.Context, account string) ([]rescue.Alert, error)
	ReadAlerts(ctx context.Context, account string, upTo int64) (int64, error)
	MyDestinations(ctx context.Context, account string) ([]rescue.Destination, error)
	IssuePassport(ctx context.Context, account, id string) (rescue.SignedPassport, error)
	PassportByCode(ctx context.Context, code string) (rescue.SignedPassport, error)
	RecordCustoms(ctx context.Context, operator, id string, in rescue.CustomsInput) (rescue.ShipmentView, error)

	// Live & Freshness, market check and exchange sharing.
	Confirm(ctx context.Context, owner, id string, in rescue.ConfirmInput) (rescue.LotView, error)
	Insight(ctx context.Context, id string) (rescue.Insight, error)
	Share(ctx context.Context, owner, lotID string, in rescue.ShareInput) (rescue.Listing, error)
	Unshare(ctx context.Context, owner, id string) (rescue.Listing, error)
	MyListings(ctx context.Context, owner string) ([]rescue.Listing, error)
	Board(ctx context.Context, symbol string) (rescue.ExchangeBoard, error)
	Take(ctx context.Context, buyer, id string, in rescue.TakeInput) (rescue.Deal, error)
}

// CatalogEntry is one product as the intake form needs it.
type CatalogEntry struct {
	Code     string   `json:"code"`
	Name     string   `json:"name"`
	Pathways []string `json:"pathways"`
	// FAOItem is the FAOSTAT item code; Symbol the exchange spot book a lot can be listed next to;
	// ConfirmEveryHours how often a seller confirms a live lot (Live & Freshness).
	FAOItem           int    `json:"faoItem,omitempty"`
	Symbol            string `json:"symbol,omitempty"`
	ConfirmEveryHours int64  `json:"confirmEveryHours"`
}

func (s *Server) rescueRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/rescue/catalog", s.rescueCatalog)
	m.HandleFunc("GET /api/v1/rescue/feed", s.rescueFeed)
	m.HandleFunc("GET /api/v1/rescue/lots/{id}/insight", s.rescueInsight)
	m.HandleFunc("GET /api/v1/rescue/exchange-board", s.rescueBoard)
	m.HandleFunc("POST /api/v1/rescue/lots/{id}/confirm", s.authed(s.rescueConfirm))
	m.HandleFunc("POST /api/v1/rescue/lots/{id}/share", s.authed(s.trader(s.rescueShare)))
	m.HandleFunc("GET /api/v1/rescue/listings", s.authed(s.rescueMyListings))
	m.HandleFunc("POST /api/v1/rescue/listings/{id}/withdraw", s.authed(s.rescueUnshare))
	m.HandleFunc("POST /api/v1/rescue/listings/{id}/take", s.authed(s.trader(s.rescueTake)))
	m.HandleFunc("GET /api/v1/rescue/impact", s.rescueImpact)
	m.HandleFunc("GET /api/v1/rescue/lots", s.authed(s.rescueMine))
	m.HandleFunc("POST /api/v1/rescue/lots", s.authed(s.rescueSubmit))
	m.HandleFunc("GET /api/v1/rescue/lots/{id}/options", s.authed(s.rescueOptions))
	m.HandleFunc("POST /api/v1/rescue/lots/{id}/withdraw", s.authed(s.rescueWithdraw))
	m.HandleFunc("GET /api/v1/admin/rescue/destinations", s.admin(s.rescueDestinations))
	m.HandleFunc("PUT /api/v1/admin/rescue/destinations/{id}", s.admin(s.rescuePutDestination))
	m.HandleFunc("POST /api/v1/admin/rescue/plan", s.admin(s.rescuePlan))
	m.HandleFunc("GET /api/v1/admin/rescue/lots/{id}/options", s.admin(s.rescueOptions))

	// Fast sales and shipments (participants act for themselves only).
	m.HandleFunc("POST /api/v1/rescue/lots/{id}/offers", s.authed(s.trader(s.rescueCreateOffer)))
	m.HandleFunc("GET /api/v1/rescue/lots/{id}/offers", s.authed(s.rescueLotOffers))
	m.HandleFunc("POST /api/v1/rescue/lots/{id}/sell", s.authed(s.trader(s.rescueSell)))
	m.HandleFunc("GET /api/v1/rescue/offers", s.authed(s.rescueOpenOffers))
	m.HandleFunc("POST /api/v1/rescue/offers/{id}/accept", s.authed(s.trader(s.rescueAccept)))
	m.HandleFunc("GET /api/v1/rescue/my-destinations", s.authed(s.rescueMyDestinations))
	m.HandleFunc("GET /api/v1/rescue/standing-orders", s.authed(s.rescueMyStanding))
	m.HandleFunc("POST /api/v1/rescue/standing-orders", s.authed(s.trader(s.rescuePlaceStanding)))
	m.HandleFunc("POST /api/v1/rescue/standing-orders/{id}/cancel", s.authed(s.rescueCancelStanding))
	m.HandleFunc("GET /api/v1/rescue/shipments", s.authed(s.rescueShipments))
	m.HandleFunc("GET /api/v1/rescue/my-score", s.authed(s.rescueMyScore))
	m.HandleFunc("GET /api/v1/rescue/tenders", s.authed(s.rescueOpenTenders))
	m.HandleFunc("GET /api/v1/rescue/my-tenders", s.authed(s.rescueMyTenders))
	m.HandleFunc("POST /api/v1/rescue/tenders", s.authed(s.trader(s.rescuePostTender)))
	m.HandleFunc("POST /api/v1/rescue/tenders/{id}/bids", s.authed(s.trader(s.rescueBid)))
	m.HandleFunc("POST /api/v1/rescue/tenders/{id}/bids/{bid}/award", s.authed(s.trader(s.rescueAward)))
	m.HandleFunc("POST /api/v1/rescue/tenders/{id}/close", s.authed(s.rescueCloseTender))
	m.HandleFunc("GET /api/v1/rescue/alerts", s.authed(s.rescueAlerts))
	m.HandleFunc("POST /api/v1/rescue/alerts/read", s.authed(s.rescueReadAlerts))
	m.HandleFunc("GET /api/v1/rescue/members", s.authed(s.coop(s.rescueMembers)))
	m.HandleFunc("POST /api/v1/rescue/members", s.authed(s.coop(s.rescuePutMember)))
	m.HandleFunc("POST /api/v1/rescue/members/{id}/remove", s.authed(s.coop(s.rescueRemoveMember)))
	m.HandleFunc("POST /api/v1/rescue/shipments/{id}/inspect", s.authed(s.rescueInspect))
	m.HandleFunc("POST /api/v1/admin/rescue/shipments/{id}/advance", s.admin(s.rescueAdvance))
	m.HandleFunc("GET /api/v1/admin/rescue/disputes", s.admin(s.rescueDisputes))
	m.HandleFunc("POST /api/v1/admin/rescue/shipments/{id}/resolve", s.admin(s.rescueResolve))
}

// trader limits a handler to participant accounts (operators and market makers do not trade
// produce).
func (s *Server) trader(h authedHandler) authedHandler {
	return func(w http.ResponseWriter, r *http.Request, c auth.Claims) {
		if c.Role != auth.RoleTrader {
			fail(w, http.StatusForbidden, "only participant accounts buy and sell produce")
			return
		}
		h(w, r, c)
	}
}

// rescueDo runs one service call and writes its result (status on success).
func rescueDo[T any](s *Server, w http.ResponseWriter, status int, f func() (T, error)) {
	if !s.rescueOK(w) {
		return
	}
	v, err := f()
	if err != nil {
		rescueFail(w, err)
		return
	}
	writeJSON(w, status, v, "")
}

func (s *Server) rescueCreateOffer(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.OfferInput
	if !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusCreated, func() (rescue.OfferView, error) {
		return s.Rescue.CreateOffer(r.Context(), c.Sub, r.PathValue("id"), in)
	})
}

func (s *Server) rescueLotOffers(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.OfferView, error) {
		return s.Rescue.LotOffers(r.Context(), c.Sub, r.PathValue("id"))
	})
}

func (s *Server) rescueSell(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.SellInput
	if !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusCreated, func() (rescue.Deal, error) {
		return s.Rescue.SellToStanding(r.Context(), c.Sub, r.PathValue("id"), in)
	})
}

func (s *Server) rescueOpenOffers(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.OfferView, error) { return s.Rescue.OpenOffers(r.Context(), c.Sub) })
}

func (s *Server) rescueAccept(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusCreated, func() (rescue.Deal, error) {
		return s.Rescue.Accept(r.Context(), c.Sub, r.PathValue("id"))
	})
}

func (s *Server) rescueMyDestinations(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.Destination, error) { return s.Rescue.MyDestinations(r.Context(), c.Sub) })
}

func (s *Server) rescueMyStanding(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.StandingView, error) { return s.Rescue.MyStanding(r.Context(), c.Sub) })
}

func (s *Server) rescuePlaceStanding(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.StandingInput
	if !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusCreated, func() (rescue.StandingView, error) {
		return s.Rescue.PlaceStanding(r.Context(), c.Sub, in)
	})
}

func (s *Server) rescueCancelStanding(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() (rescue.StandingView, error) {
		return s.Rescue.CancelStanding(r.Context(), c.Sub, r.PathValue("id"))
	})
}

func (s *Server) rescueShipments(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.ShipmentView, error) { return s.Rescue.Shipments(r.Context(), c.Sub) })
}

type shipmentNote struct {
	State string `json:"state,omitempty"`
	Note  string `json:"note"`
}

func (s *Server) rescueInspect(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.InspectionInput
	if !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusOK, func() (rescue.ShipmentView, error) {
		return s.Rescue.Inspect(r.Context(), c.Sub, r.PathValue("id"), in)
	})
}

// coop limits a handler to accounts whose participant profile says "cooperative" (R2).
func (s *Server) coop(h func(http.ResponseWriter, *http.Request, auth.Claims)) func(http.ResponseWriter, *http.Request, auth.Claims) {
	return func(w http.ResponseWriter, r *http.Request, c auth.Claims) {
		if s.Profiles == nil {
			fail(w, http.StatusServiceUnavailable, "participant profiles not configured")
			return
		}
		p, err := s.Profiles.Get(r.Context(), c.Sub)
		if err != nil {
			s.logger().Error("profile for co-op check", "account", c.Sub, "err", err)
			fail(w, http.StatusInternalServerError, "internal error")
			return
		}
		if p.AccountType != "cooperative" {
			fail(w, http.StatusForbidden, "only cooperative accounts keep a member list; choose Cooperative in your participant profile")
			return
		}
		h(w, r, c)
	}
}

func (s *Server) rescueMembers(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.Member, error) { return s.Rescue.Members(r.Context(), c.Sub) })
}

func (s *Server) rescuePutMember(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.MemberInput
	if !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusOK, func() (rescue.Member, error) { return s.Rescue.PutMember(r.Context(), c.Sub, in) })
}

func (s *Server) rescueRemoveMember(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() (rescue.Member, error) { return s.Rescue.RemoveMember(r.Context(), c.Sub, r.PathValue("id")) })
}

func (s *Server) rescueOpenTenders(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.Tender, error) { return s.Rescue.OpenTenders(r.Context(), c.Sub) })
}

func (s *Server) rescueMyTenders(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.Tender, error) { return s.Rescue.MyTenders(r.Context(), c.Sub) })
}

func (s *Server) rescuePostTender(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.TenderInput
	if !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusCreated, func() (rescue.Tender, error) { return s.Rescue.PostTender(r.Context(), c.Sub, in) })
}

func (s *Server) rescueBid(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.BidInput
	if !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusCreated, func() (rescue.Bid, error) { return s.Rescue.PlaceBid(r.Context(), c.Sub, r.PathValue("id"), in) })
}

func (s *Server) rescueAward(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusCreated, func() (rescue.Deal, error) {
		return s.Rescue.Award(r.Context(), c.Sub, r.PathValue("id"), r.PathValue("bid"))
	})
}

func (s *Server) rescueCloseTender(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() (rescue.Tender, error) { return s.Rescue.CloseTender(r.Context(), c.Sub, r.PathValue("id")) })
}

func (s *Server) rescueAlerts(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.Alert, error) { return s.Rescue.Alerts(r.Context(), c.Sub) })
}

func (s *Server) rescueReadAlerts(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in struct {
		UpTo int64 `json:"upTo"`
	}
	if !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusOK, func() (map[string]int64, error) {
		n, err := s.Rescue.ReadAlerts(r.Context(), c.Sub, in.UpTo)
		return map[string]int64{"read": n}, err
	})
}

func (s *Server) rescueMyScore(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() (rescue.Score, error) { return s.Rescue.MyScore(r.Context(), c.Sub) })
}

func (s *Server) rescueDisputes(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.ShipmentView, error) { return s.Rescue.Disputes(r.Context()) })
}

func (s *Server) rescueResolve(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	// outcome is release, refund or settle (sellerCents of the goods to the farmer); the older
	// {release: true|false} form still works.
	var in struct {
		Release     bool   `json:"release"`
		Outcome     string `json:"outcome"`
		SellerCents int64  `json:"sellerCents"`
		Note        string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Outcome == "" {
		in.Outcome = "refund"
		if in.Release {
			in.Outcome = "release"
		}
	}
	s.logger().Info("operator rescue dispute", "operator", c.Sub, "id", r.PathValue("id"), "outcome", in.Outcome, "sellerCents", in.SellerCents)
	rescueDo(s, w, http.StatusOK, func() (rescue.ShipmentView, error) {
		return s.Rescue.Resolve(r.Context(), c.Sub, r.PathValue("id"), rescue.Resolution{Outcome: in.Outcome, SellerCents: in.SellerCents, Note: in.Note})
	})
}

func (s *Server) rescueAdvance(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in shipmentNote
	if !decode(w, r, &in) {
		return
	}
	s.logger().Info("operator rescue shipment", "operator", c.Sub, "id", r.PathValue("id"), "state", in.State)
	rescueDo(s, w, http.StatusOK, func() (rescue.ShipmentView, error) {
		return s.Rescue.AdvanceShipment(r.Context(), c.Sub, r.PathValue("id"), in.State, in.Note)
	})
}

func (s *Server) rescueOK(w http.ResponseWriter) bool {
	if s.Rescue == nil {
		fail(w, http.StatusServiceUnavailable, "rescue service not configured")
		return false
	}
	return true
}

func rescueFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, rescue.ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	case errors.Is(err, rescue.ErrState):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, rescue.ErrInvalid):
		fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		fail(w, http.StatusServiceUnavailable, "rescue service unavailable")
	}
}

func (s *Server) rescueCatalog(w http.ResponseWriter, _ *http.Request) {
	cat := rescue.DefaultCatalog()
	out := []CatalogEntry{}
	for _, code := range []string{"potato", "tomato", "onion", "citrus", "dates", "wheat", "maize", "rice"} {
		p, ok := cat[code]
		if !ok {
			continue
		}
		e := CatalogEntry{Code: p.Code, Name: p.Name, FAOItem: p.FAOItem, ConfirmEveryHours: int64(rescue.ConfirmEvery(p) / time.Hour)}
		if x, ok := rescue.ExchangeProduct(p.Code); ok {
			e.Symbol = x.SpotSymbol()
		}
		for _, pw := range p.Pathways {
			e.Pathways = append(e.Pathways, pw.Kind.String()+":"+pw.Code)
		}
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, out, "")
}

func (s *Server) rescueFeed(w http.ResponseWriter, r *http.Request) {
	if !s.rescueOK(w) {
		return
	}
	f, err := s.Rescue.Feed(r.Context(), r.URL.Query().Get("product"))
	if err != nil {
		rescueFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f, "")
}

func (s *Server) rescueImpact(w http.ResponseWriter, r *http.Request) {
	if !s.rescueOK(w) {
		return
	}
	im, err := s.Rescue.LatestImpact(r.Context())
	if err != nil {
		rescueFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, im, "")
}

func (s *Server) rescueMine(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.rescueOK(w) {
		return
	}
	ls, err := s.Rescue.Mine(r.Context(), c.Sub)
	if err != nil {
		rescueFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ls, "")
}

func (s *Server) rescueSubmit(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if c.Role != auth.RoleTrader {
		fail(w, http.StatusForbidden, "only participant accounts report surplus")
		return
	}
	var in rescue.LotInput
	if !s.rescueOK(w) || !decode(w, r, &in) {
		return
	}
	if s.Farmers != nil {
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
	l, err := s.Rescue.Submit(r.Context(), c.Sub, in)
	if err != nil {
		rescueFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l, "")
}

func (s *Server) rescueOptions(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.rescueOK(w) {
		return
	}
	owner := c.Sub
	if c.Role == auth.RoleAdmin {
		owner = ""
	}
	v, err := s.Rescue.Options(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		rescueFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v, "")
}

func (s *Server) rescueWithdraw(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.rescueOK(w) {
		return
	}
	l, err := s.Rescue.Withdraw(r.Context(), c.Sub, r.PathValue("id"))
	if err != nil {
		rescueFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l, "")
}

func (s *Server) rescueDestinations(w http.ResponseWriter, r *http.Request, _ auth.Claims) {
	if !s.rescueOK(w) {
		return
	}
	ds, err := s.Rescue.Destinations(r.Context())
	if err != nil {
		rescueFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ds, "")
}

func (s *Server) rescuePutDestination(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var d rescue.Destination
	if !s.rescueOK(w) || !decode(w, r, &d) {
		return
	}
	if d.ID != r.PathValue("id") {
		fail(w, http.StatusBadRequest, "id in body must match the path")
		return
	}
	if err := s.Rescue.PutDestination(r.Context(), c.Sub, d); err != nil {
		rescueFail(w, err)
		return
	}
	s.logger().Info("operator rescue destination", "operator", c.Sub, "id", d.ID)
	writeJSON(w, http.StatusOK, d, "")
}

type planResp struct {
	Plan   *rescue.Plan  `json:"plan"`
	Impact rescue.Impact `json:"impact"`
}

func (s *Server) rescuePlan(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if !s.rescueOK(w) {
		return
	}
	p, im, err := s.Rescue.RunPlan(r.Context(), c.Sub)
	if err != nil {
		rescueFail(w, err)
		return
	}
	s.logger().Info("operator rescue plan", "operator", c.Sub, "kg", p.TotalKg)
	writeJSON(w, http.StatusOK, planResp{Plan: p, Impact: im}, "")
}

// ---- Live & Freshness, market check, exchange sharing ---------------------------------------

func (s *Server) rescueConfirm(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.ConfirmInput
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusOK, func() (rescue.LotView, error) { return s.Rescue.Confirm(r.Context(), c.Sub, r.PathValue("id"), in) })
}

// rescueInsight is public: the market check shows no owner, floor or exact location.
func (s *Server) rescueInsight(w http.ResponseWriter, r *http.Request) {
	rescueDo(s, w, http.StatusOK, func() (rescue.Insight, error) { return s.Rescue.Insight(r.Context(), r.PathValue("id")) })
}

func (s *Server) rescueBoard(w http.ResponseWriter, r *http.Request) {
	rescueDo(s, w, http.StatusOK, func() (rescue.ExchangeBoard, error) {
		return s.Rescue.Board(r.Context(), r.URL.Query().Get("symbol"))
	})
}

func (s *Server) rescueShare(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.ShareInput
	if !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusCreated, func() (rescue.Listing, error) { return s.Rescue.Share(r.Context(), c.Sub, r.PathValue("id"), in) })
}

func (s *Server) rescueMyListings(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() ([]rescue.Listing, error) { return s.Rescue.MyListings(r.Context(), c.Sub) })
}

func (s *Server) rescueUnshare(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	rescueDo(s, w, http.StatusOK, func() (rescue.Listing, error) { return s.Rescue.Unshare(r.Context(), c.Sub, r.PathValue("id")) })
}

func (s *Server) rescueTake(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	var in rescue.TakeInput
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	rescueDo(s, w, http.StatusCreated, func() (rescue.Deal, error) { return s.Rescue.Take(r.Context(), c.Sub, r.PathValue("id"), in) })
}
