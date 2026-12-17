package anchor

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
)

//go:embed schema.sql
var schema string

// MaxLeaves bounds one batch; the rest wait for the next run.
const MaxLeaves = 20000

// ErrNotFound: nothing anchored for that reference (yet).
var ErrNotFound = errors.New("anchor: not anchored yet")

// Source lists the current digests of one kind of record.
type Source func(ctx context.Context) ([]Leaf, error)

// Stamper is the timestamping service (Calendars; tests use a fake).
type Stamper interface {
	Stamp(ctx context.Context, digest [32]byte) (*Timestamp, []string, error)
	Upgrade(ctx context.Context, t *Timestamp, digest [32]byte) (bool, error)
}

// Service batches leaves, stamps their root and serves proofs.
type Service struct {
	DB *sql.DB
	// Stamper nil = anchoring off: proofs already made are still served.
	Stamper Stamper
	Sources []Source
	Now     func() time.Time
	Log     *slog.Logger
	// Calendars, shown on the status page.
	Calendars []string
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Init creates the tables.
func (s *Service) Init(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("anchor schema: %w", err)
	}
	return nil
}

// Batch is one stamped root.
type Batch struct {
	ID            int64    `json:"id"`
	Root          string   `json:"root"`
	Leaves        int      `json:"leaves"`
	Calendars     []string `json:"calendars"`
	Status        string   `json:"status"` // pending: calendars promised; confirmed: in a Bitcoin block
	BitcoinHeight int64    `json:"bitcoinHeight,omitempty"`
	CreatedMs     int64    `json:"createdMs"`
	ConfirmedMs   int64    `json:"confirmedMs,omitempty"`
}

// Proof links one record's digest to a stamped root.
type Proof struct {
	Leaf     Leaf   `json:"leaf"`
	LeafHash string `json:"leafHash"`
	Path     []Step `json:"path"`
	Batch    Batch  `json:"batch"`
	// OTS is the .ots file of the root, base64 in JSON.
	OTS []byte `json:"ots"`
}

// RunOnce anchors every leaf not anchored yet, then upgrades pending batches. It returns the new
// batch (nil if there was nothing new).
func (s *Service) RunOnce(ctx context.Context) (*Batch, error) {
	if s.Stamper == nil {
		return nil, nil
	}
	b, err := s.stampNew(ctx)
	if uerr := s.upgrade(ctx); uerr != nil {
		s.log().Warn("anchor upgrade", "err", uerr)
	}
	return b, err
}

