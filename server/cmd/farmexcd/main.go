// Command farmexcd is the FarmExc exchange server: REST gateway in front of the sharded matching
// engine. It runs in simulation mode only (ARCHITECTURE.md D1).
//
// Environment:
//
//	FARMEXC_MODE        must be "simulation" (default); anything else refuses to start
//	FARMEXC_LISTEN      listen address (default ":8080")
//	FARMEXC_DATA        journal directory (default "/var/lib/farmexc/journal")
//	FARMEXC_SHARDS      engine shards (default 2; fixed for a data directory)
//	FARMEXC_JWT_SECRET  token signing secret, at least 32 bytes (required)
//	FARMEXC_HORIZON     months of futures to list (default 12)
//	FARMEXC_SESSION_CLOSE daily close, HH:MM UTC (default 21:00): DAY orders expire, settlement
//	                    prices are set and futures are variation-settled
//	FARMEXC_DATABASE_URL PostgreSQL DSN of the ledger; if unset it is built from POSTGRES_HOST
//	                    (default "postgres"), POSTGRES_PORT (5432), POSTGRES_USER, POSTGRES_PASSWORD
//	                    and POSTGRES_DB, as written to /etc/farmexc/env by deploy/bootstrap.sh
//	FARMEXC_MARKET_MAKER "on" (default) or "off": the simulated market maker (mm-sim-* accounts)
//	                    that quotes every product and sends small simulated customer orders
//	FARMEXC_MM_INTERVAL market maker tick (default 5s)
//	FARMEXC_TRADING_HOURS "on" (default) or "off": refuse orders outside each product's trading
//	                    hours, on weekends and exchange holidays (engine/contracts/rules.go); "off"
//	                    for tests and rehearsals that trade at any time
//	FARMEXC_RATE_LIMITS "on" (default) or "off": per-address and per-account API rate limits
//	                    (api.DefaultLimits); "off" only for load tests
//	FARMEXC_PHONE_DEMO  "1": farmer sign-in codes are shown on screen while no SMS provider is
//	                    connected (simulation only); SMS and WhatsApp keys: docs/farmer-onboarding.md
//	FARMEXC_SANCTIONS   "live": download the UN, EU and OFAC sanctions lists daily for KYC screening
//	                    (free, no keys); "off" (default) screens against the last stored copy
//	GOGC, GOMEMLIMIT    Go runtime settings; default 300 and 1.5 GiB (see tuneGC)
//
// `farmexcd admin-token [name]` prints a 12-hour operator token for the /admin/ page instead of
// starting the server (needs only FARMEXC_JWT_SECRET).
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/agdata"
	"github.com/galmasada-lab/farmexc/server/internal/anchor"
	"github.com/galmasada-lab/farmexc/server/internal/api"
	"github.com/galmasada-lab/farmexc/server/internal/apikeys"
	"github.com/galmasada-lab/farmexc/server/internal/assistant"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/basis"
	"github.com/galmasada-lab/farmexc/server/internal/board"
	"github.com/galmasada-lab/farmexc/server/internal/consent"
	"github.com/galmasada-lab/farmexc/server/internal/credentials"
	"github.com/galmasada-lab/farmexc/server/internal/delivery"
	"github.com/galmasada-lab/farmexc/server/internal/efp"
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/fx"
	"github.com/galmasada-lab/farmexc/server/internal/inputs"
	"github.com/galmasada-lab/farmexc/server/internal/kyc"
	"github.com/galmasada-lab/farmexc/server/internal/land"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/liquidity"
	"github.com/galmasada-lab/farmexc/server/internal/logistics"
	"github.com/galmasada-lab/farmexc/server/internal/logistics/connect"
	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
	"github.com/galmasada-lab/farmexc/server/internal/marketmaker"
	"github.com/galmasada-lab/farmexc/server/internal/onboard"
	"github.com/galmasada-lab/farmexc/server/internal/posting"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/reports"
	"github.com/galmasada-lab/farmexc/server/internal/rescue"
	"github.com/galmasada-lab/farmexc/server/internal/risk"
	"github.com/galmasada-lab/farmexc/server/internal/sanctions"
	"github.com/galmasada-lab/farmexc/server/internal/session"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
	"github.com/galmasada-lab/farmexc/server/internal/suppliers"
	"github.com/galmasada-lab/farmexc/server/internal/surveillance"
	"github.com/galmasada-lab/farmexc/server/internal/tradedocs"
	"github.com/galmasada-lab/farmexc/server/internal/waitlist"
)

