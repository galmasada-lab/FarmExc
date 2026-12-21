// Package shard runs matching engines in goroutines. Each shard owns one engine, one journal
// directory and one goroutine; instruments are assigned to shards by product, so a product's
// contracts (and later its calendar spreads) always share a sequencer.
//
// Group commit: a shard takes every request waiting in its queue, applies the writes (each is
// journalled before it is applied), fsyncs the journal once, and only then answers. An answered
// order is therefore always durable (ARCHITECTURE.md §3).
package shard

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/engine/journal"
)

var (
	// ErrClosed is returned for requests made after Close.
	ErrClosed = errors.New("shard closed")
	// ErrUnknownSymbol is returned for symbols no shard lists.
	ErrUnknownSymbol = errors.New("unknown instrument")
)

// maxBatch bounds one group commit.
const maxBatch = 512

type request struct {
	cmd    book.Command
	read   func(*book.Engine)
	events []book.Event
	err    error
	done   chan struct{}
}

// Shard is one engine goroutine.
type Shard struct {
	ID        int
	dir       string
	reqs      chan *request
	quit      chan struct{}
	stopped   chan struct{}
	eng       *book.Engine
	w         *journal.Writer
	failed    error
	every     uint64
	lastCkpt  uint64
	now       func() time.Time
	onCommit  func(int, *book.Engine, []Applied)
	applied   []Applied
	closeErr  error
	Recovered journal.Recovered
}

// Applied is one command (with its sequence and timestamp) and the events it produced.
type Applied struct {
	Cmd    book.Command
	Events []book.Event
}

// Options for shards.
type Options struct {
	CheckpointEvery uint64           // snapshot after this many commands (0 = 50,000)
	Now             func() time.Time // clock for command timestamps
	// OnCommit, if set, runs on the shard goroutine after each batch is durable and before any
	// read in that batch, so market data derived from it is never ahead of the journal.
	OnCommit func(shardID int, e *book.Engine, applied []Applied)
}

func openShard(dir string, id int, o Options) (*Shard, error) {
	eng, w, rep, err := journal.Recover(dir, journal.Options{})
	if err != nil {
		return nil, fmt.Errorf("shard %d: %w", id, err)
	}
	s := &Shard{ID: id, dir: dir, reqs: make(chan *request, 4096), quit: make(chan struct{}), stopped: make(chan struct{}),
		eng: eng, w: w, every: o.CheckpointEvery, lastCkpt: eng.Seq(), now: o.Now, onCommit: o.OnCommit, Recovered: rep}
	go s.loop()
	return s, nil
}

func (s *Shard) loop() {
	defer close(s.stopped)
	batch := make([]*request, 0, maxBatch)
	for {
		select {
		case r := <-s.reqs:
			batch = append(batch[:0], r)
		drain:
			for len(batch) < maxBatch {
				select {
				case r := <-s.reqs:
					batch = append(batch, r)
				default:
					break drain
				}
			}
			s.process(batch)
		case <-s.quit:
			for {
				select {
				case r := <-s.reqs:
					s.process([]*request{r})
				default:
					s.closeErr = s.shutdown()
					return
				}
			}
		}
	}
}

func (s *Shard) process(batch []*request) {
	wrote := false
	s.applied = s.applied[:0]
	for _, r := range batch {
		if r.read != nil {
			continue
		}
		if s.failed != nil {
			r.err = s.failed
			continue
		}
		r.cmd.TS = s.now().UnixNano()
		r.events, r.err = s.eng.Apply(r.cmd)
		if r.err != nil {
			s.failed = fmt.Errorf("shard %d journal failure, restart required: %w", s.ID, r.err)
			r.err = s.failed
			continue
		}
		wrote = true
		r.cmd.Seq = s.eng.Seq()
		s.applied = append(s.applied, Applied{Cmd: r.cmd, Events: r.events})
	}
	if wrote {
		if err := s.w.Sync(); err != nil {
			s.failed = fmt.Errorf("shard %d journal sync failure, restart required: %w", s.ID, err)
			for _, r := range batch {
				if r.read == nil {
					r.events, r.err = nil, s.failed
				}
			}
		} else if s.onCommit != nil && len(s.applied) > 0 {
			s.onCommit(s.ID, s.eng, s.applied)
		}
	}
	// Reads run after the batch is durable, so they never show unacknowledged state.
	for _, r := range batch {
		if r.read != nil {
			r.read(s.eng)
		}
	}
	for _, r := range batch {
		close(r.done)
	}
	if s.failed == nil && s.eng.Seq()-s.lastCkpt >= s.every {
		if err := journal.Checkpoint(s.dir, s.eng, s.w); err == nil {
			s.lastCkpt = s.eng.Seq()
		}
	}
}

