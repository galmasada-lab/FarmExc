package ledger

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// AccountFill is one trade seen from one account's side. The counterparty is never included.
// Money is integer US cents (paper money); FeeCents is what the ledger actually charged this
// account for the trade (zero when no fee entry exists).
type AccountFill struct {
	ID            string `json:"id"` // s<shard>:t<tradeId>, the same id as the spot escrow
	TimeNanos     int64  `json:"-"`
	TimeMs        int64  `json:"timeMs"`
	Symbol        string `json:"symbol"`
	Side          string `json:"side"` // buy | sell
	Liquidity     string `json:"liquidity"`
	PriceCents    int64  `json:"priceCents"`
	Qty           int64  `json:"qty"`
	NotionalCents int64  `json:"notionalCents"`
	FeeCents      int64  `json:"feeCents"`
	shard         int
	tradeID       int64
}

// FillCursor addresses a position in an account's history (newest first). The zero value is the start.
type FillCursor struct {
	TimeNanos int64
	Shard     int
	TradeID   int64
}

// String encodes the cursor as "<ns>.<shard>.<trade>".
func (c FillCursor) String() string {
	if c == (FillCursor{}) {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", c.TimeNanos, c.Shard, c.TradeID)
}

// ErrCursor reports a malformed cursor.
var ErrCursor = errors.New("invalid cursor")

// ParseFillCursor decodes a cursor; "" is the start.
func ParseFillCursor(s string) (FillCursor, error) {
	if s == "" {
		return FillCursor{}, nil
	}
	p := strings.Split(s, ".")
	if len(p) != 3 {
		return FillCursor{}, ErrCursor
	}
	ns, e1 := strconv.ParseInt(p[0], 10, 64)
	sh, e2 := strconv.Atoi(p[1])
	id, e3 := strconv.ParseInt(p[2], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || ns <= 0 || sh < 0 || id <= 0 {
		return FillCursor{}, ErrCursor
	}
	return FillCursor{ns, sh, id}, nil
}

// AccountFills returns up to limit of account's trades, newest first, optionally for one symbol,
// strictly older than before (zero = from the newest). next is the cursor for the following page,
// or zero when there are no more.
func (l *Ledger) AccountFills(ctx context.Context, account, symbol string, before FillCursor, limit int) (fills []AccountFill, next FillCursor, err error) {
	if limit <= 0 {
		return nil, FillCursor{}, nil
	}
	start := before == (FillCursor{})
	// One row more than asked tells whether another page exists. The fee is minus the sum of the
	// account's own postings in the trade's entry: for a spot buyer the cash → escrow move nets to
	// zero, so only the fee remains.
	rows, err := l.DB.QueryContext(ctx, `
		WITH mine AS (
			SELECT shard, trade_id, ts_ns, symbol, price_cents, qty, notional_cents, aggressor, 'buy' AS side
			  FROM trades WHERE buyer = $1
			UNION ALL
			SELECT shard, trade_id, ts_ns, symbol, price_cents, qty, notional_cents, aggressor, 'sell'
			  FROM trades WHERE seller = $1 AND buyer <> $1)
		SELECT m.shard, m.trade_id, m.ts_ns, m.symbol, m.side, m.aggressor = m.side, m.price_cents, m.qty, m.notional_cents,
			COALESCE((SELECT -sum(p.amount_minor) FROM journal_entries e
				JOIN postings p ON p.entry_id = e.id JOIN accounts a ON a.id = p.account_id
				WHERE e.ref_type = 'trade' AND e.ref_id = 's' || m.shard || ':t' || m.trade_id AND a.owner = $1), 0)
		FROM mine m
		WHERE ($2 = '' OR m.symbol = $2)
		  AND ($3 OR (m.ts_ns, m.shard, m.trade_id) < ($4, $5, $6))
		ORDER BY m.ts_ns DESC, m.shard DESC, m.trade_id DESC
		LIMIT $7`, account, symbol, start, before.TimeNanos, before.Shard, before.TradeID, limit+1)
	if err != nil {
		return nil, FillCursor{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var f AccountFill
		var taker bool
		if err := rows.Scan(&f.shard, &f.tradeID, &f.TimeNanos, &f.Symbol, &f.Side, &taker, &f.PriceCents, &f.Qty, &f.NotionalCents, &f.FeeCents); err != nil {
			return nil, FillCursor{}, err
		}
		f.ID = fmt.Sprintf("s%d:t%d", f.shard, f.tradeID)
		f.TimeMs = f.TimeNanos / 1e6
		f.Liquidity = "maker"
		if taker {
			f.Liquidity = "taker"
		}
		fills = append(fills, f)
	}
	if err := rows.Err(); err != nil {
		return nil, FillCursor{}, err
	}
	if len(fills) > limit {
		fills = fills[:limit]
		last := fills[limit-1]
		next = FillCursor{last.TimeNanos, last.shard, last.tradeID}
	}
	return fills, next, nil
}
