package journal

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
)

func commands(seed int64, n int) []book.Command {
	r := rand.New(rand.NewSource(seed))
	specs := []book.Spec{
		{Symbol: "FX-WHT", MarketProtection: 15},
		{Symbol: "FX-KCA", Algo: book.ProRata, MarketProtection: 15},
		{Symbol: "FX-SOY", PriceLimit: 60, DynamicBand: 25, Settlement: 1000},
	}
	var out []book.Command
	for i := range specs {
		s := specs[i]
		out = append(out, book.Command{Kind: book.CmdAddInstrument, Symbol: s.Symbol, Spec: &s})
	}
	var ids uint64
	for len(out) < n {
		sym := specs[r.Intn(len(specs))].Symbol
		side := book.Buy
		if r.Intn(2) == 0 {
			side = book.Sell
		}
		px := int64(1000+r.Intn(41)-20) - int64(side)*int64(r.Intn(6))
		c := book.Command{Symbol: sym, Account: []string{"a", "b", "c", "d", "e"}[r.Intn(5)], Side: side}
		switch p := r.Intn(100); {
		case p < 60:
			c.Kind, c.Type, c.Price, c.Qty = book.CmdNewOrder, book.Limit, px, int64(1+r.Intn(50))
			c.TIF = []book.TIF{book.GTC, book.GTC, book.DAY, book.IOC}[r.Intn(4)]
			if c.TIF != book.IOC && r.Intn(6) == 0 {
				c.Display = 1 + int64(r.Intn(int(c.Qty)))
			}
		case p < 70:
			c.Kind, c.Type, c.Qty = book.CmdNewOrder, book.Market, int64(1+r.Intn(40))
		case p < 78:
			c.Kind, c.Type, c.Qty, c.StopPrice = book.CmdNewOrder, book.Stop, int64(1+r.Intn(30)), 1000+int64(side)*int64(r.Intn(25))
		case p < 92:
			c.Kind = book.CmdCancel
			if ids > 0 {
				c.OrderID = 1 + uint64(r.Int63n(int64(ids)))
			}
		case p < 98:
			c.Kind, c.Price, c.Qty = book.CmdReplace, px, int64(1+r.Intn(60))
			if ids > 0 {
				c.OrderID = 1 + uint64(r.Int63n(int64(ids)))
			}
		case p < 99:
			c.Kind, c.Settlement = book.CmdEndSession, 1000
		default:
			c.Kind, c.Price = book.CmdResume, 1000
		}
		if c.Kind == book.CmdNewOrder {
			ids++
		}
		out = append(out, c)
	}
	return out
}

