// Package marketdata turns committed engine events into public market data (ARCHITECTURE.md §7):
// best bid/offer (l1), aggregated depth (l2), order-by-order depth (l3, authenticated only),
// the trade tape and OHLCV candles, plus each account's private order events.
//
// Every channel has its own sequence number. A subscriber first receives a snapshot carrying
// the current sequence, then deltas numbered seq+1, seq+2, ...; on a gap the client
// re-subscribes to get a fresh snapshot. Snapshots and deltas for a symbol are produced on that
// symbol's shard goroutine, so a subscription can never miss or duplicate an update.
//
// Prices are integer US cents per unit, quantities integer contracts.
package marketdata

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// Mode marks every message (ARCHITECTURE.md D1).
const Mode = "simulation"

// Intervals are the supported candle widths in seconds.
var Intervals = map[string]int64{"1m": 60, "5m": 300, "1h": 3600, "1d": 86400}

// Limits.
const (
	TapeLen   = 500 // trades kept per symbol
	CandleLen = 500 // closed candles kept per symbol and interval
)

// Sub receives encoded messages. Send must not block; it returns false if the subscriber's
// buffer is full, and the hub then calls Drop (the client must reconnect and resync). Drop is
// called with hub locks held: it must only signal the connection, never call back into the hub.
type Sub interface {
	Send(msg []byte) bool
	Drop(reason string)
}

