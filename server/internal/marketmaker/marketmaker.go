// Package marketmaker is the simulated market maker (ARCHITECTURE.md D1, PROGRESS Phase 4): it
// keeps two-sided quotes on every product's spot book and front futures months, so the public
// markets are never empty, and sends small simulated customer orders so prices, the tape and the
// charts move. Its accounts are named mm-sim-* (labelled simulated everywhere; surveillance's
// order rules exempt them). Volatility follows the season of each product group (a grain weather
// market in the northern summer, fertiliser demand in spring, and so on).
//
// All prices are integer ticks and quantities integer lots (D3). The bot never trades for a real
// participant and holds paper money only. The operator controls it on /admin/ (Settings).
package marketmaker

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
)

// Accounts used by the bot. Both carry the reserved mm-sim- prefix.
const (
	Maker = "mm-sim-maker" // resting two-sided quotes
	Flow  = "mm-sim-flow"  // small simulated customer orders that trade against the book
)

// FundingCents is the paper money each bot account receives once ($100,000,000).
const FundingCents = 100_000_000_00

// Settings are the operator's controls. Persisted next to the journal so a restart keeps them.
type Settings struct {
	Enabled   bool     `json:"enabled"`
	Flow      bool     `json:"flow"`      // send simulated customer orders
	SpreadBps int64    `json:"spreadBps"` // quoted spread, best bid to best ask, in basis points of fair value
	Levels    int      `json:"levels"`    // price levels per side
	SizeLots  int64    `json:"sizeLots"`  // lots at the best level; deeper levels add this much each
	VolPct    int64    `json:"volPct"`    // volatility multiplier, percent of the seasonal default
	MaxPos    int64    `json:"maxPosLots"`
	Paused    []string `json:"paused"` // product codes not quoted
}

// DefaultSettings are used until the operator changes them.
func DefaultSettings() Settings {
	return Settings{Enabled: true, Flow: true, SpreadBps: 40, Levels: 3, SizeLots: 5, VolPct: 100, MaxPos: 200}
}

// Validate checks the operator's input.
func (s Settings) Validate() error {
	switch {
	case s.SpreadBps < 2 || s.SpreadBps > 2000:
		return errors.New("spreadBps must be 2-2000")
	case s.Levels < 1 || s.Levels > 5:
		return errors.New("levels must be 1-5")
	case s.SizeLots < 1 || s.SizeLots > 100:
		return errors.New("sizeLots must be 1-100")
	case s.VolPct < 0 || s.VolPct > 500:
		return errors.New("volPct must be 0-500")
	case s.MaxPos < 1 || s.MaxPos > 10_000:
		return errors.New("maxPosLots must be 1-10000")
	}
	for _, p := range s.Paused {
		if _, ok := contracts.Lookup(p); !ok {
			return fmt.Errorf("unknown product %q", p)
		}
	}
	return nil
}

// Quote is what the engine says about one book.
type Quote struct {
	Status     book.Status
	Settlement int64 // ticks; 0 if none
	Last       int64 // ticks; 0 if no trade yet
	BestBid    int64 // ticks; 0 if none
	BestAsk    int64 // ticks; 0 if none
}

// Exchange is the engine as the bot sees it.
type Exchange interface {
	// Contracts lists the listed contracts at now.
	Contracts(now time.Time) []contracts.Contract
	Quote(symbol string) (Quote, bool)
	Submit(cmd book.Command) ([]book.Event, error)
}

// Book of the bot's own state, from the risk engine.
type Ledger interface {
	OpenOrders(account string) []OpenOrder
	Position(account, symbol string) int64
}

// OpenOrder is one of the bot's resting orders.
type OpenOrder struct {
	Symbol string
	ID     uint64
	Side   book.Side
}

// SeasonalVolPct is the volatility of each product group by calendar month, percent of normal.
var SeasonalVolPct = map[contracts.Group][12]int64{
	// Northern-hemisphere weather market for grains and oilseeds; harvest pressure in autumn.
	contracts.Grains: {80, 80, 90, 100, 120, 150, 160, 140, 110, 100, 90, 80},
	// Brazil coffee frost risk (Jun–Aug), West African cocoa main crop (Oct–Mar), sugar crush.
	contracts.Softs: {110, 110, 100, 100, 100, 120, 130, 120, 100, 110, 110, 110},
	// Grilling season demand and winter holiday demand for meat; spring flush for milk.
	contracts.Livestock: {110, 90, 100, 110, 120, 110, 100, 90, 90, 100, 110, 120},
	// Fertiliser before spring planting; freight and reefer demand ahead of the holidays.
	contracts.Inputs: {110, 130, 140, 130, 100, 90, 90, 90, 100, 110, 120, 120},
}