func (s *Shard) shutdown() error {
	var err error
	if s.failed == nil && s.eng.Seq() > s.lastCkpt {
		err = journal.Checkpoint(s.dir, s.eng, s.w)
	}
	if cerr := s.w.Close(); err == nil {
		err = cerr
	}
	return err
}

func (s *Shard) do(r *request) error {
	r.done = make(chan struct{})
	select {
	case s.reqs <- r:
	case <-s.stopped:
		return ErrClosed
	}
	select {
	case <-r.done:
		return nil
	case <-s.stopped:
		select {
		case <-r.done: // finished just before the loop stopped
			return nil
		default:
			return ErrClosed
		}
	}
}

// Dir is the shard's journal directory.
func (s *Shard) Dir() string { return s.dir }

// Submit journals and applies one command; it returns after the command is durable.
func (s *Shard) Submit(c book.Command) ([]book.Event, error) {
	r := &request{cmd: c}
	if err := s.do(r); err != nil {
		return nil, err
	}
	return r.events, r.err
}

// Read runs fn on the shard goroutine. fn must not keep references to engine state.
func (s *Shard) Read(fn func(*book.Engine)) error {
	return s.do(&request{read: fn})
}

// Router assigns instruments to shards.
type Router struct {
	Shards []*Shard
	Layout *Layout
	mu     sync.RWMutex // guards bySym (List adds contracts while the server runs)
	bySym  map[string]*Shard
	lock   *os.File
}

// Layout is the persisted assignment of products to shards (dir/layout.json). It never changes
// for a product once written, so journals always replay on the shard that wrote them.
type Layout struct {
	Shards   int            `json:"shards"`
	Products map[string]int `json:"products"`
}

