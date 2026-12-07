package liquidity

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/engine/contracts"
)

//go:embed schema.sql
var schema string

// Errors the API maps to 4xx.
var (
	ErrNotFound = errors.New("unknown product")
	ErrInvalid  = errors.New("invalid request")
)

// Metrics is one product's liquidity over the trailing Window (the G6 dashboard row).
type Metrics struct {
	Product string `json:"product"`
	Name    string `json:"name"`
	// From the ledger's trades (persistent).
	Deals        int64 `json:"deals"`        // matched deals with a real participant on at least one side
	DealQty      int64 `json:"dealQty"`      // contracts in those deals
	MMQtyPct     int64 `json:"mmSharePct"`   // share of all traded contracts with a simulated market maker on a side
	Traders      int64 `json:"traders"`      // real accounts that traded
	Participants int64 `json:"participants"` // real accounts that traded or quoted (the rule's count)
	// From the engine since it started (in memory, at most Window); -1 = no data.
	Orders           int64 `json:"orders"`
	FillRatePermille int64 `json:"fillRatePermille"`
	MedianSpreadBps  int64 `json:"medianSpreadBps"`
	MedianMatchSecs  int64 `json:"medianMatchSecs"`
	FlowSinceMs      int64 `json:"flowSinceMs"`
	// Opening rule.
	State     string `json:"state"`     // automatic state
	Mode      string `json:"mode"`      // auto | open | closed
	Effective string `json:"effective"` // what the public sees
	SinceMs   int64  `json:"sinceMs"`
	Reason    string `json:"reason,omitempty"`
}

// BookStatus is the public view of one product's order book.
type BookStatus struct {
	Product string `json:"product"`
	Name    string `json:"name"`
	State   string `json:"state"` // building | live
	SinceMs int64  `json:"sinceMs"`
}

// Service computes the metrics, applies the rule and stores each product's state.
type Service struct {
	DB      *sql.DB
	Tracker *Tracker // nil: order-flow figures are -1
	Rule    Rule
	Now     func() time.Time
}

