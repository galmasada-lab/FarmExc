package session

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

func TestParseAndSchedule(t *testing.T) {
	d, err := ParseClose("21:00")
	if err != nil || d != 21*time.Hour {
		t.Fatal(d, err)
	}
	for _, bad := range []string{"", "25:00", "9pm", "21:60"} {
		if _, err := ParseClose(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	s := &Scheduler{Close: 21 * time.Hour}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 2, h, m, 0, 0, time.UTC) }
	if got := s.Last(at(20, 59)); !got.Equal(time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)) {
		t.Fatalf("last before close: %v", got)
	}
	if got := s.Last(at(21, 0)); !got.Equal(at(21, 0)) {
		t.Fatalf("last at close: %v", got)
	}
	if got := s.Next(at(21, 0)); !got.Equal(time.Date(2026, 12, 3, 21, 0, 0, 0, time.UTC)) {
		t.Fatalf("next at close: %v", got)
	}
	if got := s.Next(at(8, 0)); !got.Equal(at(21, 0)) {
		t.Fatalf("next in the morning: %v", got)
	}
	// Israel time is irrelevant: the schedule is UTC.
	il := time.FixedZone("IST", 2*3600)
	if got := s.Last(time.Date(2026, 12, 2, 23, 30, 0, 0, il)); !got.Equal(at(21, 0)) {
		t.Fatalf("last from another zone: %v", got)
	}
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

func TestEndAllAndCatchUp(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	var listed []contracts.Contract
	for _, c := range contracts.All(clk.now(), 3) {
		if c.Product.Code == "WHT" {
			listed = append(listed, c)
		}
	}
	dir := t.TempDir()
	var mu sync.Mutex
	ended := map[string]int64{}
	cancelled := 0
	r, err := shard.Open(dir, 1, listed, refdata.Opening, shard.Options{Now: clk.now, OnCommit: func(_ int, _ *book.Engine, ap []shard.Applied) {
		mu.Lock()
		defer mu.Unlock()
		for _, a := range ap {
			for _, ev := range a.Events {
				switch ev.Type {
				case book.EvSessionEnded:
					ended[ev.Symbol] = ev.Price
				case book.EvCancelled:
					cancelled++
				}
			}
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	sh, _ := r.For("FX-WHT-H27")
	// A trade at 924 ticks ($231) and a resting DAY order.
	for _, c := range []book.Command{
		{Kind: book.CmdNewOrder, Symbol: "FX-WHT-H27", Account: "alice", Side: book.Buy, Type: book.Limit, TIF: book.GTC, Price: 924, Qty: 2},
		{Kind: book.CmdNewOrder, Symbol: "FX-WHT-H27", Account: "bob", Side: book.Sell, Type: book.Limit, TIF: book.GTC, Price: 924, Qty: 2},
		{Kind: book.CmdNewOrder, Symbol: "FX-WHT-H27", Account: "bob", Side: book.Sell, Type: book.Limit, TIF: book.DAY, Price: 930, Qty: 1},
	} {
		if _, err := sh.Submit(c); err != nil {
			t.Fatal(err)
		}
	}
	s := &Scheduler{Router: r, Dir: dir, Close: 21 * time.Hour, Now: clk.now}
	// First start on a new data directory: only records the latest close.
	if ran, err := s.CatchUp(); err != nil || ran {
		t.Fatalf("first catch-up ran=%v err=%v", ran, err)
	}
	if ran, _ := s.CatchUp(); ran {
		t.Fatal("ran twice for the same close")
	}
	clk.set(time.Date(2026, 12, 2, 21, 0, 1, 0, time.UTC)) // the close passes while stopped
	ran, err := s.CatchUp()
	if err != nil || !ran {
		t.Fatalf("missed close not run: %v %v", ran, err)
	}
	mu.Lock()
	if len(ended) != len(r.Symbols()) || ended["FX-WHT-H27"] != 924 || cancelled != 1 {
		t.Fatalf("ended %v cancelled %d", ended, cancelled)
	}
	if ended["FX-WHT-SPOT"] != 920 { // never traded: previous settlement ($230)
		t.Fatalf("spot settlement %d", ended["FX-WHT-SPOT"])
	}
	mu.Unlock()
	if ran, _ := s.CatchUp(); ran {
		t.Fatal("close ran again")
	}
	if _, err := os.Stat(filepath.Join(dir, "session.json")); err != nil {
		t.Fatal(err)
	}
	var settle int64
	sh.Read(func(e *book.Engine) { settle, _ = e.Book("FX-WHT-H27").Settlement() })
	if settle != 924 {
		t.Fatalf("engine settlement %d", settle)
	}
	// Run fires at the next close (the clock is moved to it and the timer is short).
	clk.set(time.Date(2026, 12, 3, 20, 59, 59, 999_000_000, time.UTC))
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { s.Run(stop, func(err error) { t.Error(err) }); close(done) }()
	time.Sleep(20 * time.Millisecond)
	clk.set(time.Date(2026, 12, 3, 21, 0, 0, 0, time.UTC))
	deadline := time.Now().Add(5 * time.Second)
	for {
		st, _, _ := s.load()
		if st.LastClose.Equal(time.Date(2026, 12, 3, 21, 0, 0, 0, time.UTC)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduled close did not run")
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(stop)
	<-done
}
