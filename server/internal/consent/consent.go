// Package consent keeps each account's data choices (BACKLOG G1; the public /data/ page).
//
// The rule the page promises: an account's own data belongs to its owner. FarmExc only ever
// shares or sells aggregated, anonymised data. Anything that would pass personal data on is
// opt-in, off by default, and must ask Allowed first:
//
//   - ShareWithBuyers: buyers may see who is selling (the account and its profile's organisation)
//     on the account's listings and rescue lots, instead of an anonymous seller.
//   - ContactByPartners: logistics, finance and insurance partners may contact the account.
//
// Every change is appended to consent_events, so the history of what an account agreed to, and
// when, is kept.
package consent

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Purpose is something that needs an account's opt-in.
type Purpose int

const (
	ShareWithBuyers Purpose = iota + 1
	ContactByPartners
)

// Choices are an account's data choices. Times are Unix milliseconds; UpdatedMs is 0 until the
// account first saves its choices.
type Choices struct {
	ShareWithBuyers   bool  `json:"shareWithBuyers"`
	ContactByPartners bool  `json:"contactByPartners"`
	UpdatedMs         int64 `json:"updatedMs,omitempty"`
}

// Store keeps choices in the ledger database.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Get returns the account's choices; both are off for an account that never chose.
func (s *Store) Get(ctx context.Context, account string) (Choices, error) {
	var c Choices
	err := s.DB.QueryRowContext(ctx, `SELECT share_with_buyers, contact_by_partners, updated_ms FROM data_consents WHERE account = $1`, account).
		Scan(&c.ShareWithBuyers, &c.ContactByPartners, &c.UpdatedMs)
	if errors.Is(err, sql.ErrNoRows) {
		return Choices{}, nil
	}
	return c, err
}

// Set stores the account's choices and appends them to the history. Saving the same choices again
// changes nothing and adds no history.
func (s *Store) Set(ctx context.Context, account string, c Choices) (Choices, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Choices{}, err
	}
	defer tx.Rollback()
	// Make sure the row exists so FOR UPDATE serialises the first save too.
	if _, err := tx.ExecContext(ctx, `INSERT INTO data_consents (account, updated_ms) VALUES ($1, 0) ON CONFLICT (account) DO NOTHING`, account); err != nil {
		return Choices{}, err
	}
	var cur Choices
	err = tx.QueryRowContext(ctx, `SELECT share_with_buyers, contact_by_partners, updated_ms FROM data_consents WHERE account = $1 FOR UPDATE`, account).
		Scan(&cur.ShareWithBuyers, &cur.ContactByPartners, &cur.UpdatedMs)
	if err != nil {
		return Choices{}, err
	}
	if cur.ShareWithBuyers == c.ShareWithBuyers && cur.ContactByPartners == c.ContactByPartners {
		return cur, tx.Commit()
	}
	now := s.now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `UPDATE data_consents SET share_with_buyers = $2, contact_by_partners = $3, updated_ms = $4 WHERE account = $1`,
		account, c.ShareWithBuyers, c.ContactByPartners, now); err != nil {
		return Choices{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO consent_events (account, ts_ms, share_with_buyers, contact_by_partners) VALUES ($1, $2, $3, $4)`,
		account, now, c.ShareWithBuyers, c.ContactByPartners); err != nil {
		return Choices{}, err
	}
	if err := tx.Commit(); err != nil {
		return Choices{}, err
	}
	return Choices{ShareWithBuyers: c.ShareWithBuyers, ContactByPartners: c.ContactByPartners, UpdatedMs: now}, nil
}

// Allowed reports whether the account opted in to the purpose. Any error means no.
func (s *Store) Allowed(ctx context.Context, account string, p Purpose) bool {
	c, err := s.Get(ctx, account)
	if err != nil {
		return false
	}
	switch p {
	case ShareWithBuyers:
		return c.ShareWithBuyers
	case ContactByPartners:
		return c.ContactByPartners
	}
	return false
}

// Event is one entry of an account's consent history.
type Event struct {
	TsMs              int64 `json:"tsMs"`
	ShareWithBuyers   bool  `json:"shareWithBuyers"`
	ContactByPartners bool  `json:"contactByPartners"`
}

// History returns the account's changes, oldest first.
func (s *Store) History(ctx context.Context, account string) ([]Event, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT ts_ms, share_with_buyers, contact_by_partners FROM consent_events WHERE account = $1 ORDER BY ts_ms, id`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.TsMs, &e.ShareWithBuyers, &e.ContactByPartners); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
