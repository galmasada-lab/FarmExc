// Package surveillance watches the engine's committed events for market abuse
// (ARCHITECTURE.md §8) and raises alerts for the operator:
//
//   - wash_trade: a trade between two different accounts with the same approved beneficial owner
//     (from the participant profiles, package kyc);
//   - spoofing: an account's order(s) placed shortly before one of its own fills on the opposite
//     side, then cancelled shortly after that fill, for much more than the fill itself;
//   - layering: the same pattern spread over three or more price levels;
//   - order_to_trade: an account that cancels far more orders than it trades in one UTC day;
//   - large_trader: a position at or above the product's reportable level (raised by package risk).
//
// The detector runs on each shard's goroutine (shard.Options.OnCommit) after the batch is
// durable; it only reads events and hands alerts to Emit, which must not block. All quantities
// are integer lots and prices integer cents (D3). The simulated market maker (mm-sim-*) is
// FarmExc's own, labelled liquidity and is exempt from the order-based rules.
package surveillance

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// Alert kinds.
const (
	Wash         = "wash_trade"
	Spoofing     = "spoofing"
	Layering     = "layering"
	OrderToTrade = "order_to_trade"
	// LargeTrader: an account's position reached the product's reportable level
	// (contracts.PositionLimits.Report). Raised by the risk engine, which knows positions.
	LargeTrader = "large_trader"
)

// Config holds the thresholds. Zero fields take the defaults.
type Config struct {
	// Window bounds both how long before the fill a cancelled order was placed and how soon after
	// the fill it was cancelled (default 10 s).
	Window time.Duration
	// A spoofing alert needs cancelled quantity ≥ SpoofMinQty (default 10 lots) and ≥ SpoofRatio
	// (default 5) × the quantity filled on the other side.
	SpoofMinQty int64
	SpoofRatio  int64
	// A layering alert needs cancelled orders at ≥ LayerLevels distinct prices (default 3).
	LayerLevels int
	// An order-to-trade alert needs ≥ OTRMinCancels cancels in a UTC day (default 50) and more
	// than OTRRatio × that day's fills (default 20).
	OTRMinCancels int64
	OTRRatio      int64
	// Exempt accounts skip the order-based rules (default: the simulated market maker, mm-sim-*).
	Exempt func(account string) bool
}

func (c Config) withDefaults() Config {
	if c.Window <= 0 {
		c.Window = 10 * time.Second
	}
	if c.SpoofMinQty <= 0 {
		c.SpoofMinQty = 10
	}
	if c.SpoofRatio <= 0 {
		c.SpoofRatio = 5
	}
	if c.LayerLevels <= 0 {
		c.LayerLevels = 3
	}
	if c.OTRMinCancels <= 0 {
		c.OTRMinCancels = 50
	}
	if c.OTRRatio <= 0 {
		c.OTRRatio = 20
	}
	if c.Exempt == nil {
		c.Exempt = func(a string) bool { return strings.HasPrefix(a, "mm-sim-") }
	}
	return c
}

// Alert is one finding. Detail values are integers (lots, cents, milliseconds, counts).
type Alert struct {
	ID       int64            `json:"id"`
	Ref      string           `json:"ref"`
	Kind     string           `json:"kind"`
	Symbol   string           `json:"symbol,omitempty"`
	Accounts []string         `json:"accounts"`
	TimeMs   int64            `json:"timeMs"`
	Summary  string           `json:"summary"`
	Detail   map[string]int64 `json:"detail"`
	Status   string           `json:"status"`
	ClosedBy string           `json:"closedBy,omitempty"`
	ClosedMs int64            `json:"closedMs,omitempty"`
	Note     string           `json:"note,omitempty"`
}

type order struct {
	account string
	symbol  string
	side    book.Side
	price   int64 // ticks
	qty     int64
	filled  int64
	placed  int64 // ns
}

type acctSym struct{ account, symbol string }

// episode is the activity after an account's fill: orders on the other side that were placed
// before the fill and cancelled after it.
type episode struct {
	fillSide  book.Side
	fillNs    int64
	fillQty   int64
	cancelled int64
	orders    int64
	prices    map[int64]bool
	lead      int64 // longest time an order was placed before the fill it followed
	spoofed   bool
	layered   bool
}

type shardState struct {
	orders   map[uint64]*order
	episodes map[acctSym]*episode
	sweepAt  int64
}

type dayCount struct {
	day     string
	cancels int64
	fills   int64
	alerted bool
}

// Detector raises alerts from committed engine events.
type Detector struct {
	cfg  Config
	emit func(Alert)

	mu     sync.Mutex
	shards map[int]*shardState
	owners map[string]string // account → beneficial owner key (approved profiles)
	days   map[string]*dayCount
}