// baseStepBps is the standard deviation-like size of one fair-value step at 100% volatility.
const baseStepBps = 8

// Bot quotes and trades in simulation.
type Bot struct {
	Exchange Exchange
	Ledger   Ledger
	Now      func() time.Time
	Log      *slog.Logger
	// File keeps the operator's settings across restarts ("" = memory only).
	File string
	// PerTick is how many books are re-quoted on each tick (round robin).
	PerTick int

	mu       sync.Mutex
	settings Settings
	rng      *rand.Rand
	fair     map[string]int64 // ticks
	next     int
	trades   int64
	lastTick time.Time
}

// New makes a bot with the given random seed (tests use fixed seeds).
func New(ex Exchange, l Ledger, seed uint64) *Bot {
	return &Bot{Exchange: ex, Ledger: l, Now: time.Now, PerTick: 6, settings: DefaultSettings(),
		rng: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), fair: map[string]int64{}}
}

func (b *Bot) logger() *slog.Logger {
	if b.Log != nil {
		return b.Log
	}
	return slog.Default()
}

// Load restores persisted settings. The bot's resting orders survive restarts in the journal and
// are read back from the risk engine on every requote, so none is left behind.
func (b *Bot) Load() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.File != "" {
		raw, err := os.ReadFile(b.File)
		switch {
		case err == nil:
			var s Settings
			if err := json.Unmarshal(raw, &s); err != nil {
				return fmt.Errorf("market maker settings %s: %w", b.File, err)
			}
			if err := s.Validate(); err != nil {
				return fmt.Errorf("market maker settings %s: %w", b.File, err)
			}
			b.settings = s
		case !errors.Is(err, os.ErrNotExist):
			return err
		}
	}
	return nil
}

// own lists the maker's resting orders per symbol (the risk engine is updated before Submit
// returns, so this is always current).
func (b *Bot) own() map[string][]OpenOrder {
	out := map[string][]OpenOrder{}
	for _, o := range b.Ledger.OpenOrders(Maker) {
		out[o.Symbol] = append(out[o.Symbol], o)
	}
	return out
}

// Settings returns the current settings.
func (b *Bot) Settings() Settings {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.settings
	s.Paused = append([]string(nil), s.Paused...)
	return s
}

// Update replaces the settings (validated, persisted, logged).
func (b *Bot) Update(s Settings, operator string) error {
	if err := s.Validate(); err != nil {
		return err
	}
	sort.Strings(s.Paused)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.File != "" {
		raw, _ := json.MarshalIndent(s, "", "  ")
		tmp := b.File + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o640); err != nil {
			return err
		}
		if err := os.Rename(tmp, b.File); err != nil {
			return err
		}
		_ = syncDir(filepath.Dir(b.File))
	}
	b.settings = s
	b.logger().Warn("operator changed the simulated market maker", "operator", operator, "enabled", s.Enabled,
		"flow", s.Flow, "spreadBps", s.SpreadBps, "levels", s.Levels, "sizeLots", s.SizeLots, "volPct", s.VolPct,
		"maxPosLots", s.MaxPos, "paused", s.Paused)
	return nil
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// BookStatus is one quoted book on the operator desk.
type BookStatus struct {
	Symbol    string `json:"symbol"`
	Product   string `json:"product"`
	Quoting   bool   `json:"quoting"`
	FairCents int64  `json:"fairCents"`
	Orders    int    `json:"orders"`
	PosLots   int64  `json:"positionLots"`
}

// Status is the bot's state for the operator.
type Status struct {
	Settings   Settings     `json:"settings"`
	Accounts   []string     `json:"accounts"`
	FlowTrades int64        `json:"flowTrades"` // simulated customer trades since start
	LastTick   string       `json:"lastTick,omitempty"`
	Books      []BookStatus `json:"books"`
}

