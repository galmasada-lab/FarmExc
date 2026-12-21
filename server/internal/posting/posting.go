// Package posting moves committed engine trades into the PostgreSQL ledger.
//
// The engine journal is the record of truth for trades; the ledger follows it. Each shard has
// a queue fed by the shard's commit hook (after the batch is fsynced) and a worker that posts
// everything queued in one transaction, advancing the shard's ledger cursor. If the database is
// unavailable the worker retries and the queue grows; if the process stops first, CatchUp
// replays the journal from the ledger cursor on the next start. Posting is idempotent per trade,
// so overlaps are harmless.
package posting

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/engine/journal"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// Fills converts the trades among applied commands into ledger fills.
func Fills(shardID int, applied []shard.Applied) ([]ledger.Fill, error) {
	fs, _, err := Items(shardID, applied)
	return fs, err
}

// Items converts applied commands into ledger fills and futures session-end settlements.
func Items(shardID int, applied []shard.Applied) ([]ledger.Fill, []ledger.Settle, error) {
	var fills []ledger.Fill
	var settles []ledger.Settle
	for _, a := range applied {
		for _, ev := range a.Events {
			switch {
			case ev.Type == book.EvTrade:
				f, err := fill(shardID, a.Cmd, ev)
				if err != nil {
					return nil, nil, err
				}
				fills = append(fills, f)
			case ev.Type == book.EvSessionEnded && ev.Price > 0:
				k, err := contracts.ParseSymbol(ev.Symbol)
				if err != nil {
					return nil, nil, err
				}
				if k.IsSpot() {
					continue // spot settles physically through escrow (ARCHITECTURE.md §6)
				}
				settles = append(settles, ledger.Settle{Shard: shardID, Seq: a.Cmd.Seq, TSNanos: a.Cmd.TS, Symbol: ev.Symbol,
					PriceCents: k.Product.ToCents(ev.Price), Size: k.Product.Size, Method: ev.Reason})
			}
		}
	}
	return fills, settles, nil
}

func fill(shardID int, c book.Command, ev book.Event) (ledger.Fill, error) {
	k, err := contracts.ParseSymbol(ev.Symbol)
	if err != nil {
		return ledger.Fill{}, fmt.Errorf("trade %d: %w", ev.TradeID, err)
	}
	p := k.Product
	return ledger.Fill{
		Shard: shardID, TradeID: ev.TradeID, Seq: c.Seq, TSNanos: c.TS, Symbol: ev.Symbol,
		PriceCents: p.ToCents(ev.Price), Qty: ev.Qty, Taker: ev.Account, Maker: ev.MakerAccount,
		TakerSide: ev.TakerSide.String(), NotionalCents: p.NotionalCents(ev.Price, ev.Qty), Spot: k.IsSpot(),
	}, nil
}

type batch struct {
	upTo    uint64
	fills   []ledger.Fill
	settles []ledger.Settle
}

type queue struct {
	mu      sync.Mutex
	pending []batch
	wake    chan struct{}
	posted  uint64 // highest sequence posted
	queued  uint64 // highest sequence queued
}

// Poster posts trades from every shard.
type Poster struct {
	L       *ledger.Ledger
	Retry   time.Duration // wait after a failed post (default 1 s)
	Timeout time.Duration // limit for one posting transaction (default 30 s)
	qs      []*queue
	started bool
	stop    chan struct{}
	wg      sync.WaitGroup

	errMu   sync.Mutex
	lastErr error
}

// New creates a poster for n shards. Commits are queued from the start; nothing is written until
// Start, so CatchUp can post older trades first and the cursor never skips ahead of them.
func New(l *ledger.Ledger, n int) *Poster {
	p := &Poster{L: l, Retry: time.Second, Timeout: 30 * time.Second, stop: make(chan struct{})}
	for i := 0; i < n; i++ {
		p.qs = append(p.qs, &queue{wake: make(chan struct{}, 1)})
	}
	return p
}

