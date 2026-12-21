// Package api is the FarmExc REST gateway. Every response is a JSON envelope carrying
// "mode":"simulation" (ARCHITECTURE.md D1). Prices on the wire are integer US cents per unit;
// quantities are integer contracts (lots). No floats are accepted or produced.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/apikeys"
	"github.com/galmasada-lab/farmexc/server/internal/assistant"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/basis"
	"github.com/galmasada-lab/farmexc/server/internal/delivery"
	"github.com/galmasada-lab/farmexc/server/internal/efp"
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/inputs"
	"github.com/galmasada-lab/farmexc/server/internal/land"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/onboard"
	"github.com/galmasada-lab/farmexc/server/internal/sanctions"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
	"github.com/galmasada-lab/farmexc/server/internal/suppliers"
	"github.com/galmasada-lab/farmexc/server/internal/tradedocs"
)

// Mode is the only mode this build runs in.
const Mode = "simulation"

const maxBody = 8 << 10

// Server serves the REST API.
type Server struct {
	Router *shard.Router
	Signer *auth.Signer
	Hub    *marketdata.Hub
	// CheckOrigin decides which browser origins may open the WebSocket (nil = same origin).
	CheckOrigin func(*http.Request) bool
	// Ready, if set, is consulted by /healthz in addition to the engine shards (e.g. database ping).
	Ready func() error
	// Accounts, if set, opens paper-money accounts on first session and serves /api/v1/account.
	Accounts Accounts
	// Risk, if set, runs the pre-trade margin check on new orders and amendments.
	Risk Risk
	// Delivery, if set, serves warehouse receipts and spot escrows.
	Delivery *delivery.Service
	// Escrow, if set, is the escrow provider layer (sandbox by default): deal escrows, the fee
	// quote and provider webhooks.
	Escrow *escrow.Layer
	// Fills, if set, serves the account's own trade history (GET /api/v1/fills).
	Fills FillHistory
	// Profiles, if set, serves participant profiles and the identity review queue.
	Profiles Profiles
	// Reports, if set, serves settlement prices, the stock report and the verified badge lookup.
	Reports Reports
	// Waitlist, if set, serves the public launch waitlist form and its operator list.
	Waitlist Waitlist
	// Consents, if set, serves each account's data choices (opt-in, off by default).
	Consents Consents
	// Fees is the schedule the ledger charges, shown on the public fee page (default ledger.DefaultFees).
	Fees *ledger.FeeSchedule
	// Alerts, if set, serves surveillance alerts to the operator.
	Alerts Alerts
	// Rescue, if set, serves the No Harvest Wasted sector (lot intake, feed, impact, plans).
	Rescue Rescue
	// Anchor, if set, serves the public blockchain proofs (package anchor).
	Anchor Anchor
	// AgData, if set, serves outside agricultural data: weather and crop risk, field mapping and
	// the African-language catalogue (package agdata).
	AgData AgData
	// MarketIntel, if set, serves official market data: reference prices, local market prices,
	// crop condition and world supply (package marketintel).
	MarketIntel MarketIntel
	// Farmers, if set, serves easy farmer onboarding: phone sign-in, the ladder to verified
	// seller, the assistant, the supply board and co-op enrollment (package onboard). A farmer
	// account must be a verified seller before it reports a lot for sale.
	Farmers *onboard.Service
	// Assistant, if set, is the farmer chat's language-model assistant; the operator reads its
	// usage and spend (package assistant).
	Assistant *assistant.Service
	// FarmerChannels holds the SMS and WhatsApp webhook settings (all off by default).
	FarmerChannels onboard.Config
	// Board, if set, serves the offer and request board (package board).
	Board Board
	// FX, if set, serves daily exchange rates (package fx).
	FX FX
	// Liquidity is the G6 dashboard and order-book opening rule (package liquidity); nil disables it.
	Liquidity Liquidity
	// Log receives operator actions (nil = slog.Default()).
	Log *slog.Logger
	// Credentials, if set, makes POST /api/v1/session require a password (production always sets
	// it; without it the session endpoint is the password-less Phase 2 stub used by unit tests).
	Credentials Credentials
	// Limits, if set, rate-limits the API per client address and order entry per account.
	Limits *Limits
	// MarketMaker, if set, is controlled from the operator desk.
	MarketMaker MarketMaker
	// TradeDocs, if set, is the trade-document register for deal escrows (package tradedocs).
	TradeDocs *tradedocs.Service
	// Sanctions, if set, is sanctions screening against the UN, EU and OFAC lists (package sanctions).
	Sanctions *sanctions.Service
	// Suppliers, if set, serves public supplier profiles (package suppliers).
	Suppliers *suppliers.Service
	// Now is the clock for the contract wizard and trading hours (nil = time.Now).
	Now func() time.Time
	// TradingHours, if true, refuses new orders and amendments outside each product's trading
	// hours, on weekends and exchange holidays, and after a contract's last trading day
	// (contracts.TradingStatus). Production turns it on (FARMEXC_TRADING_HOURS); tests leave it off.
	TradingHours bool
	// EFP, if set, serves exchange-for-physical requests (package efp).
	EFP *efp.Store
	// Basis, if set, serves regional basis from official prices (package basis).
	Basis *basis.Service
	// Land, if set, serves the land desk: land for sale or lease and farm partnerships (package land).
	Land *land.Service
	// Inputs, if set, serves the farm inputs desk, input vouchers and input credit (package inputs).
	Inputs *inputs.Service
	// APIKeys, if set, lets a participant's own systems call the API with a key (package apikeys).
	APIKeys *apikeys.Store
}

