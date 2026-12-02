package marketdata

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

type fakeSub struct {
	mu      sync.Mutex
	msgs    []Msg
	raw     [][]byte
	cap     int
	dropped string
}

func (f *fakeSub) Send(b []byte) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cap > 0 && len(f.raw) >= f.cap {
		return false
	}
	f.raw = append(f.raw, b)
	return true
}

func (f *fakeSub) Drop(reason string) {
	f.mu.Lock()
	f.dropped = reason
	f.mu.Unlock()
}

func (f *fakeSub) all(t *testing.T) []Msg {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Msg
	for _, b := range f.raw {
		var m Msg
		var rawData struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		json.Unmarshal(b, &rawData)
		m.Data = rawData.Data
		if m.Mode != "simulation" {
			t.Fatalf("message not marked simulation: %s", b)
		}
		out = append(out, m)
	}
	return out
}

type clock struct {
	mu   sync.Mutex
	t    time.Time
	step time.Duration // advance on every reading (each engine command), if set
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(c.step)
	return c.t
}
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func setup(t *testing.T, codes ...string) (*Hub, *shard.Router, *clock) {
	t.Helper()
	var listed []contracts.Contract
	for _, code := range codes {
		p, _ := contracts.Lookup(code)
		c, _ := contracts.ParseSymbol(p.SpotSymbol())
		listed = append(listed, c)
	}
	clk := &clock{t: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	h := NewHub(2)
	r, err := shard.Open(t.TempDir(), 2, listed, func(c contracts.Contract) int64 { return c.Product.TickCents * 1000 },
		shard.Options{OnCommit: h.OnCommit, Now: clk.now})
	if err != nil {
		t.Fatal(err)
	}
	h.SetRouter(r)
	t.Cleanup(func() { r.Close() })
	return h, r, clk
}

func submit(t *testing.T, r *shard.Router, c book.Command) []book.Event {
	s, err := r.For(c.Symbol)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := s.Submit(c)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func decode[T any](t *testing.T, raw any) T {
	var v T
	if err := json.Unmarshal(raw.(json.RawMessage), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// checkSeq verifies a snapshot followed by contiguous deltas and returns them.
func checkSeq(t *testing.T, ch string, msgs []Msg) (Msg, []Msg) {
	t.Helper()
	var snap *Msg
	var deltas []Msg
	for i := range msgs {
		m := msgs[i]
		if m.Channel != ch {
			continue
		}
		switch m.Type {
		case "snapshot":
			if snap != nil {
				t.Fatalf("%s: two snapshots", ch)
			}
			snap = &msgs[i]
		case "delta":
			if snap == nil {
				t.Fatalf("%s: delta before snapshot", ch)
			}
			want := snap.Seq + uint64(len(deltas)) + 1
			if m.Seq != want {
				t.Fatalf("%s: seq %d, want %d", ch, m.Seq, want)
			}
			deltas = append(deltas, m)
		}
	}
	if snap == nil {
		t.Fatalf("%s: no snapshot", ch)
	}
	return *snap, deltas
}

func TestStreamsReconstructTheBook(t *testing.T) {
	h, r, clk := setup(t, "WHT", "KCA")
	// Every command advances the clock, so both symbols' trades span many 1-minute candles
	// however the goroutines are scheduled (a clock moved by one worker made this test flaky).
	clk.mu.Lock()
	clk.step = 2 * time.Second
	clk.mu.Unlock()
	syms := []string{"FX-WHT-SPOT", "FX-KCA-SPOT"}
	early := &fakeSub{}
	for _, sym := range syms {
		for _, ch := range []string{"l1:", "l2:", "l3:", "trades:"} {
			if err := h.Subscribe(early, ch+sym, "watcher"); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.Subscribe(early, "ohlcv:"+sym+":1m", ""); err != nil {
			t.Fatal(err)
		}
	}
	privSubs := map[string]*fakeSub{}
	for i := 0; i < 4; i++ {
		acct := fmt.Sprintf("acct-%d", i)
		privSubs[acct] = &fakeSub{}
		if err := h.Subscribe(privSubs[acct], "orders", acct); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	traded := map[string]int64{}
	involved := map[string]int{} // account -> trade events it took part in
	late := &fakeSub{}
	var wg sync.WaitGroup
	n := 1500
	if testing.Short() {
		n = 300
	}
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(w)))
			var mine []book.Command
			for i := 0; i < n; i++ {
				if w == 1 && i == n/2 {
					for _, sym := range syms { // a late subscriber sees a consistent snapshot
						for _, ch := range []string{"l2:", "l3:"} {
							if err := h.Subscribe(late, ch+sym, "late"); err != nil {
								t.Error(err)
							}
						}
					}
				}
				sym := syms[rng.Intn(2)]
				acct := fmt.Sprintf("acct-%d", rng.Intn(4))
				var cmd book.Command
				switch k := rng.Intn(10); {
				case k < 2 && len(mine) > 0:
					m := mine[rng.Intn(len(mine))]
					cmd = book.Command{Kind: book.CmdCancel, Symbol: m.Symbol, Account: m.Account, OrderID: m.OrderID}
				case k < 4 && len(mine) > 0:
					m := mine[rng.Intn(len(mine))]
					cmd = book.Command{Kind: book.CmdReplace, Symbol: m.Symbol, Account: m.Account, OrderID: m.OrderID,
						Price: 995 + int64(rng.Intn(11)), Qty: 1 + int64(rng.Intn(30))}
				case k < 5:
					cmd = book.Command{Kind: book.CmdNewOrder, Symbol: sym, Account: acct, Side: book.Side(1 - 2*rng.Intn(2)), Type: book.Market, TIF: book.IOC, Qty: 1 + int64(rng.Intn(10))}
				default:
					cmd = book.Command{Kind: book.CmdNewOrder, Symbol: sym, Account: acct, Side: book.Side(1 - 2*rng.Intn(2)), Type: book.Limit, TIF: book.GTC,
						Price: 995 + int64(rng.Intn(11)), Qty: 1 + int64(rng.Intn(20))}
					if rng.Intn(4) == 0 {
						cmd.Display = 1 + int64(rng.Intn(int(cmd.Qty)))
					}
				}
				ev := submit(t, r, cmd)
				if cmd.Kind == book.CmdNewOrder && cmd.Type == book.Limit && ev[0].Type == book.EvAccepted {
					cmd.OrderID = ev[0].OrderID
					mine = append(mine, cmd)
				}
				mu.Lock()
				for _, e := range ev {
					if e.Type == book.EvTrade {
						traded[e.Symbol] += e.Qty
						involved[e.Account]++
						involved[e.MakerAccount]++
					}
				}
				mu.Unlock()
			}
		}(w)
	}
	wg.Wait()

	for _, sub := range []*fakeSub{early, late} {
		msgs := sub.all(t)
		for _, sym := range syms {
			s, _ := r.For(sym)
			var bids, asks []book.Level
			var resting []book.RestingOrder
			var last int64
			var hasLast bool
			s.Read(func(e *book.Engine) {
				b := e.Book(sym)
				bids, asks = b.Depth(1 << 30)
				resting = b.Resting()
				last, hasLast = b.Last()
			})
			p, _ := contracts.Lookup(sym[3:6])

			// l2
			snap, deltas := checkSeq(t, "l2:"+sym, msgs)
			lv := map[string]Level{}
			apply := func(d Depth) {
				for _, l := range d.Bids {
					lv[fmt.Sprint("b", l.PriceCents)] = l
				}
				for _, l := range d.Asks {
					lv[fmt.Sprint("a", l.PriceCents)] = l
				}
			}
			apply(decode[Depth](t, snap.Data))
			for _, d := range deltas {
				apply(decode[Depth](t, d.Data))
			}
			want := map[string]Level{}
			for _, l := range bids {
				want[fmt.Sprint("b", p.ToCents(l.Price))] = Level{p.ToCents(l.Price), l.Qty, l.Orders}
			}
			for _, l := range asks {
				want[fmt.Sprint("a", p.ToCents(l.Price))] = Level{p.ToCents(l.Price), l.Qty, l.Orders}
			}
			for k, l := range lv {
				if l.Qty == 0 {
					delete(lv, k)
				}
			}
			if fmt.Sprint(lv) != fmt.Sprint(want) {
				t.Fatalf("%s l2 rebuilt %v\nwant %v", sym, lv, want)
			}

			// l3: set and queue order
			snap, deltas = checkSeq(t, "l3:"+sym, msgs)
			ords := map[uint64]L3Order{}
			for _, o := range decode[[]L3Order](t, snap.Data) {
				ords[o.ID] = o
			}
			for _, d := range deltas {
				for _, o := range decode[[]L3Order](t, d.Data) {
					if o.Qty == 0 {
						delete(ords, o.ID)
					} else {
						ords[o.ID] = o
					}
				}
			}
			rebuilt := make([]L3Order, 0, len(ords))
			for _, o := range ords {
				rebuilt = append(rebuilt, o)
			}
			sort.Slice(rebuilt, func(i, j int) bool {
				a, b := rebuilt[i], rebuilt[j]
				if a.Side != b.Side {
					return a.Side == "buy"
				}
				if a.PriceCents != b.PriceCents {
					if a.Side == "buy" {
						return a.PriceCents > b.PriceCents
					}
					return a.PriceCents < b.PriceCents
				}
				return a.Priority < b.Priority
			})
			if len(rebuilt) != len(resting) {
				t.Fatalf("%s l3: %d orders rebuilt, engine has %d", sym, len(rebuilt), len(resting))
			}
			for i, o := range resting {
				g := rebuilt[i]
				if g.ID != o.ID || g.Qty != o.Visible || g.PriceCents != p.ToCents(o.Price) || g.Side != o.Side.String() {
					t.Fatalf("%s l3 position %d: rebuilt %+v, engine %+v", sym, i, g, o)
				}
			}
			if sub == late {
				continue
			}

			// l1
			snap, deltas = checkSeq(t, "l1:"+sym, msgs)
			final := decode[L1](t, snap.Data)
			if len(deltas) > 0 {
				final = decode[L1](t, deltas[len(deltas)-1].Data)
			}
			if hasLast && final.LastCents != p.ToCents(last) {
				t.Fatalf("%s l1 last %d want %d", sym, final.LastCents, p.ToCents(last))
			}
			if len(bids) > 0 && (final.BidCents != p.ToCents(bids[0].Price) || final.BidQty != bids[0].Qty) {
				t.Fatalf("%s l1 bid %+v vs %+v", sym, final, bids[0])
			}
			if len(asks) > 0 && (final.AskCents != p.ToCents(asks[0].Price) || final.AskQty != asks[0].Qty) {
				t.Fatalf("%s l1 ask %+v vs %+v", sym, final, asks[0])
			}

			// trades
			_, deltas = checkSeq(t, "trades:"+sym, msgs)
			var tq int64
			var lastID uint64
			for _, d := range deltas {
				for _, tr := range decode[[]Trade](t, d.Data) {
					if tr.ID <= lastID {
						t.Fatalf("%s trade ids not increasing", sym)
					}
					lastID = tr.ID
					tq += tr.Qty
				}
			}
			if tq != traded[sym] || tq == 0 {
				t.Fatalf("%s tape qty %d, engine traded %d", sym, tq, traded[sym])
			}

			// candles: latest version of each bar; volumes add up; REST history agrees
			_, deltas = checkSeq(t, "ohlcv:"+sym+":1m", msgs)
			bars := map[int64]Candle{}
			for _, d := range deltas {
				c := decode[Candle](t, d.Data)
				bars[c.Time] = c
			}
			hist, err := h.Candles(sym, "1m")
			if err != nil {
				t.Fatal(err)
			}
			var vol int64
			for _, c := range hist {
				if bars[c.Time] != c {
					t.Fatalf("%s candle %d: stream %+v, history %+v", sym, c.Time, bars[c.Time], c)
				}
				if c.Low > c.Open || c.Low > c.Close || c.High < c.Open || c.High < c.Close || c.Time%60 != 0 {
					t.Fatalf("bad candle %+v", c)
				}
				vol += c.Volume
			}
			if len(hist) != len(bars) || len(hist) < 5 || vol != traded[sym] {
				t.Fatalf("%s: %d candles (stream %d), volume %d, traded %d", sym, len(hist), len(bars), vol, traded[sym])
			}
			tape, _ := h.Trades(sym, TapeLen)
			if len(tape) == 0 || tape[len(tape)-1].ID != lastID {
				t.Fatalf("%s REST tape does not end with the last streamed trade", sym)
			}
		}
	}

	// Private order streams: every trade an account took part in reaches it, and nothing else.
	for acct, sub := range privSubs {
		got := 0
		for _, m := range sub.all(t) {
			if m.Type != "event" {
				continue
			}
			for _, e := range decode[[]OrderEvent](t, m.Data) {
				if e.Type == "trade" {
					got++
				}
			}
		}
		if got != involved[acct] || got == 0 {
			t.Fatalf("%s: %d private trade events, took part in %d", acct, got, involved[acct])
		}
	}
	if early.dropped != "" {
		t.Fatalf("subscriber dropped: %s", early.dropped)
	}
}

func TestSubscribeRules(t *testing.T) {
	h, r, _ := setup(t, "CRN")
	s := &fakeSub{}
	for _, bad := range []string{"l2", "l9:FX-CRN-SPOT", "ohlcv:FX-CRN-SPOT:2m", "ohlcv:FX-CRN-SPOT", "l2:FX-XXX-SPOT", ""} {
		if err := h.Subscribe(s, bad, "a"); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if err := h.Subscribe(s, "l3:FX-CRN-SPOT", ""); err == nil {
		t.Error("anonymous l3 accepted")
	}
	if err := h.Subscribe(s, "orders", ""); err == nil {
		t.Error("anonymous orders accepted")
	}
	// A subscriber that cannot keep up is dropped, not waited for.
	slow := &fakeSub{cap: 1}
	if err := h.Subscribe(slow, "l2:FX-CRN-SPOT", ""); err != nil {
		t.Fatal(err)
	}
	submit(t, r, book.Command{Kind: book.CmdNewOrder, Symbol: "FX-CRN-SPOT", Account: "a", Side: book.Buy, Type: book.Limit, TIF: book.GTC, Price: 999, Qty: 1})
	if slow.dropped == "" {
		t.Fatal("slow subscriber not dropped")
	}
	// Unsubscribe and RemoveAll stop delivery.
	q := &fakeSub{}
	h.Subscribe(q, "l1:FX-CRN-SPOT", "")
	h.Subscribe(q, "l2:FX-CRN-SPOT", "")
	h.Subscribe(q, "orders", "a")
	h.Unsubscribe(q, "l1:FX-CRN-SPOT", "")
	h.RemoveAll(q)
	before := len(q.all(t))
	submit(t, r, book.Command{Kind: book.CmdNewOrder, Symbol: "FX-CRN-SPOT", Account: "a", Side: book.Buy, Type: book.Limit, TIF: book.GTC, Price: 998, Qty: 1})
	if len(q.all(t)) != before {
		t.Fatal("delivered after RemoveAll")
	}
	if _, err := h.Candles("FX-CRN-SPOT", "7m"); err == nil {
		t.Fatal("bad interval accepted")
	}
}

func TestHaltShowsInL1(t *testing.T) {
	h, r, _ := setup(t, "SOY")
	s := &fakeSub{}
	h.Subscribe(s, "l1:FX-SOY-SPOT", "")
	submit(t, r, book.Command{Kind: book.CmdHalt, Symbol: "FX-SOY-SPOT", Reason: "test"})
	msgs := s.all(t)
	if len(msgs) != 2 || decode[L1](t, msgs[1].Data).Status != "halted" {
		t.Fatalf("%+v", msgs)
	}
}
