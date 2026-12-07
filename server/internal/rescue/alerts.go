package rescue

import (
	"context"
	"database/sql"
	"fmt"
)

// Alerts to matching participants (BACKLOG R4). In-app only: each alert is a row the account
// reads on /rescue/. Other channels (email, WhatsApp, SMS) plug in behind Notifier and stay off
// until the owner approves a provider; no provider is called from here.

// Alert kinds.
const (
	AlertLot     = "lot"     // a new lot matches a buyer's destination
	AlertTender  = "tender"  // a new tender matches a seller's open lot
	AlertBid     = "bid"     // a bid arrived on the buyer's tender
	AlertAwarded = "awarded" // the seller's bid won
)

// Alert is one in-app notice.
type Alert struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Ref       string `json:"ref"` // lot or tender id
	Text      string `json:"text"`
	CreatedMs int64  `json:"createdMs"`
	Read      bool   `json:"read"`
}

// Notifier sends an alert over an outside channel. None is wired in: channels stay off until the
// owner approves a provider (and its cost).
type Notifier interface {
	Notify(ctx context.Context, account string, a Alert) error
}

func (s *Service) alert(ctx context.Context, tx *sql.Tx, account, kind, ref, text string) error {
	a := Alert{Kind: kind, Ref: ref, Text: text, CreatedMs: s.now().UnixMilli()}
	if err := tx.QueryRowContext(ctx, `INSERT INTO rescue_alerts (account, kind, ref, text, created_ms) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		account, kind, ref, text, a.CreatedMs).Scan(&a.ID); err != nil {
		return err
	}
	if s.Notifier != nil {
		return s.Notifier.Notify(ctx, account, a)
	}
	return nil
}

// alertBuyers tells every FarmExc buyer whose destination takes the new lot.
func (s *Service) alertBuyers(ctx context.Context, tx *sql.Tx, l LotView) error {
	ds, err := s.Destinations(ctx)
	if err != nil {
		return err
	}
	told := map[string]bool{}
	for _, d := range ds {
		if d.Account == "" || d.Account == l.Owner || told[d.Account] || d.Product != l.Product || !accepts(d.Grades, l.Grade) {
			continue
		}
		told[d.Account] = true
		trace := ""
		if l.Trace.Traceable() {
			trace = ", traceable to the farm"
		}
		if err := s.alert(ctx, tx, d.Account, AlertLot, l.ID, fmt.Sprintf("New surplus for %s: %s of %s grade %s in %s%s.",
			d.Name, kgText(l.Kg), l.Product, l.Grade, l.Location.Country, trace)); err != nil {
			return err
		}
	}
	return nil
}

// Alerts lists the account's alerts, newest first (at most 100), and how many are unread.
func (s *Service) Alerts(ctx context.Context, account string) ([]Alert, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, kind, ref, text, created_ms, read FROM rescue_alerts WHERE account = $1
		ORDER BY id DESC LIMIT 100`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		var a Alert
		if err := rows.Scan(&a.ID, &a.Kind, &a.Ref, &a.Text, &a.CreatedMs, &a.Read); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ReadAlerts marks the account's alerts read up to and including id (0 = all).
func (s *Service) ReadAlerts(ctx context.Context, account string, upTo int64) (int64, error) {
	r, err := s.DB.ExecContext(ctx, `UPDATE rescue_alerts SET read = true WHERE account = $1 AND NOT read AND ($2 = 0 OR id <= $2)`, account, upTo)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}
