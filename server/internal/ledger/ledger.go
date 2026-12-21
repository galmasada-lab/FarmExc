// Package ledger is the FarmExc double-entry ledger in PostgreSQL (ARCHITECTURE.md §5).
//
// Every movement of money is a journal entry with two or more postings whose amounts sum to zero
// in each currency; the database enforces this at commit (deferred constraint trigger), keeps
// entries, postings, accounts and trades append-only, and maintains balances itself. Entries are
// keyed by (ref_type, ref_id) so posting the same engine trade twice is a no-op, which makes
// catching up from the engine journal after a crash safe.
//
// All money is integer cents (ARCHITECTURE.md D3). In simulation mode every balance is paper
// money issued from the system "sim_funding" account (ARCHITECTURE.md D1).
package ledger

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

//go:embed schema.sql
var schemaSQL string

// Mode is the only mode the ledger runs in.
const Mode = "simulation"

// Currency of every FarmExc contract (ARCHITECTURE.md D8).
const Currency = "USD"

// System is the owner of FarmExc's own accounts (fees, settlement escrow, paper-money issuance).
const System = "farmexc"

// Account kinds.
const (
	Cash         = "cash"
	MarginLocked = "margin_locked"
	Fees         = "fees"
	Settlement   = "settlement"
	DefaultFund  = "default_fund"
	SimFunding   = "sim_funding"
)

// Fees per contract, in cents, charged to each side of a trade (paper money).
type FeeSchedule struct {
	TakerCents int64
	MakerCents int64
}

// DefaultFees is the simulated fee schedule: $1.50 per contract for the taker, $0.50 for the maker.
var DefaultFees = FeeSchedule{TakerCents: 150, MakerCents: 50}

// Fill is one engine trade as the ledger records it.
type Fill struct {
	Shard      int
	TradeID    uint64
	Seq        uint64 // engine command sequence that produced it
	TSNanos    int64
	Symbol     string
	PriceCents int64
	Qty        int64
	Taker      string
	Maker      string
	TakerSide  string // buy | sell
	// NotionalCents is price × contract size × qty. For spot instruments the buyer's cash is
	// moved into settlement escrow until delivery (ARCHITECTURE.md §6); futures post fees only
	// (variation margin is posted by the risk engine).
	NotionalCents int64
	Spot          bool
}

// Buyer and Seller of the fill.
func (f Fill) Buyer() string {
	if f.TakerSide == "buy" {
		return f.Taker
	}
	return f.Maker
}

// Seller of the fill.
func (f Fill) Seller() string {
	if f.TakerSide == "buy" {
		return f.Maker
	}
	return f.Taker
}

func (f Fill) validate() error {
	switch {
	case f.TradeID == 0 || f.Seq == 0:
		return errors.New("trade id and sequence are required")
	case f.PriceCents <= 0 || f.Qty <= 0 || f.NotionalCents <= 0:
		return errors.New("price, quantity and notional must be positive")
	case f.TakerSide != "buy" && f.TakerSide != "sell":
		return fmt.Errorf("taker side %q", f.TakerSide)
	case f.Taker == "" || f.Maker == "":
		return errors.New("both accounts are required")
	case f.Symbol == "":
		return errors.New("symbol is required")
	}
	return nil
}

// Ledger is a connection to the ledger database.
type Ledger struct {
	DB   *sql.DB
	Fees FeeSchedule
	now  func() time.Time
}

// Open connects, applies the schema (idempotently) and checks the database is in simulation mode.
func Open(ctx context.Context, dsn string, fees FeeSchedule) (*Ledger, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	l := &Ledger{DB: db, Fees: fees, now: time.Now}
	if err := l.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return l, nil
}

// Close closes the database pool.
func (l *Ledger) Close() error { return l.DB.Close() }

func (l *Ledger) migrate(ctx context.Context) error {
	tx, err := l.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("ledger database: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7238001)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `SET LOCAL client_min_messages = warning`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("ledger schema: %w", err)
	}
	var mode string
	if err := tx.QueryRowContext(ctx, `SELECT mode FROM ledger_meta`).Scan(&mode); err != nil {
		return err
	}
	if mode != Mode {
		return fmt.Errorf("ledger database is in %q mode; this build only runs in simulation mode", mode)
	}
	return tx.Commit()
}