// InitialCashCents is the paper money each new account receives once ($1,000,000).
const InitialCashCents = 1_000_000_00

// Config is the server configuration.
type Config struct {
	Listen  string
	Data    string
	Shards  int
	Secret  []byte
	Horizon int
	DB      string
	Close   time.Duration // daily session close, offset from midnight UTC
	// NoRateLimits turns the API rate limits off (FARMEXC_RATE_LIMITS=off; load tests only).
	NoRateLimits bool
	// NoMarketMaker turns the simulated market maker off (FARMEXC_MARKET_MAKER=off).
	NoMarketMaker bool
	// NoTradingHours turns off the trading-hours gate (FARMEXC_TRADING_HOURS=off).
	NoTradingHours bool
	// MMInterval is the market maker's tick (default 5 s).
	MMInterval time.Duration
	// Escrow is the escrow provider layer (FARMEXC_ESCROW_*; default sandbox, ARCHITECTURE.md §6a).
	Escrow escrow.Config
	// Anchor is public blockchain anchoring of escrow audit chains and shipment passports
	// (FARMEXC_ANCHOR=opentimestamps; default off; free, package anchor).
	Anchor anchor.Config
	// Sanctions is daily download of the UN, EU and OFAC sanctions lists for screening
	// (FARMEXC_SANCTIONS=live; default off; free, package sanctions).
	Sanctions sanctions.Config
}

// LoadConfig reads the environment. It refuses any mode other than simulation.
func LoadConfig(getenv func(string) string) (Config, error) {
	c := Config{Listen: ":8080", Data: "/var/lib/farmexc/journal", Shards: 2, Horizon: 12}
	if m := getenv("FARMEXC_MODE"); m != "" && m != api.Mode {
		return c, fmt.Errorf("FARMEXC_MODE=%q: this build only runs in simulation mode (ARCHITECTURE.md D1)", m)
	}
	if v := getenv("FARMEXC_LISTEN"); v != "" {
		c.Listen = v
	}
	if v := getenv("FARMEXC_DATA"); v != "" {
		c.Data = v
	}
	for name, dst := range map[string]*int{"FARMEXC_SHARDS": &c.Shards, "FARMEXC_HORIZON": &c.Horizon} {
		if v := getenv(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 64 {
				return c, fmt.Errorf("%s must be an integer from 1 to 64", name)
			}
			*dst = n
		}
	}
	closeAt := "21:00"
	if v := getenv("FARMEXC_SESSION_CLOSE"); v != "" {
		closeAt = v
	}
	var err error
	if c.Close, err = session.ParseClose(closeAt); err != nil {
		return c, err
	}
	switch v := getenv("FARMEXC_RATE_LIMITS"); v {
	case "", "on":
	case "off":
		c.NoRateLimits = true
	default:
		return c, fmt.Errorf("FARMEXC_RATE_LIMITS=%q: must be on or off", v)
	}
	switch v := getenv("FARMEXC_MARKET_MAKER"); v {
	case "", "on":
	case "off":
		c.NoMarketMaker = true
	default:
		return c, fmt.Errorf("FARMEXC_MARKET_MAKER=%q: must be on or off", v)
	}
	switch v := getenv("FARMEXC_TRADING_HOURS"); v {
	case "", "on":
	case "off":
		c.NoTradingHours = true
	default:
		return c, fmt.Errorf("FARMEXC_TRADING_HOURS=%q: must be on or off", v)
	}
	c.MMInterval = 5 * time.Second
	if v := getenv("FARMEXC_MM_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 50*time.Millisecond || d > time.Hour {
			return c, errors.New("FARMEXC_MM_INTERVAL must be a duration from 50ms to 1h")
		}
		c.MMInterval = d
	}
	c.Secret = []byte(getenv("FARMEXC_JWT_SECRET"))
	if len(c.Secret) < 32 {
		return c, errors.New("FARMEXC_JWT_SECRET must be set to at least 32 characters")
	}
	c.DB = getenv("FARMEXC_DATABASE_URL")
	if c.DB == "" && getenv("POSTGRES_PASSWORD") != "" {
		host, port := getenv("POSTGRES_HOST"), getenv("POSTGRES_PORT")
		if host == "" {
			host = "postgres"
		}
		if port == "" {
			port = "5432"
		}
		user, db := getenv("POSTGRES_USER"), getenv("POSTGRES_DB")
		if user == "" {
			user = "farmexc"
		}
		if db == "" {
			db = "farmexc"
		}
		u := url.URL{Scheme: "postgres", User: url.UserPassword(user, getenv("POSTGRES_PASSWORD")),
			Host: net.JoinHostPort(host, port), Path: "/" + db, RawQuery: "sslmode=disable"}
		c.DB = u.String()
	}
	if c.DB == "" {
		return c, errors.New("FARMEXC_DATABASE_URL or POSTGRES_PASSWORD must be set (the ledger database)")
	}
	if c.Escrow, err = escrow.FromEnv(getenv); err != nil {
		return c, err
	}
	if c.Anchor, err = anchor.FromEnv(getenv); err != nil {
		return c, err
	}
	if c.Sanctions, err = sanctions.FromEnv(getenv); err != nil {
		return c, err
	}
	return c, nil
}