func (s *Service) stampNew(ctx context.Context) (*Batch, error) {
	var all []Leaf
	for _, src := range s.Sources {
		ls, err := src(ctx)
		if err != nil {
			return nil, err
		}
		all = append(all, ls...)
	}
	fresh, err := s.unanchored(ctx, all)
	if err != nil || len(fresh) == 0 {
		return nil, err
	}
	if len(fresh) > MaxLeaves {
		fresh = fresh[:MaxLeaves]
	}
	hashes := make([][32]byte, len(fresh))
	for i, l := range fresh {
		hashes[i] = l.Hash()
	}
	root, _ := Tree(hashes, -1)
	ts, used, err := s.Stamper.Stamp(ctx, root)
	if err != nil {
		return nil, err
	}
	cal, _ := json.Marshal(used)
	now := s.now().UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	b := Batch{Root: hex.EncodeToString(root[:]), Leaves: len(fresh), Calendars: used, Status: "pending", CreatedMs: now}
	if err := tx.QueryRowContext(ctx, `INSERT INTO anchor_batches (root, leaves, calendars, ots, status, created_ms)
		VALUES ($1, $2, $3, $4, 'pending', $5) RETURNING id`, b.Root, b.Leaves, cal, ts.Bytes(), now).Scan(&b.ID); err != nil {
		return nil, err
	}
	for i, l := range fresh {
		if _, err := tx.ExecContext(ctx, `INSERT INTO anchor_leaves (batch_id, idx, kind, ref, digest) VALUES ($1, $2, $3, $4, $5)`,
			b.ID, i, l.Kind, l.Ref, l.Digest); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.log().Info("anchored", "batch", b.ID, "root", b.Root, "leaves", b.Leaves, "calendars", len(used))
	return &b, nil
}

// unanchored drops invalid and duplicate leaves and those already anchored, sorted for a stable tree.
func (s *Service) unanchored(ctx context.Context, all []Leaf) ([]Leaf, error) {
	seen := map[Leaf]bool{}
	var cand []Leaf
	for _, l := range all {
		if l.valid() != nil || seen[l] {
			continue
		}
		seen[l] = true
		cand = append(cand, l)
	}
	if len(cand) == 0 {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT kind, ref, digest FROM anchor_leaves`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	done := map[Leaf]bool{}
	for rows.Next() {
		var l Leaf
		if err := rows.Scan(&l.Kind, &l.Ref, &l.Digest); err != nil {
			return nil, err
		}
		done[l] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []Leaf
	for _, l := range cand {
		if !done[l] {
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Ref != b.Ref {
			return a.Ref < b.Ref
		}
		return a.Digest < b.Digest
	})
	return out, nil
}

// upgrade asks the calendars about pending batches at most once an hour each.
func (s *Service) upgrade(ctx context.Context) error {
	now := s.now().UnixMilli()
	rows, err := s.DB.QueryContext(ctx, `SELECT id, root, ots FROM anchor_batches
		WHERE status = 'pending' AND checked_ms <= $1 ORDER BY id LIMIT 50`, now-time.Hour.Milliseconds())
	if err != nil {
		return err
	}
	type pend struct {
		id   int64
		root string
		ots  []byte
	}
	var ps []pend
	for rows.Next() {
		var p pend
		if err := rows.Scan(&p.id, &p.root, &p.ots); err != nil {
			rows.Close()
			return err
		}
		ps = append(ps, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var errs []error
	for _, p := range ps {
		t, err := ParseTimestamp(p.ots)
		if err != nil {
			errs = append(errs, fmt.Errorf("batch %d: %w", p.id, err))
			continue
		}
		var root [32]byte
		rb, _ := hex.DecodeString(p.root)
		copy(root[:], rb)
		changed, uerr := s.Stamper.Upgrade(ctx, t, root)
		if uerr != nil {
			errs = append(errs, fmt.Errorf("batch %d: %w", p.id, uerr))
		}
		if !changed {
			if _, err := s.DB.ExecContext(ctx, `UPDATE anchor_batches SET checked_ms = $2 WHERE id = $1`, p.id, now); err != nil {
				return err
			}
			continue
		}
		height := int64(0)
		if hs := t.BitcoinHeights(); len(hs) > 0 {
			height = hs[0]
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE anchor_batches SET ots = $2, status = 'confirmed', bitcoin_height = $3,
			checked_ms = $4, confirmed_ms = $4 WHERE id = $1`, p.id, t.Bytes(), height, now); err != nil {
			return err
		}
		s.log().Info("anchor confirmed in Bitcoin", "batch", p.id, "height", height)
	}
	return errors.Join(errs...)
}

const batchCols = `id, root, leaves, calendars, status, bitcoin_height, created_ms, confirmed_ms`

type scanner interface{ Scan(...any) error }

func scanBatch(r scanner) (Batch, error) {
	var b Batch
	var cal []byte
	if err := r.Scan(&b.ID, &b.Root, &b.Leaves, &cal, &b.Status, &b.BitcoinHeight, &b.CreatedMs, &b.ConfirmedMs); err != nil {
		return b, err
	}
	return b, json.Unmarshal(cal, &b.Calendars)
}

// Proof returns the latest proof for a record (ErrNotFound if it was never anchored).
func (s *Service) Proof(ctx context.Context, kind, ref string) (Proof, error) {
	var batchID int64
	var digest string
	err := s.DB.QueryRowContext(ctx, `SELECT batch_id, digest FROM anchor_leaves WHERE kind = $1 AND ref = $2
		ORDER BY batch_id DESC LIMIT 1`, kind, ref).Scan(&batchID, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return Proof{}, ErrNotFound
	}
	if err != nil {
		return Proof{}, err
	}
	return s.proofIn(ctx, batchID, Leaf{Kind: kind, Ref: ref, Digest: digest})
}