// Ping checks the database answers.
func (l *Ledger) Ping(ctx context.Context) error { return l.DB.PingContext(ctx) }

type acctKey struct{ owner, kind string }

// ensureAccounts creates any missing USD accounts and returns their ids.
func ensureAccounts(ctx context.Context, tx *sql.Tx, keys []acctKey) (map[acctKey]int64, error) {
	owners := make([]string, len(keys))
	kinds := make([]string, len(keys))
	for i, k := range keys {
		owners[i], kinds[i] = k.owner, k.kind
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO accounts (owner, currency, kind)
		SELECT o, $3, k FROM unnest($1::text[], $2::text[]) AS u(o, k) ORDER BY o, k
		ON CONFLICT (owner, currency, kind) DO NOTHING`, pq.Array(owners), pq.Array(kinds), Currency); err != nil {
		return nil, fmt.Errorf("accounts: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id, a.owner, a.kind FROM accounts a
		JOIN unnest($1::text[], $2::text[]) AS u(o, k) ON a.owner = u.o AND a.kind = u.k
		WHERE a.currency = $3`, pq.Array(owners), pq.Array(kinds), Currency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make(map[acctKey]int64, len(keys))
	for rows.Next() {
		var id int64
		var k acctKey
		if err := rows.Scan(&id, &k.owner, &k.kind); err != nil {
			return nil, err
		}
		ids[k] = id
	}
	return ids, rows.Err()
}

// posting is one leg of an entry before account ids are known.
type posting struct {
	acct   acctKey
	amount int64
}

type entry struct {
	kind, refType, refID string
	ts                   time.Time
	shard                *int
	seq                  *int64
	legs                 []posting
}

// writeEntries inserts entries (skipping refs that already exist) with their postings. It
// returns the number of entries newly written.
func writeEntries(ctx context.Context, tx *sql.Tx, es []entry) (int, error) {
	if len(es) == 0 {
		return 0, nil
	}
	seen := make(map[string]bool, len(es))
	uniq := es[:0:0]
	for _, e := range es {
		if k := e.refType + "\x00" + e.refID; !seen[k] {
			seen[k] = true
			uniq = append(uniq, e)
		}
	}
	es = uniq
	need := map[acctKey]bool{}
	for _, e := range es {
		var sum int64
		for _, p := range e.legs {
			if p.amount == 0 {
				return 0, fmt.Errorf("entry %s %s: zero posting", e.refType, e.refID)
			}
			sum += p.amount
			need[p.acct] = true
		}
		if sum != 0 || len(e.legs) < 2 {
			return 0, fmt.Errorf("entry %s %s does not balance", e.refType, e.refID)
		}
	}
	keys := make([]acctKey, 0, len(need))
	for k := range need {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].owner != keys[j].owner {
			return keys[i].owner < keys[j].owner
		}
		return keys[i].kind < keys[j].kind
	})
	ids, err := ensureAccounts(ctx, tx, keys)
	if err != nil {
		return 0, err
	}

	n := len(es)
	kinds, refTypes, refIDs := make([]string, n), make([]string, n), make([]string, n)
	tss := make([]string, n)
	shards, seqs := make([]sql.NullInt64, n), make([]sql.NullInt64, n)
	for i, e := range es {
		kinds[i], refTypes[i], refIDs[i] = e.kind, e.refType, e.refID
		tss[i] = e.ts.UTC().Format(time.RFC3339Nano)
		if e.shard != nil {
			shards[i] = sql.NullInt64{Int64: int64(*e.shard), Valid: true}
		}
		if e.seq != nil {
			seqs[i] = sql.NullInt64{Int64: *e.seq, Valid: true}
		}
	}
	rows, err := tx.QueryContext(ctx, `INSERT INTO journal_entries (ts, kind, ref_type, ref_id, shard, engine_seq)
		SELECT ts::timestamptz, k, rt, ri, s::int, q::bigint
		FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[]) WITH ORDINALITY AS u(ts, k, rt, ri, s, q, ord)
		ORDER BY ord
		ON CONFLICT (ref_type, ref_id) DO NOTHING
		RETURNING id, ref_type, ref_id`,
		pq.Array(tss), pq.Array(kinds), pq.Array(refTypes), pq.Array(refIDs), nullTexts(shards), nullTexts(seqs))
	if err != nil {
		return 0, fmt.Errorf("journal entries: %w", err)
	}
	created := map[string]int64{}
	for rows.Next() {
		var id int64
		var rt, ri string
		if err := rows.Scan(&id, &rt, &ri); err != nil {
			rows.Close()
			return 0, err
		}
		created[rt+"\x00"+ri] = id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(created) == 0 {
		return 0, nil
	}
	var entryIDs, acctIDs, amounts []int64
	for _, e := range es {
		id, ok := created[e.refType+"\x00"+e.refID]
		if !ok {
			continue
		}
		for _, p := range e.legs {
			entryIDs = append(entryIDs, id)
			acctIDs = append(acctIDs, ids[p.acct])
			amounts = append(amounts, p.amount)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO postings (entry_id, account_id, amount_minor)
		SELECT * FROM unnest($1::bigint[], $2::bigint[], $3::bigint[])`,
		pq.Array(entryIDs), pq.Array(acctIDs), pq.Array(amounts)); err != nil {
		return 0, fmt.Errorf("postings: %w", err)
	}
	return len(created), nil
}

// nullTexts renders nullable integers as a text[] (NULL elements stay NULL).
func nullTexts(v []sql.NullInt64) any {
	out := make([]sql.NullString, len(v))
	for i, x := range v {
		if x.Valid {
			out[i] = sql.NullString{String: strconv.FormatInt(x.Int64, 10), Valid: true}
		}
	}
	return pq.Array(out)
}

// retryable reports serialization failures and deadlocks, which are retried.
func retryable(err error) bool {
	var pe *pq.Error
	if errors.As(err, &pe) {
		return pe.Code == "40001" || pe.Code == "40P01"
	}
	return false
}

func (l *Ledger) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		var tx *sql.Tx
		tx, err = l.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err = fn(tx); err == nil {
			err = tx.Commit()
		} else {
			tx.Rollback()
		}
		if err == nil || !retryable(err) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 5 * time.Millisecond)
	}
	return err
}

// Fund issues paper money to owner's cash account, once per ref (idempotent). It reports
// whether money was issued now.
func (l *Ledger) Fund(ctx context.Context, owner string, cents int64, ref string) (bool, error) {
	return l.Issue(ctx, owner, Cash, cents, ref)
}

// Issue issues paper money into any account of owner (e.g. FarmExc's default fund), once per ref.
func (l *Ledger) Issue(ctx context.Context, owner, kind string, cents int64, ref string) (bool, error) {
	if cents <= 0 {
		return false, errors.New("funding amount must be positive")
	}
	var n int
	err := l.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		n, err = writeEntries(ctx, tx, []entry{{
			kind: "sim_funding", refType: "sim_funding", refID: ref, ts: l.now(),
			legs: []posting{{acctKey{owner, kind}, cents}, {acctKey{System, SimFunding}, -cents}},
		}})
		return err
	})
	return n == 1, err
}

// Transfer moves cents between two accounts as one entry, once per (refType, refID).
func (l *Ledger) Transfer(ctx context.Context, refType, refID, fromOwner, fromKind, toOwner, toKind string, cents int64) (bool, error) {
	if cents <= 0 {
		return false, errors.New("transfer amount must be positive")
	}
	var n int
	err := l.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		n, err = writeEntries(ctx, tx, []entry{{
			kind: refType, refType: refType, refID: refID, ts: l.now(),
			legs: []posting{{acctKey{fromOwner, fromKind}, -cents}, {acctKey{toOwner, toKind}, cents}},
		}})
		return err
	})
	return n == 1, err
}

func tradeEntry(f Fill, fees FeeSchedule) entry {
	shard := f.Shard
	seq := int64(f.Seq)
	e := entry{kind: "trade", refType: "trade", refID: fmt.Sprintf("s%d:t%d", f.Shard, f.TradeID),
		ts: time.Unix(0, f.TSNanos), shard: &shard, seq: &seq}
	takerFee, makerFee := fees.TakerCents*f.Qty, fees.MakerCents*f.Qty
	if takerFee > 0 {
		e.legs = append(e.legs, posting{acctKey{f.Taker, Cash}, -takerFee})
	}
	if makerFee > 0 {
		e.legs = append(e.legs, posting{acctKey{f.Maker, Cash}, -makerFee})
	}
	if takerFee+makerFee > 0 {
		e.legs = append(e.legs, posting{acctKey{System, Fees}, takerFee + makerFee})
	}
	if f.Spot {
		e.legs = append(e.legs,
			posting{acctKey{f.Buyer(), Cash}, -f.NotionalCents},
			posting{acctKey{f.Buyer(), Settlement}, f.NotionalCents})
	}
	return e
}

// Settle is a futures session end: every open position in Symbol is settled at PriceCents (cents
// per unit), moving each account's profit or loss since its cost basis into cash and resetting
// the basis to position × settlement. Spot instruments are not variation-settled.
type Settle struct {
	Shard      int
	Seq        uint64
	TSNanos    int64
	Symbol     string
	PriceCents int64
	Size       int64  // units per contract
	Method     string // how the price was found (session.Decide)
}

// PostTrades records fills from one shard and advances that shard's cursor to upToSeq, in one
// transaction. Fills already recorded are skipped, so the same journal range can be posted
// again safely. Futures fills with a zero fee schedule only persist the trade row.
func (l *Ledger) PostTrades(ctx context.Context, shard int, upToSeq uint64, fills []Fill) error {
	return l.PostBatch(ctx, shard, upToSeq, fills, nil)
}

// PostBatch is PostTrades with session-end settlements, applied in engine sequence order with
// the fills (a settlement sees exactly the trades before it). Each settlement is applied once.
func (l *Ledger) PostBatch(ctx context.Context, shard int, upToSeq uint64, fills []Fill, settles []Settle) error {
	for _, st := range settles {
		switch {
		case st.Shard != shard:
			return fmt.Errorf("settlement for shard %d posted to shard %d", st.Shard, shard)
		case st.Seq == 0 || st.Seq > upToSeq:
			return fmt.Errorf("settlement of %s at seq %d outside cursor %d", st.Symbol, st.Seq, upToSeq)
		case st.PriceCents <= 0 || st.Size <= 0 || st.Symbol == "":
			return fmt.Errorf("settlement of %q: price and size must be positive", st.Symbol)
		}
	}
	for _, f := range fills {
		if f.Shard != shard {
			return fmt.Errorf("fill for shard %d posted to shard %d", f.Shard, shard)
		}
		if err := f.validate(); err != nil {
			return fmt.Errorf("trade %d: %w", f.TradeID, err)
		}
		if f.Seq > upToSeq {
			return fmt.Errorf("trade %d at seq %d is beyond cursor %d", f.TradeID, f.Seq, upToSeq)
		}
	}
	sort.SliceStable(settles, func(i, j int) bool { return settles[i].Seq < settles[j].Seq })
	return l.inTx(ctx, func(tx *sql.Tx) error {
		rest := fills
		for _, st := range settles {
			var before []Fill
			var after []Fill
			for _, f := range rest {
				if f.Seq < st.Seq {
					before = append(before, f)
				} else {
					after = append(after, f)
				}
			}
			if err := l.postFills(ctx, tx, before); err != nil {
				return err
			}
			if err := settle(ctx, tx, st); err != nil {
				return err
			}
			rest = after
		}
		if err := l.postFills(ctx, tx, rest); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO ledger_cursor (shard, seq) VALUES ($1, $2)
			ON CONFLICT (shard) DO UPDATE SET seq = greatest(ledger_cursor.seq, excluded.seq)`, shard, int64(upToSeq))
		return err
	})
}