// New returns a detector that hands every alert to emit (which must not block).
func New(cfg Config, emit func(Alert)) *Detector {
	return &Detector{cfg: cfg.withDefaults(), emit: emit, shards: map[int]*shardState{}, owners: map[string]string{}, days: map[string]*dayCount{}}
}

// SetOwners replaces the account → beneficial owner map (approved profiles only).
func (d *Detector) SetOwners(m map[string]string) {
	cp := make(map[string]string, len(m))
	for k, v := range m {
		cp[k] = v
	}
	d.mu.Lock()
	d.owners = cp
	d.mu.Unlock()
}

func (d *Detector) shard(id int) *shardState {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.shards[id]
	if s == nil {
		s = &shardState{orders: map[uint64]*order{}, episodes: map[acctSym]*episode{}}
		d.shards[id] = s
	}
	return s
}

func cents(symbol string, ticks int64) int64 {
	if c, err := contracts.ParseSymbol(symbol); err == nil {
		return c.Product.ToCents(ticks)
	}
	return ticks
}

func sideWord(s book.Side) string {
	if s == book.Buy {
		return "buy"
	}
	return "sell"
}

func dollars(c int64) string {
	neg := ""
	if c < 0 {
		neg, c = "-", -c
	}
	return fmt.Sprintf("%s$%d.%02d", neg, c/100, c%100)
}

// OnCommit inspects one durable batch of a shard. It runs on that shard's goroutine.
func (d *Detector) OnCommit(shardID int, _ *book.Engine, applied []shard.Applied) {
	s := d.shard(shardID)
	for _, a := range applied {
		d.apply(shardID, s, a)
	}
}

func (d *Detector) apply(shardID int, s *shardState, a shard.Applied) {
	cmd := a.Cmd
	ts := cmd.TS
	if ts > s.sweepAt {
		s.sweep(ts, d.cfg.Window)
	}
	for _, ev := range a.Events {
		switch ev.Type {
		case book.EvAccepted:
			if cmd.Kind == book.CmdNewOrder {
				s.orders[ev.OrderID] = &order{account: ev.Account, symbol: ev.Symbol, side: cmd.Side, price: ev.Price, qty: ev.Qty, placed: ts}
			}
		case book.EvAmended:
			if o := s.orders[ev.OrderID]; o != nil {
				o.price, o.qty = ev.Price, ev.Qty
			}
		case book.EvTrade:
			d.trade(shardID, s, cmd, ev)
		case book.EvCancelled:
			o := s.orders[ev.OrderID]
			delete(s.orders, ev.OrderID)
			// Only the trader's own cancel requests count (not IOC remainders, self-trade
			// prevention, DAY expiry or liquidation).
			if o != nil && cmd.Kind == book.CmdCancel && cmd.Reason == "" && !d.cfg.Exempt(o.account) {
				d.cancel(shardID, s, cmd, o, ev.Qty)
			}
		}
	}
}

func (s *shardState) fill(o *order, q int64) {
	if o == nil {
		return
	}
	o.filled += q
}

func (d *Detector) trade(shardID int, s *shardState, cmd book.Command, ev book.Event) {
	ts := cmd.TS
	taker, maker := s.orders[ev.OrderID], s.orders[ev.MakerID]
	s.fill(taker, ev.Qty)
	s.fill(maker, ev.Qty)
	if maker != nil && maker.filled >= maker.qty {
		delete(s.orders, ev.MakerID)
	}
	if taker != nil && taker.filled >= taker.qty {
		delete(s.orders, ev.OrderID)
	}
	d.mu.Lock()
	ot, om := d.owners[ev.Account], d.owners[ev.MakerAccount]
	d.mu.Unlock()
	d.count(ev.Account, ts, 0, 1)
	d.count(ev.MakerAccount, ts, 0, 1)
	s.episodeFill(ev.Account, ev.Symbol, ev.TakerSide, ts, ev.Qty, d.cfg.Window)
	s.episodeFill(ev.MakerAccount, ev.Symbol, -ev.TakerSide, ts, ev.Qty, d.cfg.Window)
	if ev.Account != ev.MakerAccount && ot != "" && ot == om {
		buyer, seller := ev.Account, ev.MakerAccount
		if ev.TakerSide == book.Sell {
			buyer, seller = seller, buyer
		}
		px := cents(ev.Symbol, ev.Price)
		d.emit(Alert{
			Ref: fmt.Sprintf("s%d:t%d:%s", shardID, ev.TradeID, Wash), Kind: Wash, Symbol: ev.Symbol,
			Accounts: []string{buyer, seller}, TimeMs: ts / 1e6,
			Summary: fmt.Sprintf("%s bought %d from %s at %s; both accounts have the same beneficial owner", buyer, ev.Qty, seller, dollars(px)),
			Detail:  map[string]int64{"tradeId": int64(ev.TradeID), "qty": ev.Qty, "priceCents": px},
		})
	}
}

