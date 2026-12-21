// Package efp keeps exchange-for-physical requests (ARCHITECTURE.md §1a). Two parties who agreed
// a physical deal off the exchange swap matching futures positions at an agreed price: one side
// proposes, the counterparty accepts, and the gateway then records the futures leg as a block
// trade in the engine (book.CmdBlockTrade), so it is margined, settled and reported like any
// other trade. The physical deal itself is described here for the audit trail. Simulation only (D1).
package efp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Statuses.
const (
	Pending   = "pending"
	Done      = "done"
	Cancelled = "cancelled" // withdrawn by the proposer or declined by the counterparty
	Failed    = "failed"    // accepted but the engine or the risk check refused the trade
)

// Errors the API maps to 4xx.
var (
	ErrInvalid   = errors.New("invalid request")
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("not allowed for this account")
	ErrState     = errors.New("the request is no longer pending")
)

// Request is one EFP.
type Request struct {
	ID           int64  `json:"id"`
	Symbol       string `json:"symbol"`
	Proposer     string `json:"proposer"`
	Counterparty string `json:"counterparty"`
	Buyer        string `json:"buyer"`  // goes long the futures (sells the physical)
	Seller       string `json:"seller"` // goes short the futures (buys the physical)
	Qty          int64  `json:"qty"`
	PriceCents   int64  `json:"priceCents"`
	Physical     string `json:"physical"` // what the physical deal is: product, quantity, place, reference
	Status       string `json:"status"`
	CreatedMs    int64  `json:"createdMs"`
	ClosedMs     int64  `json:"closedMs,omitempty"`
	TradeID      int64  `json:"tradeId,omitempty"`
	Note         string `json:"note,omitempty"`
}

const schema = `CREATE TABLE IF NOT EXISTS efp_requests (
    id           bigserial PRIMARY KEY,
    symbol       text   NOT NULL,
    proposer     text   NOT NULL,
    counterparty text   NOT NULL,
    buyer        text   NOT NULL,
    seller       text   NOT NULL,
    qty          bigint NOT NULL CHECK (qty > 0),
    price_cents  bigint NOT NULL CHECK (price_cents > 0),
    physical     text   NOT NULL,
    status       text   NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'done', 'cancelled', 'failed')),
    created_ms   bigint NOT NULL,
    closed_ms    bigint NOT NULL DEFAULT 0,
    trade_id     bigint NOT NULL DEFAULT 0,
    note         text   NOT NULL DEFAULT '',
    CHECK (buyer <> seller)
);
CREATE INDEX IF NOT EXISTS efp_requests_buyer ON efp_requests (buyer, id);
CREATE INDEX IF NOT EXISTS efp_requests_seller ON efp_requests (seller, id);`

// Store keeps requests in the ledger database.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

// Init creates the table.
func (s *Store) Init(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, schema)
	return err
}

var (
	acctRe = regexp.MustCompile(`^[a-z0-9_-]{3,32}$`)
	textRe = regexp.MustCompile(`^[\p{L}\p{N} .,:;()/'&+%#_-]{3,200}$`)
)

// Propose records a pending request. buy is the proposer's futures side.
func (s *Store) Propose(ctx context.Context, proposer, counterparty, symbol string, buy bool, qty, priceCents int64, physical string) (Request, error) {
	physical = strings.TrimSpace(physical)
	switch {
	case !acctRe.MatchString(counterparty):
		return Request{}, fmt.Errorf("%w: counterparty must be a FarmExc account name", ErrInvalid)
	case counterparty == proposer:
		return Request{}, fmt.Errorf("%w: the counterparty must be another account", ErrInvalid)
	case qty <= 0 || qty > 5_000:
		return Request{}, fmt.Errorf("%w: qty must be 1 to 5,000 contracts", ErrInvalid)
	case priceCents <= 0:
		return Request{}, fmt.Errorf("%w: priceCents must be positive", ErrInvalid)
	case !textRe.MatchString(physical):
		return Request{}, fmt.Errorf("%w: describe the physical deal in 3-200 letters, digits or basic punctuation", ErrInvalid)
	}
	r := Request{Symbol: symbol, Proposer: proposer, Counterparty: counterparty, Qty: qty, PriceCents: priceCents, Physical: physical,
		Status: Pending, CreatedMs: s.Now().UnixMilli()}
	r.Buyer, r.Seller = proposer, counterparty
	if !buy {
		r.Buyer, r.Seller = counterparty, proposer
	}
	err := s.DB.QueryRowContext(ctx, `INSERT INTO efp_requests (symbol, proposer, counterparty, buyer, seller, qty, price_cents, physical, created_ms)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`, r.Symbol, r.Proposer, r.Counterparty, r.Buyer, r.Seller, r.Qty, r.PriceCents, r.Physical, r.CreatedMs).Scan(&r.ID)
	return r, err
}

const cols = `id, symbol, proposer, counterparty, buyer, seller, qty, price_cents, physical, status, created_ms, closed_ms, trade_id, note`

func scan(row interface{ Scan(...any) error }) (Request, error) {
	var r Request
	err := row.Scan(&r.ID, &r.Symbol, &r.Proposer, &r.Counterparty, &r.Buyer, &r.Seller, &r.Qty, &r.PriceCents, &r.Physical, &r.Status,
		&r.CreatedMs, &r.ClosedMs, &r.TradeID, &r.Note)
	return r, err
}

// Get returns a request the account is party to.
func (s *Store) Get(ctx context.Context, account string, id int64) (Request, error) {
	r, err := scan(s.DB.QueryRowContext(ctx, `SELECT `+cols+` FROM efp_requests WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err == nil && r.Buyer != account && r.Seller != account {
		return Request{}, ErrNotFound
	}
	return r, err
}

// List returns the account's requests, newest first (at most 200).
func (s *Store) List(ctx context.Context, account string) ([]Request, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+cols+` FROM efp_requests WHERE buyer = $1 OR seller = $1 ORDER BY id DESC LIMIT 200`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Request{}
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Close moves a pending request to a final status, once.
func (s *Store) Close(ctx context.Context, id int64, status string, tradeID int64, note string) error {
	if len(note) > 300 {
		note = note[:300]
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE efp_requests SET status = $2, trade_id = $3, note = $4, closed_ms = $5 WHERE id = $1 AND status = 'pending'`,
		id, status, tradeID, note, s.Now().UnixMilli())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrState
	}
	return nil
}