func (l *Ledger) postFills(ctx context.Context, tx *sql.Tx, fills []Fill) error {
	if len(fills) == 0 {
		return nil
	}
	if err := insertTrades(ctx, tx, fills); err != nil {
		return err
	}
	var es []entry
	for _, f := range fills {
		if e := tradeEntry(f, l.Fees); len(e.legs) > 0 {
			es = append(es, e)
		}
	}
	if _, err := writeEntries(ctx, tx, es); err != nil {
		return err
	}
	return openEscrows(ctx, tx, fills)
}

// SettlementDays is the spot delivery period (T+2).
const SettlementDays = 2

// openEscrows creates the delivery escrow of every spot fill (idempotent).
func openEscrows(ctx context.Context, tx *sql.Tx, fills []Fill) error {
	var ids, syms, prods, buyers, sellers []string
	var qty, units, px, notional, ts []int64
	for _, f := range fills {
		if !f.Spot {
			continue
		}
		code := strings.TrimSuffix(strings.TrimPrefix(f.Symbol, "FX-"), "-SPOT")
		size := f.NotionalCents / (f.PriceCents * f.Qty)
		ids = append(ids, fmt.Sprintf("s%d:t%d", f.Shard, f.TradeID))
		syms, prods, buyers, sellers = append(syms, f.Symbol), append(prods, code), append(buyers, f.Buyer()), append(sellers, f.Seller())
		qty, units, px, notional, ts = append(qty, f.Qty), append(units, size*f.Qty), append(px, f.PriceCents), append(notional, f.NotionalCents), append(ts, f.TSNanos)
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO escrows (id, symbol, product, buyer, seller, qty, units, price_cents, notional_cents, state, deadline, created_at, updated_at)
		SELECT i, s, p, b, se, q, un, x, n, 'funded', to_timestamp(t / 1e9) + make_interval(days => $11), to_timestamp(t / 1e9), to_timestamp(t / 1e9)
		FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::bigint[], $7::bigint[], $8::bigint[], $9::bigint[], $10::bigint[])
		     AS u(i, s, p, b, se, q, un, x, n, t)
		ON CONFLICT (id) DO NOTHING`,
		pq.Array(ids), pq.Array(syms), pq.Array(prods), pq.Array(buyers), pq.Array(sellers), pq.Array(qty), pq.Array(units), pq.Array(px), pq.Array(notional), pq.Array(ts), SettlementDays)
	if err != nil {
		return fmt.Errorf("escrows: %w", err)
	}
	return nil
}

// settle applies one session end (once: the settlements row is the marker).
func settle(ctx context.Context, tx *sql.Tx, st Settle) error {
	ts := time.Unix(0, st.TSNanos).UTC()
	var one int
	err := tx.QueryRowContext(ctx, `INSERT INTO settlements (shard, engine_seq, symbol, ts, settlement_cents, method)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING RETURNING 1`, st.Shard, int64(st.Seq), st.Symbol, ts, st.PriceCents, st.Method).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // already settled
	}
	if err != nil {
		return fmt.Errorf("settlement: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT account, sum(q)::bigint, sum(c)::bigint FROM (
			SELECT buyer AS account, qty AS q, qty * price_cents AS c FROM trades WHERE symbol = $1 AND engine_seq < $2
			UNION ALL
			SELECT seller, -qty, -qty * price_cents FROM trades WHERE symbol = $1 AND engine_seq < $2
			UNION ALL
			SELECT account, 0, delta_cost FROM cost_resets WHERE symbol = $1 AND engine_seq < $2
			UNION ALL -- futures are not delivered through escrow yet; kept so the basis stays complete
			SELECT account, qty, cost FROM position_adjustments WHERE symbol = $1) t
		GROUP BY account ORDER BY account`, st.Symbol, int64(st.Seq))
	if err != nil {
		return err
	}
	type res struct {
		account   string
		pos, cost int64
	}
	var hs []res
	for rows.Next() {
		var r res
		if err := rows.Scan(&r.account, &r.pos, &r.cost); err != nil {
			rows.Close()
			return err
		}
		hs = append(hs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	shard, seq := st.Shard, int64(st.Seq)
	e := entry{kind: "variation", refType: "variation", refID: fmt.Sprintf("s%d:q%d:%s", st.Shard, st.Seq, st.Symbol), ts: ts, shard: &shard, seq: &seq}
	var accts []string
	var deltas []int64
	for _, h := range hs {
		target := h.pos * st.PriceCents
		delta := target - h.cost
		if delta == 0 {
			continue
		}
		accts = append(accts, h.account)
		deltas = append(deltas, delta)
		e.legs = append(e.legs, posting{acctKey{h.account, Cash}, delta * st.Size})
	}
	if len(accts) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO cost_resets (shard, engine_seq, symbol, account, delta_cost)
		SELECT $1, $2, $3, a, d FROM unnest($4::text[], $5::bigint[]) AS u(a, d)`,
		st.Shard, int64(st.Seq), st.Symbol, pq.Array(accts), pq.Array(deltas)); err != nil {
		return fmt.Errorf("cost resets: %w", err)
	}
	_, err = writeEntries(ctx, tx, []entry{e})
	return err
}

func insertTrades(ctx context.Context, tx *sql.Tx, fills []Fill) error {
	n := len(fills)
	shards, ids, seqs, tsns, px, qty, notional := make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n)
	syms, buyers, sellers, aggr := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	for i, f := range fills {
		shards[i], ids[i], seqs[i], tsns[i] = int64(f.Shard), int64(f.TradeID), int64(f.Seq), f.TSNanos
		px[i], qty[i], notional[i] = f.PriceCents, f.Qty, f.NotionalCents
		syms[i], buyers[i], sellers[i], aggr[i] = f.Symbol, f.Buyer(), f.Seller(), f.TakerSide
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO trades (shard, trade_id, engine_seq, ts, ts_ns, symbol, price_cents, qty, buyer, seller, aggressor, notional_cents)
		SELECT s, t, q, to_timestamp(n / 1e9), n, sym, p, x, b, se, a, no
		FROM unnest($1::int[], $2::bigint[], $3::bigint[], $4::bigint[], $5::text[], $6::bigint[], $7::bigint[], $8::text[], $9::text[], $10::text[], $11::bigint[])
		     AS u(s, t, q, n, sym, p, x, b, se, a, no)
		ON CONFLICT (shard, trade_id) DO NOTHING`,
		pq.Array(shards), pq.Array(ids), pq.Array(seqs), pq.Array(tsns), pq.Array(syms), pq.Array(px), pq.Array(qty),
		pq.Array(buyers), pq.Array(sellers), pq.Array(aggr), pq.Array(notional))
	if err != nil {
		return fmt.Errorf("trades: %w", err)
	}
	return nil
}

