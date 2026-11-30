package book

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"math/rand"
	"sort"
	"testing"
	"time"
)

var fuzzSpecs = []Spec{
	{Symbol: "FX-WHT", Algo: FIFO, MarketProtection: 15},
	{Symbol: "FX-KCA", Algo: ProRata, MarketProtection: 15},
	{Symbol: "FX-SOY", Algo: FIFO, PriceLimit: 60, DynamicBand: 25, Settlement: 1000, MarketProtection: 10},
}

// randomCommands builds a reproducible command stream that exercises every command and order type.
func randomCommands(seed int64, n int) []Command {
	r := rand.New(rand.NewSource(seed))
	cmds := make([]Command, 0, n+len(fuzzSpecs))
	for i := range fuzzSpecs {
		s := fuzzSpecs[i]
		cmds = append(cmds, Command{Kind: CmdAddInstrument, Symbol: s.Symbol, Spec: &s})
	}
	accts := []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8"}
	var nextID uint64 // engine assigns IDs sequentially to NewOrder commands on known symbols
	for len(cmds) < cap(cmds) {
		sym := fuzzSpecs[r.Intn(len(fuzzSpecs))].Symbol
		acct := accts[r.Intn(len(accts))]
		side := Buy
		if r.Intn(2) == 0 {
			side = Sell
		}
		mid := int64(1000)
		px := mid + int64(r.Intn(41)-20)
		// Buyers lean below mid and sellers above so the book stays populated.
		px -= int64(side) * int64(r.Intn(6))
		c := Command{Symbol: sym, Account: acct, Side: side}
		switch p := r.Intn(100); {
		case p < 55:
			c.Kind, c.Type, c.Price, c.Qty = CmdNewOrder, Limit, px, int64(1+r.Intn(50))
			c.TIF = []TIF{GTC, GTC, GTC, DAY, IOC, FOK}[r.Intn(6)]
			if (c.TIF == GTC || c.TIF == DAY) && r.Intn(8) == 0 {
				c.Display = 1 + int64(r.Intn(int(c.Qty)))
			}
		case p < 64:
			c.Kind, c.Type, c.Qty = CmdNewOrder, Market, int64(1+r.Intn(40))
		case p < 72:
			c.Kind, c.Qty = CmdNewOrder, int64(1+r.Intn(30))
			c.StopPrice = mid + int64(side)*int64(r.Intn(25))
			if r.Intn(2) == 0 {
				c.Type = Stop
			} else {
				c.Type, c.Price, c.TIF = StopLimit, c.StopPrice-int64(side)*int64(r.Intn(5)), GTC
			}
		case p < 88:
			c.Kind = CmdCancel
			if nextID > 0 {
				c.OrderID = 1 + uint64(r.Int63n(int64(nextID)))
			}
		case p < 96:
			c.Kind, c.Price, c.Qty = CmdReplace, px, int64(1+r.Intn(60))
			if nextID > 0 {
				c.OrderID = 1 + uint64(r.Int63n(int64(nextID)))
			}
		case p < 97:
			c.Kind, c.Settlement = CmdEndSession, mid+int64(r.Intn(11)-5)
		case p < 98:
			c.Kind, c.Reason = CmdHalt, "test"
		default:
			c.Kind, c.Reason, c.Price = CmdResume, "test", mid
		}
		if c.Kind == CmdNewOrder {
			nextID++
		}
		cmds = append(cmds, c)
	}
	return cmds
}

type orderAcct struct {
	qty, filled, cancelled int64
}

// checkBook verifies structural invariants of one book.
func checkBook(t *testing.T, b *Book) {
	t.Helper()
	for _, d := range []*ladder{b.bids, b.asks} {
		if len(d.levels) != len(d.index) {
			t.Fatalf("%s: ladder/index size mismatch", b.spec.Symbol)
		}
		for i, lv := range d.levels {
			if i > 0 && !better(d.side, lv.price, d.levels[i-1].price) {
				t.Fatalf("%s: ladder out of order at %d", b.spec.Symbol, i)
			}
			if lv.count == 0 || lv.head == nil {
				t.Fatalf("%s: empty level %d left in ladder", b.spec.Symbol, lv.price)
			}
			var vis, rem int64
			n := 0
			var lastSeq uint64
			for o := lv.head; o != nil; o = o.next {
				n++
				if o.visible <= 0 || o.visible > o.Remaining() || o.Remaining() <= 0 {
					t.Fatalf("%s: order %d visible %d remaining %d", b.spec.Symbol, o.ID, o.visible, o.Remaining())
				}
				if o.seq <= lastSeq {
					t.Fatalf("%s: time priority broken at level %d", b.spec.Symbol, lv.price)
				}
				lastSeq = o.seq
				if b.orders[o.ID] != o || o.lvl != lv || o.Price != lv.price || o.Side != d.side {
					t.Fatalf("%s: order %d misfiled", b.spec.Symbol, o.ID)
				}
				vis += o.visible
				rem += o.Remaining()
			}
			if vis != lv.visible || rem != lv.remaining || n != lv.count {
				t.Fatalf("%s: level %d totals vis %d/%d rem %d/%d n %d/%d", b.spec.Symbol, lv.price, vis, lv.visible, rem, lv.remaining, n, lv.count)
			}
		}
	}
	if bb, ba := b.bids.best(), b.asks.best(); bb != nil && ba != nil && bb.price >= ba.price {
		t.Fatalf("%s: crossed book %d >= %d", b.spec.Symbol, bb.price, ba.price)
	}
}