// OnCommit is the shard hook (runs on the shard goroutine after the batch is durable).
func (p *Poster) OnCommit(shardID int, _ *book.Engine, applied []shard.Applied) {
	if len(applied) == 0 {
		return
	}
	fills, settles, err := Items(shardID, applied)
	if err != nil { // unknown symbol: cannot happen for listed instruments; keep the cursor honest
		p.setErr(err)
		return
	}
	q := p.qs[shardID]
	up := applied[len(applied)-1].Cmd.Seq
	q.mu.Lock()
	q.pending = append(q.pending, batch{upTo: up, fills: fills, settles: settles})
	q.queued = up
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (p *Poster) setErr(err error) {
	p.errMu.Lock()
	p.lastErr = err
	p.errMu.Unlock()
}

// Err returns the last posting error, or nil once posting has succeeded again.
func (p *Poster) Err() error {
	p.errMu.Lock()
	defer p.errMu.Unlock()
	return p.lastErr
}

// Lag returns, per shard, how many engine sequences are queued but not yet posted.
func (p *Poster) Lag() []uint64 {
	out := make([]uint64, len(p.qs))
	for i, q := range p.qs {
		q.mu.Lock()
		if q.queued > q.posted {
			out[i] = q.queued - q.posted
		}
		q.mu.Unlock()
	}
	return out
}

// Start launches one worker per shard.
func (p *Poster) Start() {
	if p.started {
		return
	}
	p.started = true
	for i := range p.qs {
		p.wg.Add(1)
		go p.worker(i)
	}
}

const maxFillsPerTx = 5000

func (p *Poster) worker(id int) {
	defer p.wg.Done()
	q := p.qs[id]
	for {
		q.mu.Lock()
		var take []batch
		n := 0
		for len(q.pending) > 0 && (n == 0 || n+len(q.pending[0].fills) <= maxFillsPerTx) {
			n += len(q.pending[0].fills)
			take = append(take, q.pending[0])
			q.pending = q.pending[1:]
		}
		if len(q.pending) == 0 {
			q.pending = nil // let the backing array go
		}
		q.mu.Unlock()
		if len(take) == 0 {
			select {
			case <-q.wake:
				continue
			case <-p.stop:
				return
			}
		}
		var fills []ledger.Fill
		var settles []ledger.Settle
		for _, b := range take {
			fills = append(fills, b.fills...)
			settles = append(settles, b.settles...)
		}
		upTo := take[len(take)-1].upTo
		for {
			ctx, cancel := context.WithTimeout(context.Background(), p.Timeout)
			err := p.L.PostBatch(ctx, id, upTo, fills, settles)
			cancel()
			if err == nil {
				p.setErr(nil)
				q.mu.Lock()
				q.posted = upTo
				q.mu.Unlock()
				break
			}
			p.setErr(fmt.Errorf("ledger posting (shard %d): %w", id, err))
			select {
			case <-time.After(p.Retry):
			case <-p.stop:
				return // unposted trades are recovered from the journal by CatchUp on next start
			}
		}
	}
}

// Flush waits until everything queued so far is posted, or ctx ends.
func (p *Poster) Flush(ctx context.Context) error {
	want := make([]uint64, len(p.qs))
	for i, q := range p.qs {
		q.mu.Lock()
		want[i] = q.queued
		q.mu.Unlock()
	}
	for {
		done := true
		for i, q := range p.qs {
			q.mu.Lock()
			if q.posted < want[i] {
				done = false
			}
			q.mu.Unlock()
		}
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			if err := p.Err(); err != nil {
				return fmt.Errorf("%w (last error: %v)", ctx.Err(), err)
			}
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// Close stops the workers after trying to flush for up to wait.
func (p *Poster) Close(wait time.Duration) error {
	var err error
	if p.started {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		err = p.Flush(ctx)
		cancel()
	}
	select {
	case <-p.stop:
	default:
		close(p.stop)
	}
	p.wg.Wait()
	return err
}

// CatchUp posts every trade a shard journalled after the shard's ledger cursor, by replaying
// its journal into a scratch engine (from the snapshot when the snapshot is not newer than the
// cursor). Call it after shard.Open and before Start and before serving requests. It returns the
// number of trades found in the replayed range.
func CatchUp(ctx context.Context, l *ledger.Ledger, r *shard.Router) (int, error) {
	total := 0
	for _, s := range r.Shards {
		cursor, err := l.Cursor(ctx, s.ID)
		if err != nil {
			return total, err
		}
		var head uint64
		if err := s.Read(func(e *book.Engine) { head = e.Seq() }); err != nil {
			return total, err
		}
		if head <= cursor {
			continue
		}
		fills, settles, err := replay(s.Dir(), s.ID, cursor, head)
		if err != nil {
			return total, fmt.Errorf("shard %d catch-up: %w", s.ID, err)
		}
		for i := 0; i < len(fills) || i == 0; i += maxFillsPerTx {
			end := min(i+maxFillsPerTx, len(fills))
			upTo := head
			if end < len(fills) {
				upTo = fills[end-1].Seq
			}
			var chunk []ledger.Settle // settlements up to this chunk's cursor not yet posted
			for len(settles) > 0 && settles[0].Seq <= upTo {
				chunk = append(chunk, settles[0])
				settles = settles[1:]
			}
			if err := l.PostBatch(ctx, s.ID, upTo, fills[i:end], chunk); err != nil {
				return total, fmt.Errorf("shard %d catch-up: %w", s.ID, err)
			}
		}
		total += len(fills)
	}
	return total, nil
}

// replay returns the fills and settlements produced by journal commands with cursor < seq <= head.
func replay(dir string, shardID int, cursor, head uint64) ([]ledger.Fill, []ledger.Settle, error) {
	e := book.New(nil)
	from := uint64(0)
	snap, _, err := journal.LoadSnapshot(dir)
	if err != nil {
		return nil, nil, err
	}
	if snap != nil && snap.Seq <= cursor {
		if e, err = book.Restore(snap); err != nil {
			return nil, nil, err
		}
		from = snap.Seq
	}
	var fills []ledger.Fill
	var settles []ledger.Settle
	stopErr := errors.New("stop")
	_, err = journal.Read(journal.Path(dir), from, func(c book.Command) error {
		if c.Seq > head {
			return stopErr
		}
		ev, err := e.ApplyJournalled(c)
		if err != nil {
			return err
		}
		if c.Seq <= cursor {
			return nil
		}
		fs, ss, err := Items(shardID, []shard.Applied{{Cmd: c, Events: ev}})
		fills = append(fills, fs...)
		settles = append(settles, ss...)
		return err
	}, nil)
	if err != nil && !errors.Is(err, stopErr) {
		return nil, nil, err
	}
	return fills, settles, nil
}