// Cursor returns the engine sequence up to which shard's trades are posted (0 if never).
func (l *Ledger) Cursor(ctx context.Context, shard int) (uint64, error) {
	var seq int64
	err := l.DB.QueryRowContext(ctx, `SELECT seq FROM ledger_cursor WHERE shard = $1`, shard).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return uint64(seq), err
}

// Balance returns an account's balance in cents (0 if it has no postings).
func (l *Ledger) Balance(ctx context.Context, owner, kind string) (int64, error) {
	var v int64
	err := l.DB.QueryRowContext(ctx, `SELECT coalesce(b.amount_minor, 0) FROM accounts a
		LEFT JOIN balances b ON b.account_id = a.id
		WHERE a.owner = $1 AND a.kind = $2 AND a.currency = $3`, owner, kind, Currency).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return v, err
}

// Balances returns every account balance of owner by kind.
func (l *Ledger) Balances(ctx context.Context, owner string) (map[string]int64, error) {
	rows, err := l.DB.QueryContext(ctx, `SELECT a.kind, coalesce(b.amount_minor, 0) FROM accounts a
		LEFT JOIN balances b ON b.account_id = a.id WHERE a.owner = $1 AND a.currency = $2`, owner, Currency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var k string
		var v int64
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// Position is an account's net contracts in one instrument (positive = long).
type Position struct {
	Account string
	Symbol  string
	NetQty  int64
}

// Positions returns the non-zero positions of account ("" = every account), by symbol.
func (l *Ledger) Positions(ctx context.Context, account string) ([]Position, error) {
	rows, err := l.DB.QueryContext(ctx, `SELECT account, symbol, net_qty FROM positions
		WHERE $1 = '' OR account = $1 ORDER BY account, symbol`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Position
	for rows.Next() {
		var p Position
		if err := rows.Scan(&p.Account, &p.Symbol, &p.NetQty); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// TradeRow is a persisted trade.
type TradeRow struct {
	Shard      int
	TradeID    uint64
	Seq        uint64
	TSNanos    int64
	Symbol     string
	PriceCents int64
	Qty        int64
	Aggressor  string
}

// RecentTrades returns up to limit trades per symbol at or after sinceNanos, oldest first,
// for every symbol (used to rebuild the tape and candles on start).
func (l *Ledger) RecentTrades(ctx context.Context, sinceNanos int64, limit int) ([]TradeRow, error) {
	rows, err := l.DB.QueryContext(ctx, `SELECT shard, trade_id, engine_seq, ts_ns, symbol, price_cents, qty, aggressor FROM (
			SELECT *, row_number() OVER (PARTITION BY symbol ORDER BY ts_ns DESC, shard, trade_id DESC) AS rn
			FROM trades WHERE ts_ns >= $1) t
		WHERE rn <= $2 ORDER BY ts_ns, shard, trade_id`, sinceNanos, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TradeRow
	for rows.Next() {
		var r TradeRow
		var id, seq int64
		if err := rows.Scan(&r.Shard, &id, &seq, &r.TSNanos, &r.Symbol, &r.PriceCents, &r.Qty, &r.Aggressor); err != nil {
			return nil, err
		}
		r.TradeID, r.Seq = uint64(id), uint64(seq)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Report is the result of a reconciliation run.
type Report struct {
	Entries, Postings, Trades int64
	Problems                  []string
}

// OK reports whether reconciliation found no problems.
func (r Report) OK() bool { return len(r.Problems) == 0 }

func (r Report) String() string {
	if r.OK() {
		return fmt.Sprintf("ledger reconciled: %d entries, %d postings, %d trades", r.Entries, r.Postings, r.Trades)
	}
	return "ledger reconciliation failed: " + strings.Join(r.Problems, "; ")
}

// Reconcile checks the ledger's invariants independently of the triggers that enforce them:
// postings sum to zero per currency overall and per entry, balances equal the sum of postings,
// every trade with fees or spot settlement has its entry, and positions net to zero per instrument.
func (l *Ledger) Reconcile(ctx context.Context) (Report, error) {
	var r Report
	tx, err := l.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM journal_entries), (SELECT count(*) FROM postings), (SELECT count(*) FROM trades)`).
		Scan(&r.Entries, &r.Postings, &r.Trades); err != nil {
		return r, err
	}
	checks := []struct{ label, q string }{
		{"currency does not net to zero", `SELECT a.currency || ' ' || sum(p.amount_minor) FROM postings p JOIN accounts a ON a.id = p.account_id
			GROUP BY a.currency HAVING sum(p.amount_minor) <> 0`},
		{"unbalanced entry", `SELECT p.entry_id::text FROM postings p JOIN accounts a ON a.id = p.account_id
			GROUP BY p.entry_id, a.currency HAVING sum(p.amount_minor) <> 0 LIMIT 20`},
		{"entry with fewer than two postings", `SELECT e.id::text FROM journal_entries e LEFT JOIN postings p ON p.entry_id = e.id
			GROUP BY e.id HAVING count(p.*) < 2 LIMIT 20`},
		{"balance differs from postings", `SELECT a.id || ' ' || a.owner || '/' || a.kind FROM accounts a
			LEFT JOIN balances b ON b.account_id = a.id
			LEFT JOIN (SELECT account_id, sum(amount_minor) AS s FROM postings GROUP BY account_id) p ON p.account_id = a.id
			WHERE coalesce(b.amount_minor, 0) <> coalesce(p.s, 0) LIMIT 20`},
		{"position does not net to zero", `SELECT symbol FROM positions GROUP BY symbol HAVING sum(net_qty) <> 0 LIMIT 20`},
		{"cost resets of a settlement do not net to zero", `SELECT symbol || ' at ' || engine_seq FROM cost_resets
			GROUP BY shard, engine_seq, symbol HAVING sum(delta_cost) <> 0 LIMIT 20`},
		{"position adjustments do not net to zero", `SELECT ref FROM position_adjustments GROUP BY ref, symbol
			HAVING sum(qty) <> 0 OR sum(cost) <> 0 LIMIT 20`},
		{"trade cursor behind posted trades", `SELECT t.shard::text FROM trades t LEFT JOIN ledger_cursor c ON c.shard = t.shard
			GROUP BY t.shard, c.seq HAVING max(t.engine_seq) > coalesce(c.seq, 0)`},
	}
	if l.Fees.TakerCents > 0 || l.Fees.MakerCents > 0 {
		checks = append(checks, struct{ label, q string }{"trade without ledger entry",
			`SELECT 's' || t.shard || ':t' || t.trade_id FROM trades t
			LEFT JOIN journal_entries e ON e.ref_type = 'trade' AND e.ref_id = 's' || t.shard || ':t' || t.trade_id
			WHERE e.id IS NULL LIMIT 20`})
	}
	for _, c := range checks {
		rows, err := tx.QueryContext(ctx, c.q)
		if err != nil {
			return r, fmt.Errorf("%s: %w", c.label, err)
		}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				rows.Close()
				return r, err
			}
			r.Problems = append(r.Problems, c.label+": "+s)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return r, err
		}
	}
	return r, nil
}

// Bar is one OHLCV candle aggregated from persisted trades (prices in cents).
type Bar struct {
	Symbol                 string
	Time                   int64 // bucket start, unix seconds, UTC-aligned
	Open, High, Low, Close int64
	Volume, Trades         int64
}

// Candles aggregates persisted trades into bars of widthSec seconds, the most recent limit bars
// per symbol, oldest first. Bars are derived data: they are rebuilt from the trade tape on start.
func (l *Ledger) Candles(ctx context.Context, widthSec int64, limit int) ([]Bar, error) {
	if widthSec <= 0 {
		return nil, errors.New("candle width must be positive")
	}
	rows, err := l.DB.QueryContext(ctx, `SELECT symbol, b, o, h, lo, c, v, n FROM (
			SELECT symbol, b,
				(array_agg(price_cents ORDER BY ts_ns, shard, trade_id))[1] AS o,
				max(price_cents) AS h, min(price_cents) AS lo,
				(array_agg(price_cents ORDER BY ts_ns DESC, shard DESC, trade_id DESC))[1] AS c,
				sum(qty)::bigint AS v, count(*) AS n,
				row_number() OVER (PARTITION BY symbol ORDER BY b DESC) AS rn
			FROM (SELECT *, (ts_ns / 1000000000) / $1 * $1 AS b FROM trades) t
			GROUP BY symbol, b) x
		WHERE rn <= $2 ORDER BY symbol, b`, widthSec, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bar
	for rows.Next() {
		var b Bar
		if err := rows.Scan(&b.Symbol, &b.Time, &b.Open, &b.High, &b.Low, &b.Close, &b.Volume, &b.Trades); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Holding is an account's net position in one instrument with its cost: the sum over its trades
// of signed quantity × price in cents per unit (multiply by contract size for money).
type Holding struct {
	Account   string
	Symbol    string
	NetQty    int64
	CostTicks int64 // Σ signed qty × price cents per unit
}

// Holdings returns every account's holdings, including flat ones with a non-zero cost
// (realised profit or loss not yet settled). Cost includes variation-settlement resets.
func (l *Ledger) Holdings(ctx context.Context) ([]Holding, error) {
	rows, err := l.DB.QueryContext(ctx, `SELECT account, symbol, sum(q)::bigint, sum(c)::bigint FROM (
			SELECT buyer AS account, symbol, qty AS q, qty * price_cents AS c FROM trades
			UNION ALL
			SELECT seller, symbol, -qty, -qty * price_cents FROM trades
			UNION ALL
			SELECT account, symbol, 0, delta_cost FROM cost_resets
			UNION ALL
			SELECT account, symbol, qty, cost FROM position_adjustments) t
		GROUP BY account, symbol ORDER BY account, symbol`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Holding
	for rows.Next() {
		var h Holding
		if err := rows.Scan(&h.Account, &h.Symbol, &h.NetQty, &h.CostTicks); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// AllBalances returns every account balance as owner → kind → cents.
func (l *Ledger) AllBalances(ctx context.Context) (map[string]map[string]int64, error) {
	rows, err := l.DB.QueryContext(ctx, `SELECT a.owner, a.kind, b.amount_minor FROM accounts a
		JOIN balances b ON b.account_id = a.id WHERE a.currency = $1`, Currency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]int64{}
	for rows.Next() {
		var o, k string
		var v int64
		if err := rows.Scan(&o, &k, &v); err != nil {
			return nil, err
		}
		if out[o] == nil {
			out[o] = map[string]int64{}
		}
		out[o][k] = v
	}
	return out, rows.Err()
}

// Leg is one posting of an entry written by another package (e.g. delivery).
type Leg struct {
	Owner, Kind string
	Cents       int64
}

// InTx runs fn in a transaction, retrying on serialization failures and deadlocks.
func (l *Ledger) InTx(ctx context.Context, fn func(*sql.Tx) error) error { return l.inTx(ctx, fn) }

// PostEntry writes one balanced entry inside tx, once per (refType, refID); it reports whether
// the entry was new.
func PostEntry(ctx context.Context, tx *sql.Tx, refType, refID string, ts time.Time, legs []Leg) (bool, error) {
	e := entry{kind: refType, refType: refType, refID: refID, ts: ts}
	for _, g := range legs {
		e.legs = append(e.legs, posting{acctKey{g.Owner, g.Kind}, g.Cents})
	}
	n, err := writeEntries(ctx, tx, []entry{e})
	return n == 1, err
}