func (s *Service) proofIn(ctx context.Context, batchID int64, leaf Leaf) (Proof, error) {
	b, err := scanBatch(s.DB.QueryRowContext(ctx, `SELECT `+batchCols+` FROM anchor_batches WHERE id = $1`, batchID))
	if err != nil {
		return Proof{}, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT kind, ref, digest FROM anchor_leaves WHERE batch_id = $1 ORDER BY idx`, batchID)
	if err != nil {
		return Proof{}, err
	}
	defer rows.Close()
	var hashes [][32]byte
	at := -1
	for rows.Next() {
		var l Leaf
		if err := rows.Scan(&l.Kind, &l.Ref, &l.Digest); err != nil {
			return Proof{}, err
		}
		if l == leaf {
			at = len(hashes)
		}
		hashes = append(hashes, l.Hash())
	}
	if err := rows.Err(); err != nil {
		return Proof{}, err
	}
	if at < 0 {
		return Proof{}, ErrNotFound
	}
	root, path := Tree(hashes, at)
	if hex.EncodeToString(root[:]) != b.Root {
		return Proof{}, fmt.Errorf("anchor: batch %d leaves do not rebuild its root", batchID)
	}
	file, err := s.OTS(ctx, batchID)
	if err != nil {
		return Proof{}, err
	}
	lh := leaf.Hash()
	if path == nil {
		path = []Step{}
	}
	return Proof{Leaf: leaf, LeafHash: hex.EncodeToString(lh[:]), Path: path, Batch: b, OTS: file}, nil
}

// OTS returns the batch root's .ots file.
func (s *Service) OTS(ctx context.Context, batchID int64) ([]byte, error) {
	var root string
	var ots []byte
	err := s.DB.QueryRowContext(ctx, `SELECT root, ots FROM anchor_batches WHERE id = $1`, batchID).Scan(&root, &ots)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t, err := ParseTimestamp(ots)
	if err != nil {
		return nil, err
	}
	var d [32]byte
	rb, _ := hex.DecodeString(root)
	copy(d[:], rb)
	return File(d, t), nil
}

// Status is the public summary.
type Status struct {
	Enabled   bool     `json:"enabled"`
	Method    string   `json:"method"`
	Calendars []string `json:"calendars"`
	Batches   []Batch  `json:"batches"` // newest first
	Anchored  int64    `json:"anchored"`
	Confirmed int64    `json:"confirmedBatches"`
	Pending   int64    `json:"pendingBatches"`
}

// Status lists the latest batches.
func (s *Service) Status(ctx context.Context) (Status, error) {
	st := Status{Enabled: s.Stamper != nil, Method: "OpenTimestamps (Bitcoin)", Calendars: s.Calendars, Batches: []Batch{}}
	if st.Calendars == nil {
		st.Calendars = []string{}
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM anchor_leaves`).Scan(&st.Anchored); err != nil {
		return st, err
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE status = 'confirmed'), count(*) FILTER (WHERE status = 'pending')
		FROM anchor_batches`).Scan(&st.Confirmed, &st.Pending); err != nil {
		return st, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+batchCols+` FROM anchor_batches ORDER BY id DESC LIMIT 10`)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			return st, err
		}
		st.Batches = append(st.Batches, b)
	}
	return st, rows.Err()
}

// Run anchors every interval until stop closes.
func (s *Service) Run(stop <-chan struct{}, every time.Duration) {
	if s.Stamper == nil {
		return
	}
	tick := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if _, err := s.RunOnce(ctx); err != nil {
			s.log().Warn("anchoring failed; retrying next run", "err", err)
		}
	}
	first := time.NewTimer(time.Minute)
	defer first.Stop()
	select {
	case <-stop:
		return
	case <-first.C:
	}
	tick()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			tick()
		}
	}
}

// Config is read from the environment.
type Config struct {
	On        bool
	Every     time.Duration
	Calendars []string
}

// FromEnv reads FARMEXC_ANCHOR (off | opentimestamps; default off), FARMEXC_ANCHOR_EVERY
// (default 1h, at least 10m) and FARMEXC_ANCHOR_CALENDARS (comma-separated https URLs).
func FromEnv(getenv func(string) string) (Config, error) {
	c := Config{Every: time.Hour, Calendars: DefaultCalendars}
	switch v := strings.TrimSpace(getenv("FARMEXC_ANCHOR")); v {
	case "", "off":
	case "opentimestamps", "ots", "on":
		c.On = true
	default:
		return c, fmt.Errorf("FARMEXC_ANCHOR must be off or opentimestamps, not %q", v)
	}
	if v := strings.TrimSpace(getenv("FARMEXC_ANCHOR_EVERY")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 10*time.Minute {
			return c, fmt.Errorf("FARMEXC_ANCHOR_EVERY must be a duration of at least 10m, not %q", v)
		}
		c.Every = d
	}
	if v := strings.TrimSpace(getenv("FARMEXC_ANCHOR_CALENDARS")); v != "" {
		c.Calendars = nil
		for _, u := range strings.Split(v, ",") {
			u = strings.TrimRight(strings.TrimSpace(u), "/")
			if !strings.HasPrefix(u, "https://") || strings.ContainsAny(u, " ?#") {
				return c, fmt.Errorf("FARMEXC_ANCHOR_CALENDARS: %q is not an https URL", u)
			}
			c.Calendars = append(c.Calendars, u)
		}
	}
	return c, nil
}