// NewService returns a service with the default rule.
func NewService(db *sql.DB, t *Tracker, now func() time.Time) *Service {
	return &Service{DB: db, Tracker: t, Rule: DefaultRule, Now: now}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Init creates the tables and a building row for every product without one.
func (s *Service) Init(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("liquidity schema: %w", err)
	}
	ms := s.now().UnixMilli()
	for _, p := range contracts.Products {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO liquidity_books (product, state, since_ms, updated_ms)
			VALUES ($1, 'building', $2, $2) ON CONFLICT (product) DO NOTHING`, p.Code, ms); err != nil {
			return err
		}
	}
	return nil
}

type bookRow struct {
	state, mode, reason string
	sinceMs             int64
}

func (s *Service) rows(ctx context.Context) (map[string]bookRow, error) {
	rs, err := s.DB.QueryContext(ctx, `SELECT product, state, mode, since_ms, reason FROM liquidity_books`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := map[string]bookRow{}
	for rs.Next() {
		var p string
		var r bookRow
		if err := rs.Scan(&p, &r.state, &r.mode, &r.sinceMs, &r.reason); err != nil {
			return nil, err
		}
		out[p] = r
	}
	return out, rs.Err()
}

const mmLike = `'mm-sim-%'`

// measure computes every product's metrics (state fields are left empty).
func (s *Service) measure(ctx context.Context) (map[string]*Metrics, error) {
	now := s.now()
	cut := now.Add(-Window).UnixNano()
	out := map[string]*Metrics{}
	for _, p := range contracts.Products {
		out[p.Code] = &Metrics{Product: p.Code, Name: p.Name, Orders: 0, FillRatePermille: -1, MedianSpreadBps: -1, MedianMatchSecs: -1}
	}
	// Deals and contracts per symbol.
	rs, err := s.DB.QueryContext(ctx, `SELECT symbol,
			count(*) FILTER (WHERE buyer <> seller AND (buyer NOT LIKE `+mmLike+` OR seller NOT LIKE `+mmLike+`)),
			coalesce(sum(qty) FILTER (WHERE buyer <> seller AND (buyer NOT LIKE `+mmLike+` OR seller NOT LIKE `+mmLike+`)), 0),
			coalesce(sum(qty) FILTER (WHERE buyer LIKE `+mmLike+` OR seller LIKE `+mmLike+`), 0),
			coalesce(sum(qty), 0)
		FROM trades WHERE ts_ns >= $1 GROUP BY symbol`, cut)
	if err != nil {
		return nil, err
	}
	mmQty, allQty := map[string]int64{}, map[string]int64{}
	for rs.Next() {
		var sym string
		var deals, dq, mq, aq int64
		if err := rs.Scan(&sym, &deals, &dq, &mq, &aq); err != nil {
			rs.Close()
			return nil, err
		}
		if m := out[ProductOf(sym)]; m != nil {
			m.Deals += deals
			m.DealQty += dq
			mmQty[m.Product] += mq
			allQty[m.Product] += aq
		}
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return nil, err
	}
	for p, a := range allQty {
		if a > 0 {
			out[p].MMQtyPct = mmQty[p] * 100 / a
		}
	}
	// Real accounts that traded, per symbol.
	rs, err = s.DB.QueryContext(ctx, `SELECT DISTINCT symbol, acct FROM (
			SELECT symbol, buyer AS acct FROM trades WHERE ts_ns >= $1
			UNION ALL SELECT symbol, seller FROM trades WHERE ts_ns >= $1) t
		WHERE acct NOT LIKE `+mmLike, cut)
	if err != nil {
		return nil, err
	}
	accounts := map[string]map[string]bool{}
	traders := map[string]map[string]bool{}
	for rs.Next() {
		var sym, acct string
		if err := rs.Scan(&sym, &acct); err != nil {
			rs.Close()
			return nil, err
		}
		p := ProductOf(sym)
		if out[p] == nil {
			continue
		}
		if traders[p] == nil {
			traders[p], accounts[p] = map[string]bool{}, map[string]bool{}
		}
		traders[p][acct], accounts[p][acct] = true, true
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return nil, err
	}
	if s.Tracker != nil {
		for p, f := range s.Tracker.Flows() {
			m := out[p]
			if m == nil {
				continue
			}
			m.Orders, m.FillRatePermille, m.MedianSpreadBps, m.MedianMatchSecs = f.Orders, f.FillRatePermille, f.MedianSpreadBps, f.MedianMatchSecs
			m.FlowSinceMs = f.TrackedSinceNanos / int64(time.Millisecond)
			if accounts[p] == nil {
				accounts[p] = map[string]bool{}
			}
			for _, a := range f.Quoting {
				accounts[p][a] = true
			}
		}
	}
	for p, m := range out {
		m.Traders, m.Participants = int64(len(traders[p])), int64(len(accounts[p]))
	}
	return out, nil
}

func (s *Service) event(ctx context.Context, tx *sql.Tx, actor, product, kind string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO liquidity_events (ts_ms, actor, product, kind, data) VALUES ($1,$2,$3,$4,$5)`,
		s.now().UnixMilli(), actor, product, kind, b)
	return err
}

func sorted(m map[string]*Metrics) []Metrics {
	out := make([]Metrics, 0, len(m))
	for _, p := range contracts.Products { // registry order, as on the markets page
		if v := m[p.Code]; v != nil {
			out = append(out, *v)
		}
	}
	return out
}