// accounts adapts the ledger (funding) and the risk engine (live figures) to the gateway.
type accounts struct {
	l    *ledger.Ledger
	risk *risk.Engine
}

func (a accounts) Open(ctx context.Context, account string) error {
	issued, err := a.l.Fund(ctx, account, InitialCashCents, "initial:"+account)
	if err == nil && issued {
		a.risk.Deposit(account, InitialCashCents)
	}
	return err
}

func (a accounts) Summary(_ context.Context, account string) (api.AccountSummary, error) {
	s := api.AccountSummary{Account: account, Currency: ledger.Currency}
	f, err := a.risk.Summary(account)
	if err != nil {
		return s, err
	}
	s.CashCents, s.SettlementCents, s.UnrealizedCents, s.EquityCents = f.Cash, f.Settlement, f.Unrealized, f.Equity
	s.MaintenanceCents, s.InitialCents, s.SpotReserveCents, s.AvailableCents = f.Maintenance, f.Initial, f.SpotReserve, f.Available
	s.PositionMaintenanceCents, s.MarginCall = f.PositionMaintenance, f.MarginCall
	for _, p := range a.risk.Positions(account) {
		s.Positions = append(s.Positions, api.PositionEntry{Symbol: p.Symbol, NetQty: p.NetQty, MarkCents: p.MarkCents, UnrealizedCents: p.UnrealizedCents})
	}
	return s, nil
}

func runSched(s *session.Scheduler, stop <-chan struct{}, log *slog.Logger) {
	s.Run(stop, func(err error) { log.Error("daily close failed; retrying in a minute", "err", err) })
}

// runLiquidator runs the default waterfall every 2 seconds (ARCHITECTURE.md §4).
func runLiquidator(rk *risk.Engine, r *shard.Router, l *ledger.Ledger, now func() time.Time, stop <-chan struct{}, log *slog.Logger) {
	q := &risk.Liquidator{Risk: rk, Router: r, Ledger: l, Now: now}
	q.Run(stop, 2*time.Second, func(acts []risk.Action, err error) {
		for _, a := range acts {
			log.Warn("liquidation", "account", a.Account, "cancelled", a.Cancelled, "closed", a.Closed, "remaining", a.Remaining, "coveredCents", a.Covered)
		}
		if err != nil {
			log.Error("liquidation pass failed", "err", err)
		}
	})
}

// runExpiry moves spot escrows the seller did not deliver by T+2 into dispute, every minute.
func runExpiry(dv *delivery.Service, stop <-chan struct{}, log *slog.Logger) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			n, err := dv.ExpireOverdue(ctx)
			cancel()
			if err != nil {
				log.Error("escrow expiry failed", "err", err)
			} else if n > 0 {
				log.Warn("escrows past the T+2 deadline moved to dispute", "count", n)
			}
		}
	}
}

// runWeatherAlerts checks open rescue lots against the forecast a minute after start, then every
// three hours (forecasts are cached for at least 30 minutes, so this stays far inside MET
// Norway's fair-use limits).
func runWeatherAlerts(rs *rescue.Service, ag *agdata.Service, stop <-chan struct{}, log *slog.Logger) {
	first := time.NewTimer(time.Minute)
	defer first.Stop()
	t := time.NewTicker(3 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-first.C:
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		n, err := rs.WeatherAlerts(ctx, ag.SignalsAt)
		cancel()
		if err != nil {
			log.Error("weather alerts failed", "err", err)
		} else if n > 0 {
			log.Info("weather alerts sent", "count", n)
		}
	}
}

