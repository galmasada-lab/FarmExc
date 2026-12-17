package escrow

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/lib/pq"
)

//go:embed schema.sql
var schema string

// PGStore is the PostgreSQL Store (the ledger database).
type PGStore struct{ DB *sql.DB }

// Init creates the tables (idempotent).
func (s *PGStore) Init(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("escrow schema: %w", err)
	}
	return nil
}

func uniqueViolation(err error) bool {
	var pe *pq.Error
	return errors.As(err, &pe) && pe.Code == "23505"
}

// Insert implements Store.
func (s *PGStore) Insert(ctx context.Context, d Deal, first Event) (Deal, error) {
	body, err := first.Seal(1, "")
	if err != nil {
		return Deal{}, err
	}
	doc, err := json.Marshal(d)
	if err != nil {
		return Deal{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Deal{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO deal_escrows (id, provider, provider_ref, ref_kind, ref_deal, status, created_ms, updated_ms, doc)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$7,$8)`, d.ID, d.Provider, d.ProviderRef, d.Reference.Kind, d.Reference.DealID, d.Status,
		d.CreatedAt.UnixMilli(), doc)
	if uniqueViolation(err) {
		return Deal{}, errDuplicateRef
	}
	if err != nil {
		return Deal{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO deal_escrow_events (escrow_id, seq, body, hash) VALUES ($1, 1, $2, $3)`,
		d.ID, body, first.Hash); err != nil {
		return Deal{}, err
	}
	return d, tx.Commit()
}

func scanDeal(row *sql.Row) (Deal, error) {
	var doc []byte
	if err := row.Scan(&doc); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Deal{}, ErrNotFound
		}
		return Deal{}, err
	}
	var d Deal
	return d, json.Unmarshal(doc, &d)
}

// Get implements Store.
func (s *PGStore) Get(ctx context.Context, id string) (Deal, error) {
	return scanDeal(s.DB.QueryRowContext(ctx, `SELECT doc FROM deal_escrows WHERE id = $1`, id))
}

// ByReference implements Store.
func (s *PGStore) ByReference(ctx context.Context, provider, kind, dealID string) (Deal, error) {
	return scanDeal(s.DB.QueryRowContext(ctx, `SELECT doc FROM deal_escrows WHERE provider = $1 AND ref_kind = $2 AND ref_deal = $3`,
		provider, kind, dealID))
}

// ByProviderRef implements Store.
func (s *PGStore) ByProviderRef(ctx context.Context, provider, ref string) (Deal, error) {
	return scanDeal(s.DB.QueryRowContext(ctx, `SELECT doc FROM deal_escrows WHERE provider = $1 AND provider_ref = $2`, provider, ref))
}

// List implements Store.
func (s *PGStore) List(ctx context.Context, status Status, limit int) ([]Deal, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT doc FROM deal_escrows WHERE ($1 = '' OR status = $1)
		ORDER BY created_ms DESC, id DESC LIMIT $2`, string(status), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Deal{}
	for rows.Next() {
		var doc []byte
		if err := rows.Scan(&doc); err != nil {
			return nil, err
		}
		var d Deal
		if err := json.Unmarshal(doc, &d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Update implements Store.
func (s *PGStore) Update(ctx context.Context, id string, fn func(*Deal) (Event, error)) (Deal, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Deal{}, err
	}
	defer tx.Rollback()
	d, err := scanDeal(tx.QueryRowContext(ctx, `SELECT doc FROM deal_escrows WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		return Deal{}, err
	}
	var seq int64
	var prev string
	if err := tx.QueryRowContext(ctx, `SELECT seq, hash FROM deal_escrow_events WHERE escrow_id = $1 ORDER BY seq DESC LIMIT 1`, id).
		Scan(&seq, &prev); err != nil {
		return Deal{}, err
	}
	ev, err := fn(&d)
	if err != nil {
		return Deal{}, err
	}
	body, err := ev.Seal(seq+1, prev)
	if err != nil {
		return Deal{}, err
	}
	doc, err := json.Marshal(d)
	if err != nil {
		return Deal{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE deal_escrows SET status = $2, updated_ms = $3, doc = $4 WHERE id = $1`,
		id, d.Status, d.UpdatedAt.UnixMilli(), doc); err != nil {
		return Deal{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO deal_escrow_events (escrow_id, seq, body, hash) VALUES ($1, $2, $3, $4)`,
		id, ev.Seq, body, ev.Hash); err != nil {
		return Deal{}, err
	}
	return d, tx.Commit()
}

// Events implements Store.
func (s *PGStore) Events(ctx context.Context, id string) ([]Event, bool, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, false, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT body, hash FROM deal_escrow_events WHERE escrow_id = $1 ORDER BY seq`, id)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var bodies, hashes []string
	for rows.Next() {
		var b, h string
		if err := rows.Scan(&b, &h); err != nil {
			return nil, false, err
		}
		bodies, hashes = append(bodies, b), append(hashes, h)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	return decodeEvents(bodies, hashes)
}

// RecordWebhook implements Store.
func (s *PGStore) RecordWebhook(ctx context.Context, w WebhookRecord) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO escrow_webhooks (provider, event_id, type, escrow_id, outcome, body_sha256, at_ms)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, w.Provider, w.EventID, w.Type, w.DealID, w.Outcome, w.BodySHA256, w.AtMs)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// WebhookSeen implements Store.
func (s *PGStore) WebhookSeen(ctx context.Context, provider, eventID string) (bool, error) {
	var one int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM escrow_webhooks WHERE provider = $1 AND event_id = $2`, provider, eventID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Heads returns each escrow's latest audit-chain hash (the anchor source, package anchor).
func (s *PGStore) Heads(ctx context.Context) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT ON (escrow_id) escrow_id, hash FROM deal_escrow_events
		ORDER BY escrow_id, seq DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, h string
		if err := rows.Scan(&id, &h); err != nil {
			return nil, err
		}
		out[id] = h
	}
	return out, rows.Err()
}