func TestRandomInvariantsAndConservation(t *testing.T) {
	n := 300_000
	if testing.Short() {
		n = 30_000
	}
	for _, seed := range []int64{1, 2, 3} {
		e := New(nil)
		acct := map[uint64]*orderAcct{}
		var tradesSeen, haltsSeen, triggersSeen int
		for i, c := range randomCommands(seed, n) {
			ev, err := e.Apply(c)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range ev {
				switch x.Type {
				case EvAccepted:
					acct[x.OrderID] = &orderAcct{qty: x.Qty}
				case EvAmended:
					acct[x.OrderID].qty = x.Qty
				case EvTrade:
					tradesSeen++
					if x.Qty <= 0 || x.Account == x.MakerAccount {
						t.Fatalf("bad trade %+v", x)
					}
					acct[x.OrderID].filled += x.Qty
					acct[x.MakerID].filled += x.Qty
				case EvCancelled:
					acct[x.OrderID].cancelled += x.Qty
				case EvHalted:
					haltsSeen++
				case EvTriggered:
					triggersSeen++
				}
			}
			if b := e.Book(c.Symbol); b != nil && (i%97 == 0 || len(ev) > 3) {
				checkBook(t, b)
			}
		}
		live := map[uint64]int64{}
		for _, s := range e.Symbols() {
			b := e.Book(s)
			checkBook(t, b)
			for id, o := range b.orders {
				live[id] = o.Remaining()
			}
			for id, o := range b.stops.byID {
				live[id] = o.Remaining()
			}
			if len(b.stops.byID) != len(b.stops.buys)+len(b.stops.sells) {
				t.Fatalf("%s: stop index mismatch", s)
			}
		}
		for id, a := range acct {
			if a.filled > a.qty {
				t.Fatalf("seed %d order %d overfilled %+v", seed, id, a)
			}
			if rem, ok := live[id]; ok {
				if a.filled+rem != a.qty || a.cancelled != 0 {
					t.Fatalf("seed %d live order %d %+v rem %d", seed, id, a, rem)
				}
			} else if a.filled+a.cancelled != a.qty {
				t.Fatalf("seed %d finished order %d does not balance %+v", seed, id, a)
			}
		}
		if tradesSeen == 0 || haltsSeen == 0 || triggersSeen == 0 {
			t.Fatalf("seed %d did not exercise everything: trades %d halts %d triggers %d", seed, tradesSeen, haltsSeen, triggersSeen)
		}
		t.Logf("seed %d: %d commands, %d orders, %d trades, %d stop triggers, %d halts", seed, n, len(acct), tradesSeen, triggersSeen, haltsSeen)
	}
}

func eventHash(h interface{ Write([]byte) (int, error) }, ev []Event) {
	for _, x := range ev {
		b, _ := json.Marshal(x)
		h.Write(b)
	}
}

func depthHash(e *Engine) []byte {
	h := sha256.New()
	for _, s := range e.Symbols() {
		bids, asks := e.Book(s).Depth(1 << 30)
		b, _ := json.Marshal([]any{s, bids, asks, e.Book(s).Status()})
		h.Write(b)
	}
	return h.Sum(nil)
}

type memJournal struct{ cmds []Command }

func (m *memJournal) Append(c Command) error { m.cmds = append(m.cmds, c); return nil }

func TestJournalReplayIsDeterministic(t *testing.T) {
	j := &memJournal{}
	live := New(j)
	hLive := sha256.New()
	for _, c := range randomCommands(42, 100_000) {
		ev, err := live.Apply(c)
		if err != nil {
			t.Fatal(err)
		}
		eventHash(hLive, ev)
	}
	// Commands must survive a JSON round trip, as they do in the file journal.
	hReplay := sha256.New()
	replayed := New(nil)
	for _, c := range j.cmds {
		raw, _ := json.Marshal(c)
		var back Command
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatal(err)
		}
		ev, err := replayed.ApplyJournalled(back)
		if err != nil {
			t.Fatal(err)
		}
		eventHash(hReplay, ev)
	}
	if !bytes.Equal(hLive.Sum(nil), hReplay.Sum(nil)) {
		t.Fatal("replayed event stream differs from live stream")
	}
	if !bytes.Equal(depthHash(live), depthHash(replayed)) {
		t.Fatal("replayed book state differs")
	}
	if replayed.Seq() != live.Seq() {
		t.Fatalf("seq %d vs %d", replayed.Seq(), live.Seq())
	}
	gap := New(nil)
	gap.ApplyJournalled(j.cmds[0])
	if _, err := gap.ApplyJournalled(j.cmds[2]); err == nil {
		t.Fatal("sequence gap not detected")
	}
}