// preload rebuilds the in-memory trade tape and candles from the ledger's persisted trades.
func preload(ctx context.Context, l *ledger.Ledger, hub *marketdata.Hub, r *shard.Router) error {
	rows, err := l.RecentTrades(ctx, 0, marketdata.TapeLen)
	if err != nil {
		return err
	}
	tapes := map[string][]marketdata.Trade{}
	for _, t := range rows {
		tapes[t.Symbol] = append(tapes[t.Symbol], marketdata.Trade{ID: t.TradeID, TimeMs: t.TSNanos / 1e6, PriceCents: t.PriceCents, Qty: t.Qty, Aggressor: t.Aggressor})
	}
	bars := map[string]map[string][]marketdata.Candle{}
	for iv, width := range marketdata.Intervals {
		bs, err := l.Candles(ctx, width, marketdata.CandleLen+1)
		if err != nil {
			return err
		}
		for _, b := range bs {
			if bars[b.Symbol] == nil {
				bars[b.Symbol] = map[string][]marketdata.Candle{}
			}
			bars[b.Symbol][iv] = append(bars[b.Symbol][iv], marketdata.Candle{Time: b.Time, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume, Trades: b.Trades})
		}
	}
	for sym, tape := range tapes {
		if _, err := r.For(sym); err != nil {
			continue // delisted (expired) contract
		}
		if err := hub.Preload(sym, tape, bars[sym]); err != nil {
			return err
		}
	}
	return nil
}