func loadLayout(dir string, n int) (*Layout, error) {
	b, err := os.ReadFile(filepath.Join(dir, "layout.json"))
	if errors.Is(err, os.ErrNotExist) {
		return &Layout{Shards: n, Products: map[string]int{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var l Layout
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, fmt.Errorf("layout.json: %w", err)
	}
	if l.Shards != n {
		return nil, fmt.Errorf("data directory was created with %d shards; refusing to start with %d", l.Shards, n)
	}
	for code, i := range l.Products {
		if i < 0 || i >= n {
			return nil, fmt.Errorf("layout.json: product %s on shard %d of %d", code, i, n)
		}
	}
	return &l, nil
}

// assign places new products on the shard with the fewest products (lowest index on ties).
func (l *Layout) assign(listed []contracts.Contract) (changed bool) {
	load := make([]int, l.Shards)
	for _, i := range l.Products {
		load[i]++
	}
	for _, c := range listed {
		if _, ok := l.Products[c.Product.Code]; ok {
			continue
		}
		// Products of one spread family share a shard so spread orders execute atomically
		// (contracts.Family). Layouts written before 21 Dec 2026 keep their assignment.
		if i, ok := l.familyShard(c.Product.Code); ok {
			l.Products[c.Product.Code] = i
			load[i]++
			changed = true
			continue
		}
		best := 0
		for i := range load {
			if load[i] < load[best] {
				best = i
			}
		}
		l.Products[c.Product.Code] = best
		load[best]++
		changed = true
	}
	return changed
}

func (l *Layout) familyShard(code string) (int, bool) {
	fam := contracts.Family(code)
	for other, i := range l.Products {
		if other != code && contracts.Family(other) == fam {
			return i, true
		}
	}
	return 0, false
}

// SameShard reports whether two products' books are in one engine.
func (r *Router) SameShard(a, b string) bool {
	i, ok1 := r.Layout.Products[a]
	j, ok2 := r.Layout.Products[b]
	return ok1 && ok2 && i == j
}

func (l *Layout) save(dir string) error {
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "layout.json.tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, "layout.json")); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Open recovers n shards under dir and lists every contract from listed that is not yet in its
// shard, using opening(c) as the initial settlement price in cents. Products are assigned to
// shards in dir/layout.json; the shard count must not change for an existing data directory.
func Open(dir string, n int, listed []contracts.Contract, opening func(contracts.Contract) int64, o Options) (*Router, error) {
	if n < 1 || n > 64 {
		return nil, fmt.Errorf("shard count %d out of range 1..64", n)
	}
	if o.CheckpointEvery == 0 {
		o.CheckpointEvery = 50_000
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "LOCK"), os.O_RDWR|os.O_CREATE, 0o640)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("data directory %s is in use by another farmexcd: %w", dir, err)
	}
	layout, err := loadLayout(dir, n)
	if err == nil && layout.assign(listed) {
		err = layout.save(dir)
	}
	if err != nil {
		lock.Close()
		return nil, err
	}

	r := &Router{bySym: make(map[string]*Shard), Layout: layout, lock: lock}
	for i := 0; i < n; i++ {
		s, err := openShard(filepath.Join(dir, fmt.Sprintf("shard-%02d", i)), i, o)
		if err != nil {
			r.Close()
			return nil, err
		}
		r.Shards = append(r.Shards, s)
	}
	for _, s := range r.Shards {
		var syms []string
		if err := s.Read(func(e *book.Engine) { syms = e.Symbols() }); err != nil {
			r.Close()
			return nil, err
		}
		for _, sym := range syms {
			r.bySym[sym] = s
		}
	}
	for _, c := range listed {
		if r.bySym[c.Symbol] != nil {
			continue
		}
		spec, err := c.Spec(opening(c))
		if err != nil {
			r.Close()
			return nil, err
		}
		s := r.Shards[layout.Products[c.Product.Code]]
		ev, err := s.Submit(book.Command{Kind: book.CmdAddInstrument, Symbol: c.Symbol, Spec: &spec})
		if err != nil {
			r.Close()
			return nil, err
		}
		if len(ev) != 1 || ev[0].Type != book.EvInstrumentAdded {
			r.Close()
			return nil, fmt.Errorf("listing %s: %+v", c.Symbol, ev)
		}
		r.bySym[c.Symbol] = s
	}
	return r, nil
}

// For returns the shard that owns symbol.
func (r *Router) For(symbol string) (*Shard, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if s := r.bySym[symbol]; s != nil {
		return s, nil
	}
	return nil, ErrUnknownSymbol
}

// Symbols lists every instrument known to the router.
func (r *Router) Symbols() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.bySym))
	for s := range r.bySym {
		out = append(out, s)
	}
	return out
}

// ErrListed: the contract is already listed.
var ErrListed = errors.New("contract already listed")

// List adds a contract while the server runs (the operator's contract wizard). The listing is an
// engine command, journalled like every order, so it survives restarts. The product must already
// be assigned to a shard (every product is, from the first start).
func (r *Router) List(c contracts.Contract, settlementCents int64) error {
	spec, err := c.Spec(settlementCents)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.bySym[c.Symbol] != nil {
		return ErrListed
	}
	idx, ok := r.Layout.Products[c.Product.Code]
	if !ok || idx < 0 || idx >= len(r.Shards) {
		return fmt.Errorf("product %s has no shard", c.Product.Code)
	}
	s := r.Shards[idx]
	ev, err := s.Submit(book.Command{Kind: book.CmdAddInstrument, Symbol: c.Symbol, Spec: &spec})
	if err != nil {
		return err
	}
	if len(ev) != 1 || ev[0].Type != book.EvInstrumentAdded {
		return fmt.Errorf("listing %s: %+v", c.Symbol, ev)
	}
	r.bySym[c.Symbol] = s
	return nil
}

// Close stops every shard, checkpointing each, and returns the first error.
func (r *Router) Close() error {
	var first error
	for _, s := range r.Shards {
		select {
		case <-s.stopped:
			continue
		default:
		}
		close(s.quit)
		<-s.stopped
		if s.closeErr != nil && first == nil {
			first = s.closeErr
		}
	}
	if r.lock != nil {
		r.lock.Close() // releases the flock
		r.lock = nil
	}
	return first
}