// Risk is the pre-trade check. Lock serialises one account's order entry; it is held across the
// check and the submission so two orders cannot use the same collateral.
type Risk interface {
	Lock(account string) func()
	CheckNew(account string, cmd book.Command) error
	CheckAmend(account, symbol string, id uint64, priceTicks, qty int64) error
}

// Accounts is the ledger as the gateway sees it.
type Accounts interface {
	// Open funds a new account with paper money once; later calls do nothing.
	Open(ctx context.Context, account string) error
	// Summary returns the account's balances and positions.
	Summary(ctx context.Context, account string) (AccountSummary, error)
}

// AccountSummary is the body of GET /api/v1/account. Money is integer US cents (paper money).
type AccountSummary struct {
	Account           string `json:"account"`
	Currency          string `json:"currency"`
	CashCents         int64  `json:"cashCents"`
	SettlementCents   int64  `json:"settlementCents"`
	MarginLockedCents int64  `json:"marginLockedCents"`
	UnrealizedCents   int64  `json:"unrealizedCents"`
	EquityCents       int64  `json:"equityCents"` // cash + settlement escrow + unrealized
	MaintenanceCents  int64  `json:"maintenanceMarginCents"`
	InitialCents      int64  `json:"initialMarginCents"` // positions and open orders
	SpotReserveCents  int64  `json:"spotReserveCents"`   // cash held for open spot buys and fees
	AvailableCents    int64  `json:"availableCents"`     // free for new risk
	// PositionMaintenanceCents is maintenance margin on positions alone; equity below it is a
	// margin call (new risk is refused; liquidation follows in a later release).
	PositionMaintenanceCents int64           `json:"positionMaintenanceMarginCents"`
	MarginCall               bool            `json:"marginCall"`
	Positions                []PositionEntry `json:"positions"`
}

// PositionEntry is a net position in contracts (positive = long), marked to the last trade
// (or settlement price).
type PositionEntry struct {
	Symbol          string `json:"symbol"`
	NetQty          int64  `json:"netQty"`
	MarkCents       int64  `json:"markCents"`
	UnrealizedCents int64  `json:"unrealizedCents"`
}