// Build opens the ledger and the engine, posts any trades the ledger missed, restores the trade
// tape and candles, and returns the HTTP server and a close function.
func Build(c Config, now func() time.Time, log *slog.Logger) (*http.Server, func() error, error) {
	if now == nil {
		now = time.Now
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	fees := ledger.DefaultFees // one schedule for the ledger, the risk engine and the public fee page
	l, err := ledger.Open(ctx, c.DB, fees)
	if err != nil {
		return nil, nil, fmt.Errorf("ledger: %w", err)
	}
	hub := marketdata.NewHub(c.Shards)
	poster := posting.New(l, c.Shards)
	rk := risk.New(fees)
	alerts := &surveillance.Store{DB: l.DB, Now: now, Log: log}
	alerts.Start()
	detector := surveillance.New(surveillance.Config{}, alerts.Raise)
	screener := &sanctions.Service{DB: l.DB, Config: c.Sanctions, Now: now, Log: log}
	rk.Now = now
	rk.OnLargeTrader = func(lt risk.LargeTrader) { alerts.Raise(surveillance.LargeTraderAlert(lt)) }
	profiles := &kyc.Service{DB: l.DB, Now: now, OnOwners: detector.SetOwners, Screener: screener}
	rescueSvc := rescue.NewService(l.DB, now)
	rescueSvc.Fees = &c.Escrow.Fees                   // one fee engine for escrowed deals and rescue sales
	if err := rescueSvc.Init(ctx, true); err != nil { // simulated demo destinations (D1)
		alerts.Close()
		l.Close()
		return nil, nil, fmt.Errorf("rescue: %w", err)
	}
	// Logistics partner connectors: off unless FARMEXC_PARTNERS=live and keys are set (DEPLOYMENT.md
	// Part C). They only read prices and events; bookings stay simulated (D1).
	if lanes := connect.Build(connect.FromEnv(os.Getenv), nil, now).Lanes(); len(lanes) > 0 {
		if t, ok := rescueSvc.Rates.(*logistics.Tables); ok {
			t.Live = lanes
			log.Info("live logistics partner rates on", "sources", len(lanes))
		}
	}
	if owners, err := profiles.Owners(ctx); err != nil {
		alerts.Close()
		l.Close()
		return nil, nil, fmt.Errorf("participant profiles: %w", err)
	} else {
		detector.SetOwners(owners)
	}
	// Liquidity dashboard and the order-book opening rule (BACKLOG G6, D11).
	flows := liquidity.NewTracker(now)
	liq := liquidity.NewService(l.DB, flows, now)
	if err := liq.Init(ctx); err != nil {
		alerts.Close()
		l.Close()
		return nil, nil, fmt.Errorf("liquidity: %w", err)
	}
	// Escrow provider layer (§6a): sandbox by default, records and audit chain in the ledger DB.
	escrowStore := &escrow.PGStore{DB: l.DB}
	if err := escrowStore.Init(ctx); err != nil {
		alerts.Close()
		l.Close()
		return nil, nil, fmt.Errorf("escrow layer: %w", err)
	}
	escrowLayer := escrow.Build(c.Escrow, &escrow.Records{Store: escrowStore, Now: now, Log: log})
	log.Info("escrow layer", "provider", escrowLayer.Provider.Name(), "live", escrowLayer.Provider.Live(),
		"platformFeeBps", c.Escrow.Fees.Bps, "buyerSharePct", c.Escrow.Fees.BuyerSharePct, "providerFeeBps", c.Escrow.Fees.Provider.Bps, "webhooks", len(c.Escrow.WebhookSecret) > 0)
	// Public proofs: escrow audit-chain heads and shipment passports, anchored in Bitcoin through
	// the free OpenTimestamps calendars when FARMEXC_ANCHOR=opentimestamps.
	anchors := &anchor.Service{DB: l.DB, Now: now, Log: log, Sources: []anchor.Source{
		func(ctx context.Context) ([]anchor.Leaf, error) {
			heads, err := escrowStore.Heads(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]anchor.Leaf, 0, len(heads))
			for id, h := range heads {
				out = append(out, anchor.Leaf{Kind: anchor.KindEscrow, Ref: id, Digest: h})
			}
			return out, nil
		},
		rescueSvc.PassportLeaves,
	}}
	if err := anchors.Init(ctx); err != nil {
		alerts.Close()
		l.Close()
		return nil, nil, fmt.Errorf("anchor: %w", err)
	}
	// Official market data (FAO, WFP, World Bank, EU, USDA, Agmarknet): kept in ref_observations.
	mi := marketintel.New(marketintel.FromEnv(os.Getenv), l.DB, nil, now, log)
	if err := mi.Init(ctx); err != nil {
		alerts.Close()
		l.Close()
		return nil, nil, fmt.Errorf("marketintel: %w", err)
	}
	rescueSvc.Reference = mi // FAOSTAT history and demand markets for the No Harvest Wasted market check
	// Easy farmer onboarding: phone sign-in, the ladder to verified seller, the assistant.
	farmerCfg := onboard.FromEnv(os.Getenv)
	keyMAC := hmac.New(sha256.New, c.Secret)
	keyMAC.Write([]byte("farmexc-onboard-v1"))
	farmers := &onboard.Service{DB: l.DB, Now: now, Key: keyMAC.Sum(nil), Sender: farmerCfg.Sender(nil), Demo: farmerCfg.Demo,
		Identity: func(ctx context.Context, account string) (bool, error) {
			p, err := profiles.Get(ctx, account)
			return p.Status == kyc.Approved, err
		},
		Prices: mi, Log: log}
	if err := farmers.Init(ctx); err != nil {
		alerts.Close()
		l.Close()
		return nil, nil, fmt.Errorf("onboard: %w", err)
	}
	if c.Anchor.On {
		anchors.Stamper, anchors.Calendars = &anchor.Calendars{URLs: c.Anchor.Calendars}, c.Anchor.Calendars
	}
	log.Info("public proofs", "anchoring", c.Anchor.On, "every", c.Anchor.Every.String(), "calendars", len(c.Anchor.Calendars))
	onCommit := func(id int, e *book.Engine, applied []shard.Applied) {
		flows.OnCommit(id, e, applied)
		poster.OnCommit(id, e, applied)
		rk.OnCommit(id, e, applied)
		hub.OnCommit(id, e, applied)
		detector.OnCommit(id, e, applied)
	}
	// New listings open at the latest official world benchmark where one matches the product
	// (World Bank Pink Sheet, collected by marketintel); otherwise at the simulated reference.
	official, err := refdata.Official(ctx, l.DB)
	if err != nil {
		log.Warn("official opening references unavailable; using simulated values", "err", err)
	}
	for _, ref := range official {
		log.Info("opening reference", "product", ref.Product, "cents", ref.Cents, "item", ref.Item, "period", ref.Period, "outOfRange", ref.OutOfRange)
	}
	r, err := shard.Open(c.Data, c.Shards, contracts.All(now(), c.Horizon), refdata.OpeningWith(official), shard.Options{Now: now, OnCommit: onCommit})
	if err != nil {
		alerts.Close()
		l.Close()
		return nil, nil, err
	}
	hub.SetRouter(r)
	fail := func(err error) (*http.Server, func() error, error) {
		r.Close()
		poster.Close(0)
		alerts.Close()
		l.Close()
		return nil, nil, err
	}
	n, err := posting.CatchUp(ctx, l, r)
	if err != nil {
		return fail(err)
	}
	if n > 0 {
		log.Info("ledger caught up from the engine journal", "trades", n)
	}
	if err := rk.Load(ctx, l, r); err != nil {
		return fail(fmt.Errorf("risk engine: %w", err))
	}
	if err := risk.EnsureFund(ctx, l); err != nil {
		return fail(fmt.Errorf("default fund: %w", err))
	}
	poster.Start()
	if err := preload(ctx, l, hub, r); err != nil {
		return fail(fmt.Errorf("restoring trade history: %w", err))
	}
	if rep, err := l.Reconcile(ctx); err != nil {
		return fail(err)
	} else if !rep.OK() {
		log.Error("ledger reconciliation", "report", rep.String())
	} else {
		log.Info("ledger reconciled", "entries", rep.Entries, "trades", rep.Trades)
	}
	sched := &session.Scheduler{Router: r, Dir: c.Data, Close: c.Close, Now: now}
	if ran, err := sched.CatchUp(); err != nil {
		return fail(fmt.Errorf("session close: %w", err))
	} else if ran {
		log.Info("ran the daily close missed while stopped", "close", sched.Last(now()))
	}
	signer, err := auth.NewSigner(c.Secret, 12*time.Hour, now)
	if err != nil {
		return fail(err)
	}
	dv := &delivery.Service{L: l, Now: now, OnMoney: func(m delivery.Movement) {
		rk.ApplyDelivery(m.Buyer, m.Seller, m.Symbol, m.Qty, m.PriceCents, m.NotionalCents, m.Released)
		rk.Deposit(m.Buyer, m.FeeRefundCents-m.AdjustmentCents) // fee back to the side not at fault; grade/location adjustment
		rk.Deposit(m.Seller, m.AdjustmentCents)
	}}
	var mm *marketmaker.Bot
	if !c.NoMarketMaker {
		for _, acct := range []string{marketmaker.Maker, marketmaker.Flow} {
			if issued, err := l.Fund(ctx, acct, marketmaker.FundingCents, "initial:"+acct); err != nil {
				return fail(fmt.Errorf("market maker funding: %w", err))
			} else if issued {
				rk.Deposit(acct, marketmaker.FundingCents)
			}
		}
		mm = marketmaker.New(marketmaker.RouterExchange{Router: r, Horizon: c.Horizon, TradingHours: !c.NoTradingHours}, marketmaker.RiskLedger{Risk: rk}, uint64(now().UnixNano()))
		mm.Now, mm.Log, mm.File = now, log, filepath.Join(c.Data, "marketmaker.json")
		if c.MMInterval <= 0 {
			c.MMInterval = 5 * time.Second
		}
		if err := mm.Load(); err != nil {
			return fail(err)
		}
	}
	stopSched := make(chan struct{})
	var bg sync.WaitGroup
	if mm != nil {
		bg.Add(1)
		go func() { defer bg.Done(); mm.Run(stopSched, c.MMInterval) }()
	}
	bg.Add(5)
	go func() { defer bg.Done(); anchors.Run(stopSched, c.Anchor.Every) }()
	// Sanctions lists: loaded from the database now, downloaded daily when FARMEXC_SANCTIONS=live.
	bg.Add(1)
	go func() { defer bg.Done(); screener.Run(stopSched) }()
	go func() {
		defer bg.Done()
		liq.Run(stopSched, time.Hour, func(err error) { log.Error("liquidity evaluation failed", "err", err) })
	}()
	go func() { defer bg.Done(); runSched(sched, stopSched, log) }()
	go func() { defer bg.Done(); runLiquidator(rk, r, l, now, stopSched, log) }()
	go func() { defer bg.Done(); runExpiry(dv, stopSched, log) }()

	ready := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := l.Ping(ctx); err != nil {
			return err
		}
		return poster.Err()
	}
	limits := api.DefaultLimits()
	if c.NoRateLimits {
		limits = nil
	}
	ag := agdata.New(agdata.FromEnv(os.Getenv), nil, now)
	farmers.Weather = ag
	// The farmer chat's language-model assistant: off until FARMEXC_ANTHROPIC_KEY is set, with a
	// daily spend cap and per-farmer limit; every answer's tokens and cost are logged.
	helper := assistant.New(assistant.FromEnv(os.Getenv), l.DB, mi, ag, now, log)
	if err := helper.Init(ctx); err != nil {
		alerts.Close()
		l.Close()
		return nil, nil, fmt.Errorf("assistant: %w", err)
	}
	if helper.Enabled() {
		farmers.Assistant = helper
	}
	log.Info("farmer assistant", "on", helper.Enabled(), "model", helper.Cfg.Model, "dailyCapUsd", float64(helper.Cfg.DailyNanoUSD)/1e9)
	if ag.Live() {
		// Frost, heat and heavy-rain alerts to farmers with open No Harvest Wasted lots.
		bg.Add(1)
		go func() { defer bg.Done(); runWeatherAlerts(rescueSvc, ag, stopSched, log) }()
	}
	if mi.Live() {
		bg.Add(1)
		go func() { defer bg.Done(); mi.Run(stopSched) }()
	}
	// Daily exchange rates (ECB + open.er-api.com) so prices show in each reader's currency.
	rates := fx.New(fx.FromEnv(os.Getenv), l.DB, nil, now, log)
	if err := rates.Init(ctx); err != nil {
		alerts.Close()
		l.Close()
		return nil, nil, fmt.Errorf("fx: %w", err)
	}
	// Offer and request board: any product, now or before harvest, deal card and negotiation.
	offers := &board.Service{DB: l.DB, Escrow: escrowLayer.Provider, Now: now, Log: log}
	if err := offers.Init(ctx); err != nil {
		alerts.Close()
		l.Close()
		return nil, nil, fmt.Errorf("board: %w", err)
	}
	if rates.Cfg.Live {
		bg.Add(1)
		go func() { defer bg.Done(); rates.Run(stopSched) }()
	}
	efps := &efp.Store{DB: l.DB, Now: now}
	if err := efps.Init(ctx); err != nil {
		return fail(fmt.Errorf("efp: %w", err))
	}
	// Land desk: land for sale or lease and farm partnerships (package land).
	landDesk := &land.Service{DB: l.DB, Now: now, TypeOf: func(ctx context.Context, account string) string {
		p, err := profiles.Get(ctx, account)
		if err != nil {
			return ""
		}
		return p.AccountType
	}}
	if err := landDesk.Init(ctx); err != nil {
		return fail(fmt.Errorf("land: %w", err))
	}
	// Farm inputs, input vouchers and input credit (package inputs).
	inputDesk := &inputs.Service{DB: l.DB, Board: offers, Now: now}
	if err := inputDesk.Init(ctx); err != nil {
		return fail(fmt.Errorf("inputs: %w", err))
	}
	// API keys for buyers' and traders' own systems (package apikeys).
	keys := &apikeys.Store{DB: l.DB, Now: now}
	if err := keys.Init(ctx); err != nil {
		return fail(fmt.Errorf("apikeys: %w", err))
	}
	gw := &api.Server{Router: r, Signer: signer, Hub: hub, Ready: ready, Accounts: accounts{l, rk}, Risk: rk, Delivery: dv, Escrow: escrowLayer,
		Fills: l, Profiles: profiles, Alerts: alerts, Rescue: rescueSvc, Anchor: anchors, Liquidity: liq, Waitlist: &waitlist.Store{DB: l.DB, Now: now},
		Reports:  &reports.Service{DB: l.DB, Now: now},
		Consents: &consent.Store{DB: l.DB, Now: now}, Fees: &fees, Log: log,
		Credentials: &credentials.Store{DB: l.DB, Now: now}, Limits: limits, Now: now, TradingHours: !c.NoTradingHours, EFP: efps, Basis: &basis.Service{DB: l.DB, FX: rates, Now: now},
		// Free outside data (weather, crop risk, field mapping): off unless FARMEXC_OPEN_DATA=live.
		AgData: ag, MarketIntel: mi, Farmers: farmers, Assistant: helper, FarmerChannels: farmerCfg, FX: rates, Board: offers,
		// Trade documents gate deal-escrow release (package tradedocs).
		TradeDocs: &tradedocs.Service{DB: l.DB, Deals: escrowLayer.Provider, Now: now}, Sanctions: screener,
		Suppliers: &suppliers.Service{DB: l.DB, Screenings: screener, Farmers: farmers}, Land: landDesk, Inputs: inputDesk, APIKeys: keys}
	if mm != nil {
		gw.MarketMaker = mm
	}
	srv := &http.Server{
		Addr:              c.Listen,
		Handler:           gw.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	closeAll := func() error {
		close(stopSched)
		bg.Wait()        // no close or liquidation is half-way when the shards stop
		err := r.Close() // final commits are queued for posting before this returns
		if perr := poster.Close(10 * time.Second); perr != nil {
			log.Warn("ledger posting incomplete at shutdown; it is replayed from the journal on next start", "err", perr)
		}
		alerts.Close() // after the shards: every alert they raised is written
		l.Close()
		return err
	}
	return srv, closeAll, nil
}