// Msg is the wire format for every market data message.
type Msg struct {
	Mode    string `json:"mode"`
	Type    string `json:"type"` // snapshot | delta | event | subscribed | unsubscribed | error | pong
	Channel string `json:"channel,omitempty"`
	Seq     uint64 `json:"seq"` // channel sequence; 0 on messages that are not part of a channel
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Encode marshals a message with the simulation mode set.
func Encode(m Msg) []byte {
	m.Mode = Mode
	b, _ := json.Marshal(m)
	return b
}

// L1 is the top of book.
type L1 struct {
	BidCents  int64  `json:"bidCents,omitempty"`
	BidQty    int64  `json:"bidQty,omitempty"`
	AskCents  int64  `json:"askCents,omitempty"`
	AskQty    int64  `json:"askQty,omitempty"`
	LastCents int64  `json:"lastCents,omitempty"`
	Status    string `json:"status"`
}

// Level is one aggregated price level; in deltas Qty 0 removes the level.
type Level struct {
	PriceCents int64 `json:"priceCents"`
	Qty        int64 `json:"qty"`
	Orders     int   `json:"orders"`
}

// Depth is an l2 snapshot or delta.
type Depth struct {
	Bids []Level `json:"bids"`
	Asks []Level `json:"asks"`
}

// L3Order is one resting order (no account). In deltas Qty 0 removes it. Within a price level
// orders queue by Priority, lowest first; it changes whenever an order loses its place.
type L3Order struct {
	ID         uint64 `json:"id"`
	Side       string `json:"side"`
	PriceCents int64  `json:"priceCents"`
	Qty        int64  `json:"qty"`
	Priority   uint64 `json:"priority,omitempty"`
}

// Trade is one print on the tape.
type Trade struct {
	ID         uint64 `json:"id"`
	TimeMs     int64  `json:"timeMs"`
	PriceCents int64  `json:"priceCents"`
	Qty        int64  `json:"qty"`
	Aggressor  string `json:"aggressor"` // buy | sell
}

// Candle is one OHLCV bar starting at Time (unix seconds, UTC-aligned).
type Candle struct {
	Time   int64 `json:"time"`
	Open   int64 `json:"open"`
	High   int64 `json:"high"`
	Low    int64 `json:"low"`
	Close  int64 `json:"close"`
	Volume int64 `json:"volume"`
	Trades int64 `json:"trades"`
}

type lvlKey struct {
	side  book.Side
	price int64
}

type lvlVal struct {
	qty    int64
	orders int
}

type series struct {
	hist   []Candle // closed, oldest first
	cur    *Candle
	seq    uint64
	dirty  bool
	closed []Candle // bars closed in this batch with updates not yet published
}

type symState struct {
	prod   contracts.Product
	l1     L1
	l1seq  uint64
	levels map[lvlKey]lvlVal
	l2seq  uint64
	l3     map[uint64]book.RestingOrder // nil while nobody subscribes
	l3seq  uint64
	tape   []Trade
	tseq   uint64
	newT   []Trade
	series map[string]*series
}

// Hub fans market data out to subscribers. Symbol state is owned by the symbol's shard goroutine.
type Hub struct {
	router *shard.Router
	states []map[string]*symState // indexed by shard

	mu   sync.RWMutex
	subs map[string]map[Sub]struct{} // channel -> subscribers
	priv map[string]map[Sub]struct{} // account -> subscribers of "orders"
}

// NewHub creates a hub for n shards. Attach the router with SetRouter before subscribing.
func NewHub(n int) *Hub {
	h := &Hub{subs: map[string]map[Sub]struct{}{}, priv: map[string]map[Sub]struct{}{}}
	for i := 0; i < n; i++ {
		h.states = append(h.states, map[string]*symState{})
	}
	return h
}

// SetRouter attaches the shard router (created with OnCommit = hub.OnCommit).
func (h *Hub) SetRouter(r *shard.Router) { h.router = r }

func statusName(st book.Status) string {
	if st == book.Halted {
		return "halted"
	}
	return "open"
}

func sideName(s book.Side) string { return s.String() }

func (h *Hub) state(shardID int, e *book.Engine, sym string) *symState {
	st := h.states[shardID][sym]
	if st != nil {
		return st
	}
	c, err := contracts.ParseSymbol(sym)
	if err != nil {
		return nil
	}
	st = &symState{prod: c.Product, levels: map[lvlKey]lvlVal{}, series: map[string]*series{}}
	for iv := range Intervals {
		st.series[iv] = &series{}
	}
	b := e.Book(sym)
	bids, asks := b.Depth(1 << 30)
	for _, l := range bids {
		st.levels[lvlKey{book.Buy, l.Price}] = lvlVal{l.Qty, l.Orders}
	}
	for _, l := range asks {
		st.levels[lvlKey{book.Sell, l.Price}] = lvlVal{l.Qty, l.Orders}
	}
	st.l1 = st.computeL1(b, bids, asks)
	h.states[shardID][sym] = st
	return st
}

func (st *symState) computeL1(b *book.Book, bids, asks []book.Level) L1 {
	p := st.prod
	l := L1{Status: statusName(b.Status())}
	if len(bids) > 0 {
		l.BidCents, l.BidQty = p.ToCents(bids[0].Price), bids[0].Qty
	}
	if len(asks) > 0 {
		l.AskCents, l.AskQty = p.ToCents(asks[0].Price), asks[0].Qty
	}
	if v, ok := b.Last(); ok {
		l.LastCents = p.ToCents(v)
	}
	return l
}

func (st *symState) depthSnapshot() Depth {
	d := Depth{Bids: []Level{}, Asks: []Level{}}
	for k, v := range st.levels {
		l := Level{PriceCents: st.prod.ToCents(k.price), Qty: v.qty, Orders: v.orders}
		if k.side == book.Buy {
			d.Bids = append(d.Bids, l)
		} else {
			d.Asks = append(d.Asks, l)
		}
	}
	sortDepth(&d)
	return d
}

func sortDepth(d *Depth) {
	sort.Slice(d.Bids, func(i, j int) bool { return d.Bids[i].PriceCents > d.Bids[j].PriceCents })
	sort.Slice(d.Asks, func(i, j int) bool { return d.Asks[i].PriceCents < d.Asks[j].PriceCents })
}

func (st *symState) addTrade(ts int64, e book.Event) {
	p := st.prod
	px := p.ToCents(e.Price)
	t := Trade{ID: e.TradeID, TimeMs: ts / 1e6, PriceCents: px, Qty: e.Qty, Aggressor: sideName(e.TakerSide)}
	st.tape = append(st.tape, t)
	if len(st.tape) > TapeLen {
		st.tape = append(st.tape[:0:0], st.tape[len(st.tape)-TapeLen:]...)
	}
	st.newT = append(st.newT, t)
	sec := ts / 1e9
	for iv, width := range Intervals {
		s := st.series[iv]
		start := sec - sec%width
		if s.cur != nil && s.cur.Time != start {
			if s.dirty { // its last update has not been streamed yet
				s.closed = append(s.closed, *s.cur)
			}
			s.hist = append(s.hist, *s.cur)
			if len(s.hist) > CandleLen {
				s.hist = append(s.hist[:0:0], s.hist[len(s.hist)-CandleLen:]...)
			}
			s.cur = nil
		}
		if s.cur == nil {
			s.cur = &Candle{Time: start, Open: px, High: px, Low: px}
		}
		c := s.cur
		c.High, c.Low, c.Close = max(c.High, px), min(c.Low, px), px
		c.Volume += e.Qty
		c.Trades++
		s.dirty = true
	}
}

// OnCommit is the shard hook: it updates state for touched symbols and publishes deltas.
func (h *Hub) OnCommit(shardID int, e *book.Engine, applied []shard.Applied) {
	touched := map[string]bool{}
	private := map[string][]OrderEvent{}
	h.mu.RLock()
	hasPriv := len(h.priv) > 0
	h.mu.RUnlock()
	for _, a := range applied {
		for _, ev := range a.Events {
			if ev.Type == book.EvInstrumentAdded {
				continue
			}
			st := h.state(shardID, e, ev.Symbol)
			if st == nil {
				continue
			}
			touched[ev.Symbol] = true
			if ev.Type == book.EvTrade && ev.Reason != "efp" { // EFP block trades are off-book: not on the tape or candles
				st.addTrade(a.Cmd.TS, ev)
			}
			if hasPriv {
				for _, acct := range []string{ev.Account, ev.MakerAccount} {
					if acct != "" {
						private[acct] = append(private[acct], Visible([]book.Event{ev}, acct, st.prod)...)
					}
				}
			}
		}
	}
	syms := make([]string, 0, len(touched))
	for s := range touched {
		syms = append(syms, s)
	}
	sort.Strings(syms)
	for _, sym := range syms {
		h.publishSymbol(e, sym, h.states[shardID][sym])
	}
	if len(private) > 0 {
		accts := make([]string, 0, len(private))
		for a := range private {
			accts = append(accts, a)
		}
		sort.Strings(accts)
		h.mu.RLock()
		for _, a := range accts {
			if subs := h.priv[a]; len(subs) > 0 && len(private[a]) > 0 {
				msg := Encode(Msg{Type: "event", Channel: "orders", Data: private[a]})
				for s := range subs {
					h.deliver(s, msg)
				}
			}
		}
		h.mu.RUnlock()
	}
}

func (h *Hub) publishSymbol(e *book.Engine, sym string, st *symState) {
	b := e.Book(sym)
	p := st.prod
	bids, asks := b.Depth(1 << 30)

	// l2 diff
	now := make(map[lvlKey]lvlVal, len(bids)+len(asks))
	for _, l := range bids {
		now[lvlKey{book.Buy, l.Price}] = lvlVal{l.Qty, l.Orders}
	}
	for _, l := range asks {
		now[lvlKey{book.Sell, l.Price}] = lvlVal{l.Qty, l.Orders}
	}
	var d Depth
	add := func(k lvlKey, v lvlVal) {
		l := Level{PriceCents: p.ToCents(k.price), Qty: v.qty, Orders: v.orders}
		if k.side == book.Buy {
			d.Bids = append(d.Bids, l)
		} else {
			d.Asks = append(d.Asks, l)
		}
	}
	for k, v := range now {
		if old, ok := st.levels[k]; !ok || old != v {
			add(k, v)
		}
	}
	for k := range st.levels {
		if _, ok := now[k]; !ok {
			add(k, lvlVal{})
		}
	}
	st.levels = now

	h.mu.RLock()
	defer h.mu.RUnlock()
	if len(d.Bids)+len(d.Asks) > 0 {
		if d.Bids == nil {
			d.Bids = []Level{}
		}
		if d.Asks == nil {
			d.Asks = []Level{}
		}
		sortDepth(&d)
		st.l2seq++
		h.publish("l2:"+sym, st.l2seq, d)
	}
	if l1 := st.computeL1(b, bids, asks); l1 != st.l1 {
		st.l1 = l1
		st.l1seq++
		h.publish("l1:"+sym, st.l1seq, l1)
	}
	if len(st.newT) > 0 {
		st.tseq++
		h.publish("trades:"+sym, st.tseq, st.newT)
		st.newT = nil
	}
	for _, iv := range sortedIntervals() {
		s := st.series[iv]
		for _, c := range s.closed {
			s.seq++
			h.publish("ohlcv:"+sym+":"+iv, s.seq, c)
		}
		s.closed = nil
		if s.dirty {
			s.dirty = false
			s.seq++
			h.publish("ohlcv:"+sym+":"+iv, s.seq, *s.cur)
		}
	}
	// l3: maintained only while someone listens.
	ch := "l3:" + sym
	if len(h.subs[ch]) == 0 {
		st.l3 = nil
		return
	}
	cur := map[uint64]book.RestingOrder{}
	var changes []L3Order
	for _, o := range b.Resting() {
		cur[o.ID] = o
		if old, ok := st.l3[o.ID]; !ok || old != o {
			changes = append(changes, L3Order{ID: o.ID, Side: sideName(o.Side), PriceCents: p.ToCents(o.Price), Qty: o.Visible, Priority: o.Priority})
		}
	}
	for id, o := range st.l3 {
		if _, ok := cur[id]; !ok {
			changes = append(changes, L3Order{ID: id, Side: sideName(o.Side), PriceCents: p.ToCents(o.Price)})
		}
	}
	st.l3 = cur
	if len(changes) > 0 {
		sort.Slice(changes, func(i, j int) bool { return changes[i].ID < changes[j].ID })
		st.l3seq++
		h.publish(ch, st.l3seq, changes)
	}
}

func sortedIntervals() []string { return []string{"1m", "5m", "1h", "1d"} }

// publish must be called with h.mu read-locked.
func (h *Hub) publish(ch string, seq uint64, data any) {
	subs := h.subs[ch]
	if len(subs) == 0 {
		return
	}
	msg := Encode(Msg{Type: "delta", Channel: ch, Seq: seq, Data: data})
	for s := range subs {
		h.deliver(s, msg)
	}
}

func (h *Hub) deliver(s Sub, msg []byte) {
	if !s.Send(msg) {
		s.Drop("subscriber too slow; reconnect and resubscribe")
	}
}

// Channel is a parsed channel name.
type Channel struct {
	Kind     string // l1 | l2 | l3 | trades | ohlcv | orders
	Symbol   string
	Interval string
}

// ErrBadChannel is returned for malformed or unknown channels.
var ErrBadChannel = errors.New("unknown channel")

// ParseChannel validates a channel name.
func ParseChannel(name string) (Channel, error) {
	if name == "orders" {
		return Channel{Kind: "orders"}, nil
	}
	parts := strings.Split(name, ":")
	switch {
	case len(parts) == 2 && (parts[0] == "l1" || parts[0] == "l2" || parts[0] == "l3" || parts[0] == "trades"):
		return Channel{Kind: parts[0], Symbol: parts[1]}, nil
	case len(parts) == 3 && parts[0] == "ohlcv":
		if _, ok := Intervals[parts[2]]; !ok {
			return Channel{}, fmt.Errorf("%w: interval must be 1m, 5m, 1h or 1d", ErrBadChannel)
		}
		return Channel{Kind: "ohlcv", Symbol: parts[1], Interval: parts[2]}, nil
	}
	return Channel{}, ErrBadChannel
}

// Subscribe registers s on a channel and sends it a snapshot. account is the authenticated
// account ("" if anonymous); l3 and orders require one.
func (h *Hub) Subscribe(s Sub, name, account string) error {
	c, err := ParseChannel(name)
	if err != nil {
		return err
	}
	if (c.Kind == "l3" || c.Kind == "orders") && account == "" {
		return errors.New("authentication required for " + c.Kind)
	}
	if c.Kind == "orders" {
		h.mu.Lock()
		if h.priv[account] == nil {
			h.priv[account] = map[Sub]struct{}{}
		}
		h.priv[account][s] = struct{}{}
		h.mu.Unlock()
		s.Send(Encode(Msg{Type: "subscribed", Channel: name}))
		return nil
	}
	sh, err := h.router.For(c.Symbol)
	if err != nil {
		return err
	}
	return sh.Read(func(e *book.Engine) {
		st := h.state(sh.ID, e, c.Symbol)
		var snap Msg
		switch c.Kind {
		case "l1":
			snap = Msg{Seq: st.l1seq, Data: st.l1}
		case "l2":
			snap = Msg{Seq: st.l2seq, Data: st.depthSnapshot()}
		case "trades":
			snap = Msg{Seq: st.tseq, Data: append([]Trade{}, st.tape...)}
		case "ohlcv":
			sr := st.series[c.Interval]
			cs := append([]Candle{}, sr.hist...)
			if sr.cur != nil {
				cs = append(cs, *sr.cur)
			}
			snap = Msg{Seq: sr.seq, Data: cs}
		case "l3":
			rest := e.Book(c.Symbol).Resting()
			if st.l3 == nil {
				st.l3 = make(map[uint64]book.RestingOrder, len(rest))
				for _, o := range rest {
					st.l3[o.ID] = o
				}
			}
			out := make([]L3Order, 0, len(rest))
			for _, o := range rest {
				out = append(out, L3Order{ID: o.ID, Side: sideName(o.Side), PriceCents: st.prod.ToCents(o.Price), Qty: o.Visible, Priority: o.Priority})
			}
			snap = Msg{Seq: st.l3seq, Data: out}
		}
		snap.Type, snap.Channel = "snapshot", name
		h.mu.Lock()
		if h.subs[name] == nil {
			h.subs[name] = map[Sub]struct{}{}
		}
		h.subs[name][s] = struct{}{}
		h.mu.Unlock()
		h.deliver(s, Encode(snap))
	})
}

// Unsubscribe removes s from one channel.
func (h *Hub) Unsubscribe(s Sub, name, account string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if name == "orders" {
		delete(h.priv[account], s)
		if len(h.priv[account]) == 0 {
			delete(h.priv, account)
		}
		return
	}
	delete(h.subs[name], s)
	if len(h.subs[name]) == 0 {
		delete(h.subs, name)
	}
}

// RemoveAll removes s from every channel.
func (h *Hub) RemoveAll(s Sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch, m := range h.subs {
		delete(m, s)
		if len(m) == 0 {
			delete(h.subs, ch)
		}
	}
	for a, m := range h.priv {
		delete(m, s)
		if len(m) == 0 {
			delete(h.priv, a)
		}
	}
}

// Trades returns up to limit most recent trades for a symbol, newest last.
func (h *Hub) Trades(sym string, limit int) ([]Trade, error) {
	sh, err := h.router.For(sym)
	if err != nil {
		return nil, err
	}
	var out []Trade
	err = sh.Read(func(e *book.Engine) {
		st := h.state(sh.ID, e, sym)
		t := st.tape
		if len(t) > limit {
			t = t[len(t)-limit:]
		}
		out = append([]Trade{}, t...)
	})
	return out, err
}

// Candles returns closed candles plus the current one, oldest first.
func (h *Hub) Candles(sym, interval string) ([]Candle, error) {
	if _, ok := Intervals[interval]; !ok {
		return nil, ErrBadChannel
	}
	sh, err := h.router.For(sym)
	if err != nil {
		return nil, err
	}
	var out []Candle
	err = sh.Read(func(e *book.Engine) {
		sr := h.state(sh.ID, e, sym).series[interval]
		out = append([]Candle{}, sr.hist...)
		if sr.cur != nil {
			out = append(out, *sr.cur)
		}
	})
	return out, err
}

// Preload seeds a symbol's tape and candles from persisted history (oldest first) before the
// server takes orders, so a restart keeps the trade tape and charts. The most recent bar of each
// interval becomes the current bar; it closes when the next trade falls in a later bucket.
// Channel sequences are unaffected (subscribers always start from a snapshot).
func (h *Hub) Preload(sym string, tape []Trade, candles map[string][]Candle) error {
	sh, err := h.router.For(sym)
	if err != nil {
		return err
	}
	return sh.Read(func(e *book.Engine) {
		st := h.state(sh.ID, e, sym)
		if st == nil {
			return
		}
		if len(tape) > TapeLen {
			tape = tape[len(tape)-TapeLen:]
		}
		st.tape = append([]Trade{}, tape...)
		for iv, bars := range candles {
			sr := st.series[iv]
			if sr == nil || len(bars) == 0 {
				continue
			}
			if len(bars) > CandleLen+1 {
				bars = bars[len(bars)-CandleLen-1:]
			}
			sr.hist = append([]Candle{}, bars[:len(bars)-1]...)
			cur := bars[len(bars)-1]
			sr.cur = &cur
		}
	})
}