// Evaluate measures every product, applies the rule and stores any state change with its reason
// (an append-only event). It returns the dashboard. Run it hourly.
func (s *Service) Evaluate(ctx context.Context) ([]Metrics, error) {
	ms, err := s.measure(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.rows(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for p, m := range ms {
		r, ok := rows[p]
		if !ok {
			r = bookRow{state: StateBuilding, mode: ModeAuto, sinceMs: now.UnixMilli()}
		}
		next, why := s.Rule.Decide(r.state, time.UnixMilli(r.sinceMs), *m, now)
		if next != r.state {
			r.state, r.sinceMs, r.reason = next, now.UnixMilli(), why
			if _, err := tx.ExecContext(ctx, `INSERT INTO liquidity_books (product, state, mode, since_ms, updated_ms, reason)
				VALUES ($1,$2,'auto',$3,$3,$4) ON CONFLICT (product) DO UPDATE SET state = EXCLUDED.state,
				since_ms = EXCLUDED.since_ms, updated_ms = EXCLUDED.updated_ms, reason = EXCLUDED.reason`,
				p, next, r.sinceMs, why); err != nil {
				return nil, err
			}
			if err := s.event(ctx, tx, "rule", p, "state_"+next, m); err != nil {
				return nil, err
			}
		}
		m.State, m.Mode, m.SinceMs, m.Reason, m.Effective = r.state, r.mode, r.sinceMs, r.reason, Effective(r.mode, r.state)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return sorted(ms), nil
}

// Dashboard returns the metrics with the stored states, without changing anything.
func (s *Service) Dashboard(ctx context.Context) ([]Metrics, error) {
	ms, err := s.measure(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.rows(ctx)
	if err != nil {
		return nil, err
	}
	for p, m := range ms {
		r, ok := rows[p]
		if !ok {
			r = bookRow{state: StateBuilding, mode: ModeAuto}
		}
		m.State, m.Mode, m.SinceMs, m.Reason, m.Effective = r.state, r.mode, r.sinceMs, r.reason, Effective(r.mode, r.state)
	}
	return sorted(ms), nil
}

// Status is the public list: every product with its order book state.
func (s *Service) Status(ctx context.Context) ([]BookStatus, error) {
	rows, err := s.rows(ctx)
	if err != nil {
		return nil, err
	}
	out := []BookStatus{}
	for _, p := range contracts.Products {
		r, ok := rows[p.Code]
		if !ok {
			r = bookRow{state: StateBuilding, mode: ModeAuto}
		}
		out = append(out, BookStatus{Product: p.Code, Name: p.Name, State: Effective(r.mode, r.state), SinceMs: r.sinceMs})
	}
	return out, nil
}

// SetMode lets the operator force a book open or closed, or hand it back to the rule.
func (s *Service) SetMode(ctx context.Context, operator, product, mode, reason string) (BookStatus, error) {
	p, ok := contracts.Lookup(product)
	if !ok {
		return BookStatus{}, ErrNotFound
	}
	if mode != ModeAuto && mode != ModeOpen && mode != ModeClosed {
		return BookStatus{}, fmt.Errorf("%w: mode must be auto, open or closed", ErrInvalid)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 200 || strings.ContainsAny(reason, "\r\n") {
		return BookStatus{}, fmt.Errorf("%w: give a reason (one line, at most 200 characters)", ErrInvalid)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return BookStatus{}, err
	}
	defer tx.Rollback()
	var state string
	var since int64
	err = tx.QueryRowContext(ctx, `UPDATE liquidity_books SET mode = $2, updated_ms = $3 WHERE product = $1 RETURNING state, since_ms`,
		p.Code, mode, s.now().UnixMilli()).Scan(&state, &since)
	if errors.Is(err, sql.ErrNoRows) {
		return BookStatus{}, ErrNotFound
	}
	if err != nil {
		return BookStatus{}, err
	}
	if err := s.event(ctx, tx, operator, p.Code, "mode_"+mode, map[string]string{"reason": reason}); err != nil {
		return BookStatus{}, err
	}
	if err := tx.Commit(); err != nil {
		return BookStatus{}, err
	}
	return BookStatus{Product: p.Code, Name: p.Name, State: Effective(mode, state), SinceMs: since}, nil
}

// Run evaluates now and then every interval until stop is closed; errors go to onErr.
func (s *Service) Run(stop <-chan struct{}, every time.Duration, onErr func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		if _, err := s.Evaluate(ctx); err != nil && onErr != nil {
			onErr(err)
		}
		cancel()
		select {
		case <-stop:
			return
		case <-tick.C:
		}
	}
}
