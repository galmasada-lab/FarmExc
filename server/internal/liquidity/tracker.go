// Package liquidity measures how liquid each product's order book is (BACKLOG G6: the operator's
// liquidity dashboard) and applies D11's opening rule: a product's continuous order book is shown
// as a live market only once enough real participants trade it. Simulated market makers
// (mm-sim-*) never count towards liquidity.
package liquidity

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// Window is the trailing period every metric covers.
const Window = 7 * 24 * time.Hour

// IsMM reports whether an account is a simulated market maker.
func IsMM(account string) bool { return strings.HasPrefix(account, auth.MMPrefix) }

// ProductOf maps an instrument symbol to its product code ("" if unknown).
func ProductOf(symbol string) string {
	c, err := contracts.ParseSymbol(symbol)
	if err != nil {
		return ""
	}
	return c.Product.Code
}

type order struct {
	product   string
	account   string
	ts        int64 // ns
	qty       int64
	filled    int64
	firstFill int64 // ns, 0 = none yet
}

type spreadSample struct {
	ts  int64 // ns
	bps int64
}

// Tracker watches the engine (as a shard OnCommit observer) for what the ledger does not keep:
// participants' orders (fill rate, time to match, who is quoting) and the bid-ask spread. It is
// in memory and covers the time since the engine started, at most Window.
type Tracker struct {
	mu      sync.Mutex
	orders  map[uint64]*order // non-MM orders by engine order id
	spreads map[string][]spreadSample
	lastAt  map[string]int64 // symbol → last spread sample ns
	pruned  int64
	started int64
	now     func() time.Time
}

// NewTracker returns an empty tracker.
func NewTracker(now func() time.Time) *Tracker {
	if now == nil {
		now = time.Now
	}
	return &Tracker{orders: map[uint64]*order{}, spreads: map[string][]spreadSample{}, lastAt: map[string]int64{}, now: now,
		started: now().UnixNano()}
}

// sampleEvery is the spread sampling interval per symbol.
const sampleEvery = int64(time.Minute)

// OnCommit implements the shard observer.
func (t *Tracker) OnCommit(_ int, e *book.Engine, applied []shard.Applied) {
	t.mu.Lock()
	defer t.mu.Unlock()
	nowNs := t.now().UnixNano()
	touched := map[string]bool{}
	for _, a := range applied {
		ts := a.Cmd.TS
		if ts == 0 {
			ts = nowNs
		}
		for _, ev := range a.Events {
			switch ev.Type {
			case book.EvAccepted:
				if a.Cmd.Kind == book.CmdNewOrder && !IsMM(a.Cmd.Account) && a.Cmd.Qty > 0 {
					if p := ProductOf(ev.Symbol); p != "" {
						t.orders[ev.OrderID] = &order{product: p, account: a.Cmd.Account, ts: ts, qty: a.Cmd.Qty}
					}
				}
			case book.EvTrade:
				for _, id := range []uint64{ev.OrderID, ev.MakerID} {
					if o, ok := t.orders[id]; ok {
						o.filled += ev.Qty
						if o.firstFill == 0 {
							o.firstFill = ts
						}
					}
				}
			}
			if ev.Symbol != "" {
				touched[ev.Symbol] = true
			}
		}
	}
	for sym := range touched {
		if nowNs-t.lastAt[sym] < sampleEvery {
			continue
		}
		b := e.Book(sym)
		if b == nil {
			continue
		}
		bids, asks := b.Depth(1)
		if len(bids) == 0 || len(asks) == 0 || bids[0].Price <= 0 || asks[0].Price < bids[0].Price {
			continue
		}
		mid := (bids[0].Price + asks[0].Price) / 2
		t.spreads[sym] = append(t.spreads[sym], spreadSample{ts: nowNs, bps: (asks[0].Price - bids[0].Price) * 10000 / mid})
		t.lastAt[sym] = nowNs
	}
	if nowNs-t.pruned > int64(time.Hour) {
		t.prune(nowNs)
	}
}

func (t *Tracker) prune(nowNs int64) {
	cut := nowNs - int64(Window)
	for id, o := range t.orders {
		if o.ts < cut {
			delete(t.orders, id)
		}
	}
	for sym, ss := range t.spreads {
		i := sort.Search(len(ss), func(i int) bool { return ss[i].ts >= cut })
		t.spreads[sym] = append([]spreadSample(nil), ss[i:]...)
	}
	t.pruned = nowNs
}

// Flow is what the tracker saw for one product in the window.
type Flow struct {
	Quoting           []string // non-MM accounts that placed orders
	Orders            int64
	OrderQty          int64
	FilledQty         int64
	FillRatePermille  int64 // filled / ordered quantity; -1 = no orders
	MedianMatchSecs   int64 // order accepted → first fill, median; -1 = no fills
	MedianSpreadBps   int64 // -1 = never a two-sided book
	SpreadSamples     int64
	TrackedSinceNanos int64
}

// Flows returns the window's flow per product.
func (t *Tracker) Flows() map[string]Flow {
	t.mu.Lock()
	defer t.mu.Unlock()
	nowNs := t.now().UnixNano()
	cut := nowNs - int64(Window)
	type acc struct {
		f       Flow
		quoting map[string]bool
		match   []int64
		spread  []int64
	}
	by := map[string]*acc{}
	get := func(p string) *acc {
		if by[p] == nil {
			by[p] = &acc{quoting: map[string]bool{}}
		}
		return by[p]
	}
	for _, o := range t.orders {
		if o.ts < cut {
			continue
		}
		a := get(o.product)
		a.f.Orders++
		a.f.OrderQty += o.qty
		a.f.FilledQty += min(o.filled, o.qty)
		a.quoting[o.account] = true
		if o.firstFill > 0 {
			a.match = append(a.match, (o.firstFill-o.ts)/int64(time.Second))
		}
	}
	for sym, ss := range t.spreads {
		p := ProductOf(sym)
		for _, s := range ss {
			if s.ts >= cut {
				a := get(p)
				a.spread = append(a.spread, s.bps)
			}
		}
	}
	out := map[string]Flow{}
	for p, a := range by {
		f := a.f
		f.FillRatePermille, f.MedianMatchSecs, f.MedianSpreadBps = -1, median(a.match), median(a.spread)
		if f.OrderQty > 0 {
			f.FillRatePermille = f.FilledQty * 1000 / f.OrderQty
		}
		for acc := range a.quoting {
			f.Quoting = append(f.Quoting, acc)
		}
		sort.Strings(f.Quoting)
		f.SpreadSamples = int64(len(a.spread))
		f.TrackedSinceNanos = max(t.started, cut)
		out[p] = f
	}
	return out
}

// median of xs (lower median for an even count); -1 for none.
func median(xs []int64) int64 {
	if len(xs) == 0 {
		return -1
	}
	s := append([]int64(nil), xs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[(len(s)-1)/2]
}