// TestSnapshotRestoreEquivalence restores snapshots taken mid-stream (after a JSON round trip)
// and drives the restored engine and the live engine with the same commands: every event must
// match, which proves priority, hidden iceberg quantity, stops and counters were all captured.
func TestSnapshotRestoreEquivalence(t *testing.T) {
	cmds := randomCommands(11, 120_000)
	live := New(nil)
	cuts := map[int]bool{5_000: true, 40_000: true, 90_000: true}
	var restored *Engine
	for i, c := range cmds {
		if cuts[i] {
			raw, err := json.Marshal(live.Snapshot())
			if err != nil {
				t.Fatal(err)
			}
			var snap Snapshot
			if err := json.Unmarshal(raw, &snap); err != nil {
				t.Fatal(err)
			}
			if restored, err = Restore(&snap); err != nil {
				t.Fatalf("restore at %d: %v", i, err)
			}
			if !bytes.Equal(depthHash(live), depthHash(restored)) {
				t.Fatalf("depth differs right after restore at %d", i)
			}
		}
		a, _ := live.Apply(c)
		if restored != nil {
			b, _ := restored.Apply(c)
			ha, hb := sha256.New(), sha256.New()
			eventHash(ha, a)
			eventHash(hb, b)
			if !bytes.Equal(ha.Sum(nil), hb.Sum(nil)) {
				t.Fatalf("command %d: restored engine diverged\nlive:     %+v\nrestored: %+v", i, a, b)
			}
		}
	}
	for _, s := range restored.Symbols() {
		checkBook(t, restored.Book(s))
	}
}

func TestRestoreRejectsBadSnapshots(t *testing.T) {
	live := New(nil)
	for _, c := range randomCommands(5, 3_000) {
		live.Apply(c)
	}
	good := live.Snapshot()
	if _, err := Restore(good); err != nil {
		t.Fatalf("good snapshot rejected: %v", err)
	}
	clone := func() *Snapshot {
		raw, _ := json.Marshal(good)
		var s Snapshot
		json.Unmarshal(raw, &s)
		return &s
	}
	var withBids int = -1
	for i, b := range good.Books {
		if len(b.Bids) > 1 && len(b.Asks) > 0 {
			withBids = i
			break
		}
	}
	if withBids < 0 {
		t.Fatal("fixture has no populated book")
	}
	mutations := map[string]func(*Snapshot){
		"duplicate order":   func(s *Snapshot) { s.Books[withBids].Bids[1].ID = s.Books[withBids].Bids[0].ID },
		"overfilled order":  func(s *Snapshot) { s.Books[withBids].Bids[0].Filled = s.Books[withBids].Bids[0].Qty },
		"crossed book":      func(s *Snapshot) { s.Books[withBids].Bids[0].Price = s.Books[withBids].Asks[0].Price + 1 },
		"priority reversed": func(s *Snapshot) { b := s.Books[withBids].Bids; b[0], b[1] = b[1], b[0] },
		"zero visible":      func(s *Snapshot) { s.Books[withBids].Bids[0].Visible = 0 },
		"id beyond counter": func(s *Snapshot) { s.OrderID = 0 },
		"duplicate symbol":  func(s *Snapshot) { s.Books = append(s.Books, s.Books[0]) },
	}
	for name, mutate := range mutations {
		s := clone()
		mutate(s)
		if _, err := Restore(s); err == nil {
			t.Errorf("%s: corrupted snapshot accepted", name)
		}
	}
}

// TestThroughputAndLatency proves the 10,000 orders/second target with a wide margin and
// reports per-command latency percentiles.
func TestThroughputAndLatency(t *testing.T) {
	n := 1_000_000
	if testing.Short() {
		n = 100_000
	}
	cmds := randomCommands(7, n)
	e := New(nil)
	lat := make([]time.Duration, 0, len(cmds))
	start := time.Now()
	for _, c := range cmds {
		t0 := time.Now()
		if _, err := e.Apply(c); err != nil {
			t.Fatal(err)
		}
		lat = append(lat, time.Since(t0))
	}
	elapsed := time.Since(start)
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	rate := float64(len(cmds)) / elapsed.Seconds()
	p := func(q float64) time.Duration { return lat[int(q*float64(len(lat)-1))] }
	t.Logf("%d commands in %v: %.0f commands/s; latency p50 %v p99 %v p99.9 %v max %v",
		len(cmds), elapsed.Round(time.Millisecond), rate, p(0.50), p(0.99), p(0.999), lat[len(lat)-1])
	if rate < 10_000 {
		t.Fatalf("throughput %.0f/s below 10,000/s target", rate)
	}
	if p(0.99) > time.Millisecond {
		t.Fatalf("p99 latency %v above 1ms target", p(0.99))
	}
}

func BenchmarkApply(b *testing.B) {
	cmds := randomCommands(9, 200_000)
	e := New(nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%len(cmds) == 0 && i > 0 {
			b.StopTimer()
			e = New(nil)
			b.StartTimer()
		}
		e.Apply(cmds[i%len(cmds)])
	}
}