type envelope struct {
	Mode  string `json:"mode"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, data any, errMsg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-FarmExc-Mode", Mode)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(envelope{Mode: Mode, Data: data, Error: errMsg})
}

func fail(w http.ResponseWriter, status int, msg string) { writeJSON(w, status, nil, msg) }

// Handler returns the HTTP handler with all routes.
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", s.health)
	m.HandleFunc("POST /api/v1/session", s.session)
	m.HandleFunc("GET /api/v1/instruments", s.instruments)
	m.HandleFunc("GET /api/v1/instruments/{symbol}/book", s.depth)
	m.HandleFunc("GET /api/v1/instruments/{symbol}/trades", s.trades)
	m.HandleFunc("GET /api/v1/instruments/{symbol}/candles", s.candles)
	m.HandleFunc("GET /api/v1/stream", s.stream)
	m.HandleFunc("GET /api/v1/orders", s.authed(s.openOrders))
	m.HandleFunc("POST /api/v1/orders", s.authed(s.newOrder))
	m.HandleFunc("POST /api/v1/orders/preview", s.authed(s.preview))
	m.HandleFunc("PATCH /api/v1/orders/{symbol}/{id}", s.authed(s.amend))
	m.HandleFunc("DELETE /api/v1/orders/{symbol}/{id}", s.authed(s.cancel))
	m.HandleFunc("GET /api/v1/account", s.authed(s.account))
	m.HandleFunc("GET /api/v1/fills", s.authed(s.fills))
	s.deliveryRoutes(m)
	s.adminRoutes(m)
	s.complianceRoutes(m)
	s.marketMakerRoutes(m)
	s.contractRoutes(m)
	s.rescueRoutes(m)
	s.waitlistRoutes(m)
	s.dataRoutes(m)
	s.liquidityRoutes(m)
	s.reportsRoutes(m)
	s.escrowRoutes(m)
	s.tradeDocRoutes(m)
	s.sanctionsRoutes(m)
	s.proofRoutes(m)
	s.agdataRoutes(m)
	s.marketIntelRoutes(m)
	s.farmerRoutes(m)
	s.assistantRoutes(m)
	s.rulesRoutes(m)
	s.fxRoutes(m)
	s.boardRoutes(m)
	s.farmGateRoutes(m)
	s.landRoutes(m)
	s.inputsRoutes(m)
	s.apiKeyRoutes(m)
	return recoverer(s.limitByAddress(jsonErrors(m)))
}

// statusOnly captures the status and headers of the mux's built-in 404/405 replies.
type statusOnly struct {
	h      http.Header
	status int
}

func (s *statusOnly) Header() http.Header         { return s.h }
func (s *statusOnly) Write(b []byte) (int, error) { return len(b), nil }
func (s *statusOnly) WriteHeader(code int)        { s.status = code }

// jsonErrors turns the mux's plain-text 404 and 405 replies into the JSON envelope.
func jsonErrors(m *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := m.Handler(r)
		if pattern != "" {
			m.ServeHTTP(w, r)
			return
		}
		rec := &statusOnly{h: http.Header{}, status: http.StatusOK}
		h.ServeHTTP(rec, r)
		if allow := rec.h.Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		switch rec.status {
		case http.StatusMethodNotAllowed:
			fail(w, rec.status, "method not allowed")
		default:
			fail(w, http.StatusNotFound, "not found")
		}
	})
}

func recoverer(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				fail(w, http.StatusInternalServerError, "internal error")
			}
		}()
		h.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	for _, sh := range s.Router.Shards {
		if err := sh.Read(func(*book.Engine) {}); err != nil {
			fail(w, http.StatusServiceUnavailable, "engine unavailable")
			return
		}
	}
	if s.Ready != nil {
		if err := s.Ready(); err != nil {
			fail(w, http.StatusServiceUnavailable, "dependency unavailable")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "instruments": len(s.Router.Symbols())}, "")
}

func (s *Server) account(w http.ResponseWriter, r *http.Request, c auth.Claims) {
	if s.Accounts == nil {
		fail(w, http.StatusServiceUnavailable, "account service not configured")
		return
	}
	sum, err := s.Accounts.Summary(r.Context(), c.Sub)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "account service unavailable")
		return
	}
	if sum.Positions == nil {
		sum.Positions = []PositionEntry{}
	}
	writeJSON(w, http.StatusOK, sum, "")
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		fail(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			fail(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		}
		return false
	}
	if _, err := dec.Token(); err != io.EOF {
		fail(w, http.StatusBadRequest, "invalid JSON body: trailing data")
		return false
	}
	return true
}

// --- sessions ---

// sessionReq opens a session. With Credentials set, Password is required; Create registers a new
// account with that password, otherwise the password is checked.
type sessionReq struct {
	Account  string `json:"account"`
	Password string `json:"password,omitempty"`
	Create   bool   `json:"create,omitempty"`
}

type sessionResp struct {
	Token   string `json:"token"`
	Account string `json:"account"`
	Role    string `json:"role"`
	Expires string `json:"expires"`
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	var req sessionReq
	if !decode(w, r, &req) {
		return
	}
	if !auth.ValidAccount(req.Account, auth.RoleTrader) {
		fail(w, http.StatusBadRequest, "account must be 3-32 characters: lowercase letters, digits, '-' or '_' (the mm-sim- prefix is reserved)")
		return
	}
	if onboard.IsFarmerAccount(req.Account) {
		fail(w, http.StatusBadRequest, "names of the form f-0123456789ab are farmer accounts; farmers sign in with their phone number")
		return
	}
	if s.Credentials != nil && !s.checkPassword(w, r, req) {
		return
	}
	tok, c, err := s.Signer.Issue(req.Account, auth.RoleTrader)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.Accounts != nil {
		if err := s.Accounts.Open(r.Context(), c.Sub); err != nil {
			fail(w, http.StatusServiceUnavailable, "account service unavailable")
			return
		}
	}
	writeJSON(w, http.StatusOK, sessionResp{Token: tok, Account: c.Sub, Role: c.Role, Expires: time.Unix(c.Exp, 0).UTC().Format(time.RFC3339)}, "")
}

type authedHandler func(http.ResponseWriter, *http.Request, auth.Claims)

func (s *Server) authed(h authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="farmexc"`)
			fail(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		if apikeys.IsKey(tok) {
			s.keyAuthed(w, r, tok, h)
			return
		}
		c, err := s.Signer.Verify(tok)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="farmexc", error="invalid_token"`)
			fail(w, http.StatusUnauthorized, err.Error())
			return
		}
		h(w, r, c)
	}
}

// --- market data ---

// Instrument is one listed contract.
type Instrument struct {
	Symbol         string `json:"symbol"`
	Product        string `json:"product"`
	Name           string `json:"name"`
	Group          string `json:"group"`
	Size           int64  `json:"size"`
	Unit           string `json:"unit"`
	TickCents      int64  `json:"tickCents"`
	LimitCents     int64  `json:"limitCents"`
	Match          string `json:"match"`
	Settlement     string `json:"settlement"`
	Month          string `json:"month,omitempty"`          // YYYY-MM; empty for spot
	LastTradingDay string `json:"lastTradingDay,omitempty"` // YYYY-MM-DD
	Status         string `json:"status"`
	LastCents      int64  `json:"lastCents,omitempty"`
	SettleCents    int64  `json:"settlementCents,omitempty"`
	BidCents       int64  `json:"bidCents,omitempty"`
	AskCents       int64  `json:"askCents,omitempty"`
	// Exchange rules (engine/contracts/rules.go): the current daily limit above follows the
	// settlement price by LimitBps; trading hours; position limits.
	LimitBps       int64                    `json:"limitBps"`
	Hours          string                   `json:"hours"`
	PositionLimits contracts.PositionLimits `json:"positionLimits"`
	VolumeToday    int64                    `json:"volumeToday,omitempty"` // contracts since the last close
}

func statusName(st book.Status) string {
	if st == book.Halted {
		return "halted"
	}
	return "open"
}

func (s *Server) instruments(w http.ResponseWriter, _ *http.Request) {
	var out []Instrument
	for _, sh := range s.Router.Shards {
		var part []Instrument
		err := sh.Read(func(e *book.Engine) {
			for _, sym := range e.Symbols() {
				c, err := contracts.ParseSymbol(sym)
				if err != nil {
					continue
				}
				p := c.Product
				b := e.Book(sym)
				in := Instrument{Symbol: sym, Product: p.Code, Name: p.Name, Group: string(p.Group), Size: p.Size, Unit: p.Unit,
					TickCents: p.TickCents, LimitCents: p.LimitCents, Match: "fifo", Settlement: p.SettleLabel, Status: statusName(b.Status()),
					LimitBps: p.LimitBps(), Hours: p.Hours().String(), PositionLimits: p.Limits()}
				if l := b.Spec().PriceLimit; l > 0 {
					in.LimitCents = p.ToCents(l)
				}
				in.VolumeToday, _ = b.SessionVolume()
				if p.Algo == book.ProRata {
					in.Match = "pro-rata"
				}
				if !c.IsSpot() {
					in.Month = c.Month.Format("2006-01")
					in.LastTradingDay = c.LastDay.Format("2006-01-02")
				}
				if v, ok := b.Last(); ok {
					in.LastCents = p.ToCents(v)
				}
				if v, ok := b.Settlement(); ok {
					in.SettleCents = p.ToCents(v)
				}
				bids, asks := b.Depth(1)
				if len(bids) > 0 {
					in.BidCents = p.ToCents(bids[0].Price)
				}
				if len(asks) > 0 {
					in.AskCents = p.ToCents(asks[0].Price)
				}
				part = append(part, in)
			}
		})
		if err != nil {
			fail(w, http.StatusServiceUnavailable, "engine unavailable")
			return
		}
		out = append(out, part...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	writeJSON(w, http.StatusOK, out, "")
}

// DepthLevel is one price level.
type DepthLevel struct {
	PriceCents int64 `json:"priceCents"`
	Qty        int64 `json:"qty"`
	Orders     int   `json:"orders"`
}

// Depth is a book snapshot.
type Depth struct {
	Symbol      string       `json:"symbol"`
	Status      string       `json:"status"`
	Seq         uint64       `json:"seq"`
	LastCents   int64        `json:"lastCents,omitempty"`
	SettleCents int64        `json:"settlementCents,omitempty"`
	Bids        []DepthLevel `json:"bids"`
	Asks        []DepthLevel `json:"asks"`
}

func (s *Server) depth(w http.ResponseWriter, r *http.Request) {
	sym := r.PathValue("symbol")
	sh, c, ok := s.lookup(w, sym)
	if !ok {
		return
	}
	n := 10
	if q := r.URL.Query().Get("depth"); q != "" {
		v, err := strconv.Atoi(q)
		if err != nil || v < 1 || v > 100 {
			fail(w, http.StatusBadRequest, "depth must be an integer from 1 to 100")
			return
		}
		n = v
	}
	p := c.Product
	conv := func(ls []book.Level) []DepthLevel {
		out := make([]DepthLevel, 0, len(ls))
		for _, l := range ls {
			out = append(out, DepthLevel{PriceCents: p.ToCents(l.Price), Qty: l.Qty, Orders: l.Orders})
		}
		return out
	}
	var d Depth
	err := sh.Read(func(e *book.Engine) {
		b := e.Book(sym)
		bids, asks := b.Depth(n)
		d = Depth{Symbol: sym, Status: statusName(b.Status()), Seq: e.Seq(), Bids: conv(bids), Asks: conv(asks)}
		if v, ok := b.Last(); ok {
			d.LastCents = p.ToCents(v)
		}
		if v, ok := b.Settlement(); ok {
			d.SettleCents = p.ToCents(v)
		}
	})
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	writeJSON(w, http.StatusOK, d, "")
}

// marketClosed answers 422 and reports true when c cannot take orders now.
func (s *Server) marketClosed(w http.ResponseWriter, c contracts.Contract) bool {
	if !s.TradingHours {
		return false
	}
	if ok, why := c.TradingStatus(s.now()); !ok {
		riskReject(w, c.Symbol, errors.New(why))
		return true
	}
	return false
}

func (s *Server) lookup(w http.ResponseWriter, sym string) (*shard.Shard, contracts.Contract, bool) {
	c, err := contracts.ParseSymbol(sym)
	if err != nil {
		fail(w, http.StatusNotFound, "unknown instrument")
		return nil, c, false
	}
	sh, err := s.Router.For(sym)
	if err != nil {
		fail(w, http.StatusNotFound, "unknown instrument")
		return nil, c, false
	}
	return sh, c, true
}