// Status reports what the bot is doing.
func (b *Bot) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := Status{Settings: b.settings, Accounts: []string{Maker, Flow}, FlowTrades: b.trades}
	st.Settings.Paused = append([]string(nil), b.settings.Paused...)
	if !b.lastTick.IsZero() {
		st.LastTick = b.lastTick.UTC().Format(time.RFC3339)
	}
	own := b.own()
	for _, c := range b.active(b.Now()) {
		st.Books = append(st.Books, BookStatus{Symbol: c.Symbol, Product: c.Product.Code,
			Quoting:   b.settings.Enabled && !b.paused(c.Product.Code) && len(own[c.Symbol]) > 0,
			FairCents: c.Product.ToCents(b.fair[c.Symbol]), Orders: len(own[c.Symbol]),
			PosLots: b.Ledger.Position(Maker, c.Symbol)})
	}
	return st
}

func (b *Bot) paused(code string) bool {
	for _, p := range b.settings.Paused {
		if p == code {
			return true
		}
	}
	return false
}

// active lists the books the bot quotes: each product's spot book and its two nearest futures
// months that are still trading.
func (b *Bot) active(now time.Time) []contracts.Contract {
	var out []contracts.Contract
	per := map[string]int{}
	today := now.UTC().Format("2006-01-02")
	cs := b.Exchange.Contracts(now)
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].Product.Code != cs[j].Product.Code {
			return cs[i].Product.Code < cs[j].Product.Code
		}
		if cs[i].IsSpot() != cs[j].IsSpot() {
			return cs[i].IsSpot()
		}
		return cs[i].Month.Before(cs[j].Month)
	})
	for _, c := range cs {
		if !c.IsSpot() {
			if c.LastDay.Format("2006-01-02") < today || per[c.Product.Code] >= 2 {
				continue
			}
			per[c.Product.Code]++
		}
		out = append(out, c)
	}
	return out
}

// Run ticks every interval until stop is closed.
func (b *Bot) Run(stop <-chan struct{}, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if err := b.Tick(); err != nil {
				b.logger().Error("simulated market maker", "err", err)
			}
		}
	}
}