func (s *shardState) episodeFill(account, symbol string, side book.Side, ts, qty int64, window time.Duration) {
	k := acctSym{account, symbol}
	if e := s.episodes[k]; e != nil && e.fillSide == side && ts-e.fillNs <= int64(window) {
		e.fillNs = ts
		e.fillQty += qty
		return
	}
	s.episodes[k] = &episode{fillSide: side, fillNs: ts, fillQty: qty, prices: map[int64]bool{}}
}

// sweep forgets episodes that can no longer produce an alert.
func (s *shardState) sweep(ts int64, window time.Duration) {
	for k, e := range s.episodes {
		if ts-e.fillNs > int64(window) {
			delete(s.episodes, k)
		}
	}
	s.sweepAt = ts + int64(window)
}

func (d *Detector) cancel(shardID int, s *shardState, cmd book.Command, o *order, qty int64) {
	ts := cmd.TS
	d.count(o.account, ts, 1, 0)
	e := s.episodes[acctSym{o.account, o.symbol}]
	w := int64(d.cfg.Window)
	if e == nil || o.side != -e.fillSide || ts-e.fillNs > w || o.placed > e.fillNs || e.fillNs-o.placed > w {
		return
	}
	e.lead = max(e.lead, e.fillNs-o.placed)
	e.cancelled += qty
	e.orders++
	e.prices[o.price] = true
	detail := func() map[string]int64 {
		return map[string]int64{
			"fillQty": e.fillQty, "cancelledQty": e.cancelled, "cancelledOrders": e.orders, "priceLevels": int64(len(e.prices)),
			"msPlacedBeforeFill": e.lead / 1e6, "msCancelledAfterFill": (ts - e.fillNs) / 1e6,
		}
	}
	if !e.spoofed && e.cancelled >= d.cfg.SpoofMinQty && e.cancelled >= d.cfg.SpoofRatio*e.fillQty {
		e.spoofed = true
		d.emit(Alert{
			Ref: fmt.Sprintf("s%d:q%d:%s", shardID, cmd.Seq, Spoofing), Kind: Spoofing, Symbol: o.symbol,
			Accounts: []string{o.account}, TimeMs: ts / 1e6,
			Summary: fmt.Sprintf("%s cancelled %d lots of %s orders %s after its %d-lot %s fill", o.account, e.cancelled,
				sideWord(o.side), msWords((ts-e.fillNs)/1e6), e.fillQty, sideWord(e.fillSide)),
			Detail: detail(),
		})
	}
	if !e.layered && len(e.prices) >= d.cfg.LayerLevels {
		e.layered = true
		d.emit(Alert{
			Ref: fmt.Sprintf("s%d:q%d:%s", shardID, cmd.Seq, Layering), Kind: Layering, Symbol: o.symbol,
			Accounts: []string{o.account}, TimeMs: ts / 1e6,
			Summary: fmt.Sprintf("%s cancelled %s orders at %d price levels %s after its %d-lot %s fill", o.account,
				sideWord(o.side), len(e.prices), msWords((ts-e.fillNs)/1e6), e.fillQty, sideWord(e.fillSide)),
			Detail: detail(),
		})
	}
}

func msWords(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%d ms", ms)
	}
	return fmt.Sprintf("%d.%d s", ms/1000, ms%1000/100)
}

// count tracks an account's cancels and fills per UTC day and raises the order-to-trade alert.
func (d *Detector) count(account string, ts, cancels, fills int64) {
	if d.cfg.Exempt(account) {
		return
	}
	day := time.Unix(0, ts).UTC().Format("2006-01-02")
	d.mu.Lock()
	c := d.days[account]
	if c == nil || c.day != day {
		c = &dayCount{day: day}
		d.days[account] = c
	}
	c.cancels += cancels
	c.fills += fills
	raise := !c.alerted && c.cancels >= d.cfg.OTRMinCancels && c.cancels > d.cfg.OTRRatio*c.fills
	if raise {
		c.alerted = true
	}
	n, f := c.cancels, c.fills
	d.mu.Unlock()
	if raise {
		d.emit(Alert{
			Ref: "otr:" + account + ":" + day, Kind: OrderToTrade, Accounts: []string{account}, TimeMs: ts / 1e6,
			Summary: fmt.Sprintf("%s cancelled %d orders on %s against %d fills", account, n, day, f),
			Detail:  map[string]int64{"cancels": n, "fills": f, "ratioLimit": d.cfg.OTRRatio},
		})
	}
}
