package surveillance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lib/pq"
)

// Review outcomes and statuses.
const (
	Open      = "open"
	Dismissed = "dismissed"
	Escalated = "escalated"
)

// Errors the API maps to 4xx.
var (
	ErrNotFound = errors.New("alert not found")
	ErrState    = errors.New("the alert has already been reviewed")
	ErrInvalid  = errors.New("invalid request")
)

// Store keeps alerts in the ledger database. Raise queues an alert without blocking (the engine
// goroutine calls it); a writer goroutine inserts them, idempotently by ref.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
	Log *slog.Logger

	mu      sync.Mutex // guards q against a send after Close
	q       chan Alert
	closed  bool
	done    chan struct{}
	dropped atomic.Int64
}

// Start begins writing raised alerts. Call Close to flush and stop.
func (s *Store) Start() {
	s.q = make(chan Alert, 4096)
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		for a := range s.q {
			for attempt := 0; ; attempt++ {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				err := s.Insert(ctx, a)
				cancel()
				if err == nil {
					break
				}
				if attempt == 4 {
					s.log().Error("surveillance alert not stored", "ref", a.Ref, "err", err)
					break
				}
				time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
			}
		}
	}()
}

func (s *Store) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Raise queues an alert; it never blocks. If the queue is full the alert is dropped and logged.
func (s *Store) Raise(a Alert) {
	s.log().Warn("surveillance alert", "kind", a.Kind, "ref", a.Ref, "accounts", a.Accounts, "summary", a.Summary)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.q != nil && !s.closed {
		select {
		case s.q <- a:
			return
		default:
		}
	}
	s.dropped.Add(1)
	s.log().Error("surveillance alert not queued (queue full or stopped)", "ref", a.Ref)
}

// Dropped is the number of alerts dropped because the queue was full.
func (s *Store) Dropped() int64 { return s.dropped.Load() }

// Close stops accepting alerts and waits until the queued ones are written.
func (s *Store) Close() {
	s.mu.Lock()
	if s.q == nil || s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.q)
	s.mu.Unlock()
	<-s.done
}

// Insert stores an alert; an alert with the same ref is stored once.
func (s *Store) Insert(ctx context.Context, a Alert) error {
	if a.Detail == nil {
		a.Detail = map[string]int64{}
	}
	d, err := json.Marshal(a.Detail)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO surveillance_alerts (ref, kind, symbol, accounts, ts_ms, summary, detail)
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (ref) DO NOTHING`,
		a.Ref, a.Kind, a.Symbol, pq.Array(a.Accounts), a.TimeMs, a.Summary, string(d))
	return err
}

const alertCols = `id, ref, kind, symbol, accounts, ts_ms, summary, detail, status, closed_by, coalesce(closed_ms, 0), note`

type scanner interface{ Scan(...any) error }

func scanAlert(r scanner) (Alert, error) {
	var a Alert
	var accts pq.StringArray
	var detail []byte
	if err := r.Scan(&a.ID, &a.Ref, &a.Kind, &a.Symbol, &accts, &a.TimeMs, &a.Summary, &detail, &a.Status, &a.ClosedBy, &a.ClosedMs, &a.Note); err != nil {
		return a, err
	}
	a.Accounts = []string(accts)
	if err := json.Unmarshal(detail, &a.Detail); err != nil {
		return a, err
	}
	return a, nil
}

// List returns alerts by status ("" = all; "closed" = dismissed or escalated), newest first, at
// most 500.
func (s *Store) List(ctx context.Context, status string) ([]Alert, error) {
	where := map[string]string{"": "true", Open: "status = 'open'", "closed": "status <> 'open'", Dismissed: "status = 'dismissed'", Escalated: "status = 'escalated'"}[status]
	if where == "" {
		return nil, fmt.Errorf("%w: status must be open, closed, dismissed or escalated", ErrInvalid)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+alertCols+` FROM surveillance_alerts WHERE `+where+` ORDER BY ts_ms DESC, id DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		a, err := scanAlert(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

var noteRe = regexp.MustCompile(`^[\p{L}\p{N} .,:;()/'&+_-]{3,120}$`)

// Review closes an open alert as dismissed (no abuse) or escalated (referred for action), with
// the operator's note.
func (s *Store) Review(ctx context.Context, operator string, id int64, outcome, note string) (Alert, error) {
	if outcome != Dismissed && outcome != Escalated {
		return Alert{}, fmt.Errorf("%w: outcome must be dismissed or escalated", ErrInvalid)
	}
	note = strings.TrimSpace(note)
	if !noteRe.MatchString(note) {
		return Alert{}, fmt.Errorf("%w: note must be 3-120 letters, digits, spaces or basic punctuation", ErrInvalid)
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	a, err := scanAlert(s.DB.QueryRowContext(ctx, `UPDATE surveillance_alerts SET status = $2, closed_by = $3, closed_ms = $4, note = $5
		WHERE id = $1 AND status = 'open' RETURNING `+alertCols, id, outcome, operator, now().UnixMilli(), note))
	if errors.Is(err, sql.ErrNoRows) {
		var exists bool
		if err := s.DB.QueryRowContext(ctx, `SELECT true FROM surveillance_alerts WHERE id = $1`, id).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
			return Alert{}, ErrNotFound
		} else if err != nil {
			return Alert{}, err
		}
		return Alert{}, ErrState
	}
	return a, err
}