// Tick re-quotes the next PerTick books and, with flow on, may send one simulated customer order.
func (b *Bot) Tick() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.Now()
	b.lastTick = now
	books := b.active(now)
	if len(books) == 0 {
		return nil
	}
	if !b.settings.Enabled {
		return b.withdrawAll()
	}
	var firstErr error
	n := b.PerTick
	if n <= 0 || n > len(books) {
		n = len(books)
	}
	for i := 0; i < n; i++ {
		c := books[(b.next+i)%len(books)]
		if err := b.requote(c, now); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	b.next = (b.next + n) % len(books)
	if b.settings.Flow && b.rng.IntN(100) < 60 {
		if err := b.flow(books[b.rng.IntN(len(books))]); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (b *Bot) withdrawAll() error {
	for _, o := range b.Ledger.OpenOrders(Maker) {
		if _, err := b.Exchange.Submit(book.Command{Kind: book.CmdCancel, Symbol: o.Symbol, Account: Maker, OrderID: o.ID}); err != nil {
			return err
		}
	}
	return nil
}

// step returns a random integer in [-sigma, sigma], triangular around 0 (sum of two uniforms).
func (b *Bot) step(sigma int64) int64 {
	if sigma <= 0 {
		return 0
	}
	return (b.rng.Int64N(2*sigma+1) - sigma + b.rng.Int64N(2*sigma+1) - sigma) / 2
}

// Fair-value move for one requote of c: seasonal volatility, pulled back towards settlement.
func (b *Bot) moveFair(c contracts.Contract, q Quote, now time.Time) int64 {
	anchor := q.Settlement
	if anchor == 0 {
		anchor = q.Last
	}
	f, ok := b.fair[c.Symbol]
	if !ok || f <= 0 {
		f = anchor
		if q.Last > 0 {
			f = q.Last
		}
	}
	if anchor <= 0 {
		return f
	}
	vol := SeasonalVolPct[c.Product.Group][now.UTC().Month()-1] * b.settings.VolPct / 100
	sigma := anchor * baseStepBps * vol / 100 / 10_000
	f += b.step(sigma) + (anchor-f)/20
	// Stay well inside the daily limit band, so the engine never rejects a quote for it.
	lim := c.Product.LimitTicks() * 3 / 4
	if lim > 0 {
		f = min(max(f, anchor-lim), anchor+lim)
	}
	f = max(f, 1)
	b.fair[c.Symbol] = f
	return f
}

func (b *Bot) requote(c contracts.Contract, now time.Time) error {
	q, ok := b.Exchange.Quote(c.Symbol)
	own := b.own()[c.Symbol]
	if !ok || q.Status != book.Open || b.paused(c.Product.Code) {
		for _, o := range own {
			if _, err := b.Exchange.Submit(book.Command{Kind: book.CmdCancel, Symbol: c.Symbol, Account: Maker, OrderID: o.ID}); err != nil {
				return err
			}
		}
		return nil
	}
	f := b.moveFair(c, q, now)
	half := max(1, f*b.settings.SpreadBps/20_000)
	gap := max(1, half/2)
	pos := b.Ledger.Position(Maker, c.Symbol)
	// Lean against inventory: a long maker quotes lower (sells more readily), a short one higher.
	skew := -min(max(pos*half/max(1, b.settings.MaxPos/4), -half), half)

	type want struct {
		side  book.Side
		price int64
		qty   int64
	}
	var wants []want
	for i := 0; i < b.settings.Levels; i++ {
		qty := b.settings.SizeLots * int64(i+1)
		if pos < b.settings.MaxPos {
			if p := f + skew - half - int64(i)*gap; p > 0 {
				wants = append(wants, want{book.Buy, p, qty})
			}
		}
		if pos > -b.settings.MaxPos {
			wants = append(wants, want{book.Sell, f + skew + half + int64(i)*gap, qty})
		}
	}
	// Reuse existing orders on the same side (amend keeps the journal small), cancel the rest.
	bySide := map[book.Side][]uint64{}
	for _, o := range own {
		bySide[o.Side] = append(bySide[o.Side], o.ID)
	}
	for _, ids := range bySide {
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	}
	for _, w := range wants {
		if ids := bySide[w.side]; len(ids) > 0 {
			bySide[w.side] = ids[1:]
			if _, err := b.Exchange.Submit(book.Command{Kind: book.CmdReplace, Symbol: c.Symbol, Account: Maker, OrderID: ids[0], Price: w.price, Qty: w.qty}); err != nil {
				return err
			}
			continue
		}
		if _, err := b.Exchange.Submit(book.Command{Kind: book.CmdNewOrder, Symbol: c.Symbol, Account: Maker,
			Side: w.side, Type: book.Limit, TIF: book.GTC, Price: w.price, Qty: w.qty}); err != nil {
			return err
		}
	}
	for _, ids := range bySide {
		for _, id := range ids {
			if _, err := b.Exchange.Submit(book.Command{Kind: book.CmdCancel, Symbol: c.Symbol, Account: Maker, OrderID: id}); err != nil {
				return err
			}
		}
	}
	return nil
}

// flow sends one small IOC order from the simulated customer account at the best opposite price.
// It prefers the side that shrinks its own position, so its inventory stays small.
func (b *Bot) flow(c contracts.Contract) error {
	if b.paused(c.Product.Code) {
		return nil
	}
	q, ok := b.Exchange.Quote(c.Symbol)
	if !ok || q.Status != book.Open || q.BestBid == 0 || q.BestAsk == 0 {
		return nil
	}
	pos := b.Ledger.Position(Flow, c.Symbol)
	buy := b.rng.IntN(2) == 0
	if pos > 0 && b.rng.IntN(100) < 70 {
		buy = false
	} else if pos < 0 && b.rng.IntN(100) < 70 {
		buy = true
	}
	cmd := book.Command{Kind: book.CmdNewOrder, Symbol: c.Symbol, Account: Flow, Type: book.Limit, TIF: book.IOC,
		Qty: 1 + b.rng.Int64N(3)}
	if buy {
		cmd.Side, cmd.Price = book.Buy, q.BestAsk
	} else {
		cmd.Side, cmd.Price = book.Sell, q.BestBid
	}
	ev, err := b.Exchange.Submit(cmd)
	if err != nil {
		return err
	}
	for _, e := range ev {
		if e.Type == book.EvTrade {
			b.trades++
		}
	}
	return nil
}