// Garbage-collector defaults: the live heap is small (tens of MB) next to the 2 GB memory budget
// (ARCHITECTURE.md §2), so collecting less often saves about 15% of the server's CPU per order;
// the soft memory limit makes the collector work harder long before that budget is reached.
const (
	defaultGCPercent   = 300
	defaultMemoryLimit = 1536 << 20 // 1.5 GiB
)

// tuneGC applies the defaults unless GOGC or GOMEMLIMIT is set in the environment.
func tuneGC(getenv func(string) string) (gcPercent int, memLimit int64) {
	gcPercent, memLimit = -2, -1 // unchanged
	if getenv("GOGC") == "" {
		gcPercent = defaultGCPercent
		debug.SetGCPercent(gcPercent)
	}
	if getenv("GOMEMLIMIT") == "" {
		memLimit = defaultMemoryLimit
		debug.SetMemoryLimit(memLimit)
	}
	return gcPercent, memLimit
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "admin-token" {
		if err := adminToken(os.Args[2:], os.Getenv, time.Now, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "farmexcd admin-token:", err)
			os.Exit(2)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "whatsapp-check" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		ok := onboard.CheckWhatsApp(ctx, onboard.FromEnv(os.Getenv), nil, "", os.Stdout)
		cancel()
		if !ok {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "assistant-check" {
		// One tiny call to the language model, to prove the key and the model work.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		ok := assistant.New(assistant.FromEnv(os.Getenv), nil, nil, nil, time.Now, nil).Check(ctx, os.Stdout)
		cancel()
		if !ok {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "agdata-check" {
		// One weather and one field call for a farm near Nairobi, to prove the outside data works.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		ok := agdata.PrintCheck(ctx, os.Stdout, agdata.New(agdata.FromEnv(os.Getenv), nil, time.Now))
		cancel()
		if !ok {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "marketintel-sync" {
		// Fetch every official data source that is on now (or only the one named), store it and
		// print the result; farmexc-set-keys runs it after keys change. Exit 1 if any failed.
		if err := marketIntelSync(os.Args[2:], os.Getenv, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "farmexcd marketintel-sync:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "marketintel-crosscheck" {
		// Compare each product's price across sources (and the aggregator, with FARMEXC_AWP_KEY).
		if err := marketIntelCrossCheck(os.Args[2:], os.Getenv, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "farmexcd marketintel-crosscheck:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "partners-check" {
		// One read call per logistics partner connector that is on (farmexc-set-keys runs it).
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		ok := connect.PrintChecks(os.Stdout, connect.Build(connect.FromEnv(os.Getenv), nil, time.Now).Check(ctx, time.Now()))
		cancel()
		if !ok {
			os.Exit(1)
		}
		return
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	tuneGC(os.Getenv)
	cfg, err := LoadConfig(os.Getenv)
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(2)
	}
	srv, closeEngine, err := Build(cfg, nil, log)
	if err != nil {
		log.Error("engine start", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Info("farmexcd listening", "addr", cfg.Listen, "mode", api.Mode, "shards", cfg.Shards)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("listen", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	if err := closeEngine(); err != nil {
		log.Error("engine checkpoint on shutdown", "err", err)
		os.Exit(1)
	}
	log.Info("farmexcd stopped cleanly")
}