func stateJSON(t *testing.T, e *book.Engine) []byte {
	t.Helper()
	b, err := json.Marshal(e.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustRecover(t *testing.T, dir string, opts Options) (*book.Engine, *Writer, Recovered) {
	t.Helper()
	e, w, rep, err := Recover(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	return e, w, rep
}

func TestWriteCloseRecoverMatchesLive(t *testing.T) {
	dir := t.TempDir()
	e, w, _ := mustRecover(t, dir, Options{SyncEvery: 256})
	cmds := commands(1, 40_000)
	for _, c := range cmds {
		if _, err := e.Apply(c); err != nil {
			t.Fatal(err)
		}
	}
	want := stateJSON(t, e)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got := w.SyncCount(); got < len(cmds)/256 || got > len(cmds)/256+2 {
		t.Fatalf("fsync batching: %d syncs for %d records at SyncEvery=256", got, len(cmds))
	}
	r, w2, rep := mustRecover(t, dir, Options{})
	defer w2.Close()
	if rep.Replayed != len(cmds) || rep.FromSnapshot != 0 || rep.TornTail {
		t.Fatalf("report %+v", rep)
	}
	if !bytes.Equal(want, stateJSON(t, r)) {
		t.Fatal("recovered state differs from live state")
	}
}

func TestCheckpointThenRecoverReplaysOnlyTail(t *testing.T) {
	dir := t.TempDir()
	e, w, _ := mustRecover(t, dir, Options{SyncEvery: 1000})
	cmds := commands(2, 30_000)
	for i, c := range cmds {
		if i == 20_000 {
			if err := Checkpoint(dir, e, w); err != nil {
				t.Fatal(err)
			}
		}
		e.Apply(c)
	}
	want := stateJSON(t, e)
	w.Close()
	r, w2, rep := mustRecover(t, dir, Options{})
	if rep.FromSnapshot != 20_000 || rep.Replayed != 10_000 {
		t.Fatalf("report %+v", rep)
	}
	if !bytes.Equal(want, stateJSON(t, r)) {
		t.Fatal("snapshot + tail differs from live state")
	}
	// The recovered engine keeps journalling and recovers again.
	for _, c := range commands(3, 2_000)[3:] {
		r.Apply(c)
	}
	want2 := stateJSON(t, r)
	w2.Close()
	r2, w3, _ := mustRecover(t, dir, Options{})
	defer w3.Close()
	if !bytes.Equal(want2, stateJSON(t, r2)) {
		t.Fatal("second recovery differs")
	}
}

func TestTornTailIsDroppedAndJournalContinues(t *testing.T) {
	dir := t.TempDir()
	e, w, _ := mustRecover(t, dir, Options{})
	for _, c := range commands(4, 5_000) {
		e.Apply(c)
	}
	want := stateJSON(t, e)
	w.Close()
	f, _ := os.OpenFile(filepath.Join(dir, journalFile), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"h":"abc","c":{"k":2,"q":5001,"s":"FX-W`) // crash mid-record
	f.Close()

	r, w2, rep := mustRecover(t, dir, Options{})
	if !rep.TornTail {
		t.Fatal("torn tail not reported")
	}
	if !bytes.Equal(want, stateJSON(t, r)) {
		t.Fatal("state after torn tail differs")
	}
	if _, err := r.Apply(book.Command{Kind: book.CmdNewOrder, Symbol: "FX-WHT", Account: "z", Side: book.Buy, Type: book.Limit, TIF: book.GTC, Price: 900, Qty: 1}); err != nil {
		t.Fatal(err)
	}
	w2.Close()
	_, w3, rep3 := mustRecover(t, dir, Options{})
	defer w3.Close()
	if rep3.TornTail || rep3.Replayed != 5_001 {
		t.Fatalf("journal not repaired: %+v", rep3)
	}
}

func TestTamperingIsDetected(t *testing.T) {
	build := func(t *testing.T) (string, [][]byte) {
		dir := t.TempDir()
		e, w, _ := mustRecover(t, dir, Options{})
		for _, c := range commands(5, 3_000) {
			e.Apply(c)
		}
		w.Close()
		raw, _ := os.ReadFile(filepath.Join(dir, journalFile))
		return dir, bytes.SplitAfter(raw, []byte{'\n'})
	}
	write := func(dir string, lines [][]byte) {
		os.WriteFile(filepath.Join(dir, journalFile), bytes.Join(lines, nil), 0o640)
	}
	t.Run("edited", func(t *testing.T) {
		dir, lines := build(t)
		lines[1500] = bytes.Replace(lines[1500], []byte(`"q":1501`), []byte(`"q":1501,"a":"thief"`), 1)
		write(dir, lines)
		if _, _, _, err := Recover(dir, Options{}); !errors.Is(err, ErrTampered) {
			t.Fatalf("edit not detected: %v", err)
		}
	})
	t.Run("removed", func(t *testing.T) {
		dir, lines := build(t)
		write(dir, append(append([][]byte{}, lines[:700]...), lines[701:]...))
		if _, _, _, err := Recover(dir, Options{}); !errors.Is(err, ErrTampered) {
			t.Fatalf("removal not detected: %v", err)
		}
	})
	t.Run("swapped", func(t *testing.T) {
		dir, lines := build(t)
		lines[10], lines[11] = lines[11], lines[10]
		write(dir, lines)
		if _, _, _, err := Recover(dir, Options{}); !errors.Is(err, ErrTampered) {
			t.Fatalf("reorder not detected: %v", err)
		}
	})
}

func TestSnapshotMustMatchJournal(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	ea, wa, _ := mustRecover(t, dirA, Options{})
	eb, wb, _ := mustRecover(t, dirB, Options{})
	for _, c := range commands(6, 2_000) {
		ea.Apply(c)
	}
	for _, c := range commands(7, 2_000) {
		eb.Apply(c)
	}
	if err := Checkpoint(dirA, ea, wa); err != nil {
		t.Fatal(err)
	}
	wa.Close()
	wb.Close()
	raw, _ := os.ReadFile(filepath.Join(dirA, snapshotFile))
	os.WriteFile(filepath.Join(dirB, snapshotFile), raw, 0o640)
	if _, _, _, err := Recover(dirB, Options{}); err == nil {
		t.Fatal("foreign snapshot accepted")
	}
	// Corrupt snapshot body.
	os.WriteFile(filepath.Join(dirA, snapshotFile), bytes.Replace(raw, []byte(`"seq":2000`), []byte(`"seq":1999`), 1), 0o640)
	if _, _, _, err := Recover(dirA, Options{}); err == nil {
		t.Fatal("corrupted snapshot accepted")
	}
}

func TestJournalledThroughput(t *testing.T) {
	dir := t.TempDir()
	e, w, _ := mustRecover(t, dir, Options{SyncEvery: 1000})
	cmds := commands(8, 200_000)
	start := time.Now()
	for _, c := range cmds {
		if _, err := e.Apply(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	rate := float64(len(cmds)) / time.Since(start).Seconds()
	t.Logf("%d journalled commands with fsync every 1000: %.0f commands/s, %d fsyncs", len(cmds), rate, w.SyncCount())
	if rate < 10_000 {
		t.Fatalf("journalled throughput %.0f/s below 10,000/s", rate)
	}
}
