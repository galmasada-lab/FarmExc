-- FarmExc double-entry ledger (ARCHITECTURE.md §5). Applied by ledger.Open inside one transaction,
-- guarded by an advisory lock; every statement is idempotent so it can run on every start.
-- Money is integer minor units (cents). Simulation mode only: the meta row is pinned to
-- 'simulation' by a CHECK constraint (ARCHITECTURE.md D1).

CREATE TABLE IF NOT EXISTS ledger_meta (
    id      boolean PRIMARY KEY DEFAULT true CHECK (id),
    mode    text NOT NULL CHECK (mode = 'simulation'),
    version int  NOT NULL
);
INSERT INTO ledger_meta (mode, version) VALUES ('simulation', 1) ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS accounts (
    id       bigserial PRIMARY KEY,
    owner    text NOT NULL CHECK (owner ~ '^[a-z0-9_-]{3,32}$'),
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    kind     text NOT NULL CHECK (kind IN ('cash', 'margin_locked', 'fees', 'settlement', 'default_fund', 'sim_funding')),
    UNIQUE (owner, currency, kind)
);

CREATE TABLE IF NOT EXISTS journal_entries (
    id         bigserial PRIMARY KEY,
    ts         timestamptz NOT NULL,
    kind       text NOT NULL,
    ref_type   text NOT NULL,
    ref_id     text NOT NULL,
    shard      int,
    engine_seq bigint,
    txid       bigint NOT NULL DEFAULT txid_current(),
    UNIQUE (ref_type, ref_id)
);

CREATE TABLE IF NOT EXISTS postings (
    entry_id     bigint NOT NULL REFERENCES journal_entries (id),
    account_id   bigint NOT NULL REFERENCES accounts (id),
    amount_minor bigint NOT NULL CHECK (amount_minor <> 0)
);
CREATE INDEX IF NOT EXISTS postings_entry ON postings (entry_id);
CREATE INDEX IF NOT EXISTS postings_account ON postings (account_id);

CREATE TABLE IF NOT EXISTS balances (
    account_id   bigint PRIMARY KEY REFERENCES accounts (id),
    amount_minor bigint NOT NULL,
    as_of_entry  bigint NOT NULL
);

-- Persisted trade tape (replaces the in-memory tape on restart). One row per engine trade.
CREATE TABLE IF NOT EXISTS trades (
    shard       int    NOT NULL,
    trade_id    bigint NOT NULL,
    engine_seq  bigint NOT NULL,
    ts          timestamptz NOT NULL,
    ts_ns       bigint NOT NULL,
    symbol      text   NOT NULL,
    price_cents bigint NOT NULL CHECK (price_cents > 0),
    qty         bigint NOT NULL CHECK (qty > 0),
    buyer       text   NOT NULL,
    seller      text   NOT NULL,
    aggressor   text   NOT NULL CHECK (aggressor IN ('buy', 'sell')),
    notional_cents bigint NOT NULL CHECK (notional_cents > 0),
    PRIMARY KEY (shard, trade_id)
);
CREATE INDEX IF NOT EXISTS trades_symbol_ts ON trades (symbol, ts_ns);
-- An account's own trade history (GET /api/v1/fills), newest first.
CREATE INDEX IF NOT EXISTS trades_buyer_ts ON trades (buyer, ts_ns);
CREATE INDEX IF NOT EXISTS trades_seller_ts ON trades (seller, ts_ns);

-- Daily variation settlement (futures). One marker per settled session end, and per account the
-- cost-basis adjustment that moved its unrealised P&L into cash (cost := position × settlement).
CREATE TABLE IF NOT EXISTS settlements (
    shard            int    NOT NULL,
    engine_seq       bigint NOT NULL,
    symbol           text   NOT NULL,
    ts               timestamptz NOT NULL,
    settlement_cents bigint NOT NULL CHECK (settlement_cents > 0),
    PRIMARY KEY (shard, engine_seq, symbol)
);
CREATE TABLE IF NOT EXISTS cost_resets (
    shard      int    NOT NULL,
    engine_seq bigint NOT NULL,
    symbol     text   NOT NULL,
    account    text   NOT NULL,
    delta_cost bigint NOT NULL,
    PRIMARY KEY (shard, engine_seq, symbol, account)
);
CREATE INDEX IF NOT EXISTS cost_resets_symbol ON cost_resets (symbol);
CREATE INDEX IF NOT EXISTS trades_symbol_seq ON trades (symbol, engine_seq);

-- How far each shard's journal has been posted (the only mutable bookkeeping row besides balances).
CREATE TABLE IF NOT EXISTS ledger_cursor (
    shard int PRIMARY KEY,
    seq   bigint NOT NULL
);

-- Physical settlement (ARCHITECTURE.md §6). A spot trade opens an escrow: the buyer's cash is
-- already in their settlement account; the seller delivers a warehouse receipt; after
-- inspection the money is released to the seller (or refunded to the buyer) and both spot
-- positions are closed by a position adjustment, since the obligation is fulfilled.
CREATE TABLE IF NOT EXISTS receipts (
    id         bigserial PRIMARY KEY,
    product    text   NOT NULL,
    grade      text   NOT NULL,
    units      bigint NOT NULL CHECK (units > 0),
    location   text   NOT NULL,
    warehouse  text   NOT NULL,
    owner      text   NOT NULL CHECK (owner ~ '^[a-z0-9_-]{3,32}$'),
    status     text   NOT NULL CHECK (status IN ('free', 'encumbered', 'split', 'cancelled')),
    parent     bigint REFERENCES receipts (id),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS receipts_owner ON receipts (owner);

CREATE TABLE IF NOT EXISTS escrows (
    id             text   PRIMARY KEY, -- s<shard>:t<tradeId>
    symbol         text   NOT NULL,
    product        text   NOT NULL,
    buyer          text   NOT NULL,
    seller         text   NOT NULL,
    qty            bigint NOT NULL CHECK (qty > 0),
    units          bigint NOT NULL CHECK (units > 0),
    price_cents    bigint NOT NULL CHECK (price_cents > 0),
    notional_cents bigint NOT NULL CHECK (notional_cents > 0),
    state          text   NOT NULL CHECK (state IN ('funded', 'goods_in_transit', 'inspected', 'disputed', 'released', 'refunded')),
    receipt_id     bigint REFERENCES receipts (id),
    deadline       timestamptz NOT NULL,
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS escrows_buyer ON escrows (buyer);
CREATE INDEX IF NOT EXISTS escrows_seller ON escrows (seller);
CREATE INDEX IF NOT EXISTS escrows_open ON escrows (deadline) WHERE state IN ('funded', 'goods_in_transit', 'inspected', 'disputed');

CREATE TABLE IF NOT EXISTS escrow_events (
    id         bigserial PRIMARY KEY,
    escrow_id  text NOT NULL REFERENCES escrows (id),
    ts         timestamptz NOT NULL,
    actor      text NOT NULL,
    from_state text,
    to_state   text NOT NULL,
    detail     text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS escrow_events_escrow ON escrow_events (escrow_id);

CREATE TABLE IF NOT EXISTS inspections (
    id            bigserial PRIMARY KEY,
    escrow_id     text    NOT NULL REFERENCES escrows (id),
    inspector     text    NOT NULL,
    ts            timestamptz NOT NULL,
    passed        boolean NOT NULL,
    grade         text    NOT NULL,
    notes         text    NOT NULL DEFAULT '',
    report_sha256 text    NOT NULL CHECK (report_sha256 ~ '^[0-9a-f]{64}$')
);

-- Position changes that are not trades (delivery closes spot positions). Net zero per ref.
CREATE TABLE IF NOT EXISTS position_adjustments (
    ref        text   NOT NULL,
    account    text   NOT NULL,
    symbol     text   NOT NULL,
    qty        bigint NOT NULL,
    cost       bigint NOT NULL, -- Σ qty × price cents per unit, like trades
    PRIMARY KEY (ref, account, symbol)
);

CREATE OR REPLACE VIEW positions AS
    SELECT account, symbol, sum(qty)::bigint AS net_qty
    FROM (SELECT buyer AS account, symbol, qty FROM trades
          UNION ALL
          SELECT seller, symbol, -qty FROM trades
          UNION ALL
          SELECT account, symbol, qty FROM position_adjustments) t
    GROUP BY account, symbol
    HAVING sum(qty) <> 0;

-- Append-only: rows of these tables can never be changed or removed.
CREATE OR REPLACE FUNCTION farmexc_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'farmexc ledger: % on % is not allowed (append-only)', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'insufficient_privilege';
END $$;

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['journal_entries', 'postings', 'trades', 'accounts', 'settlements', 'cost_resets', 'escrow_events', 'inspections', 'position_adjustments'] LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS %I_append_only ON %I', t, t);
        EXECUTE format('CREATE TRIGGER %I_append_only BEFORE UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION farmexc_append_only()', t, t);
        EXECUTE format('DROP TRIGGER IF EXISTS %I_no_truncate ON %I', t, t);
        EXECUTE format('CREATE TRIGGER %I_no_truncate BEFORE TRUNCATE ON %I FOR EACH STATEMENT EXECUTE FUNCTION farmexc_append_only()', t, t);
    END LOOP;
END $$;

-- Balances are written only by the postings trigger (pg_trigger_depth() > 0), never directly.
CREATE OR REPLACE FUNCTION farmexc_balances_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF pg_trigger_depth() < 2 THEN
        RAISE EXCEPTION 'farmexc ledger: balances are maintained by postings only'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'farmexc ledger: balances cannot be deleted' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS balances_guard ON balances;
CREATE TRIGGER balances_guard BEFORE INSERT OR UPDATE OR DELETE ON balances
    FOR EACH ROW EXECUTE FUNCTION farmexc_balances_guard();
DROP TRIGGER IF EXISTS balances_no_truncate ON balances;
CREATE TRIGGER balances_no_truncate BEFORE TRUNCATE ON balances
    FOR EACH STATEMENT EXECUTE FUNCTION farmexc_append_only();

-- After each INSERT into postings: postings may only be added to entries created in the same
-- transaction (so a committed, balanced entry can never be extended), and balances are updated
-- once per account, in account order (no deadlocks between concurrent writers).
CREATE OR REPLACE FUNCTION farmexc_postings_after() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM new_rows n JOIN journal_entries e ON e.id = n.entry_id
               WHERE e.txid <> txid_current()) THEN
        RAISE EXCEPTION 'farmexc ledger: postings can only be added to an entry in the transaction that created it'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    INSERT INTO balances AS b (account_id, amount_minor, as_of_entry)
        SELECT account_id, sum(amount_minor), max(entry_id) FROM new_rows
        GROUP BY account_id ORDER BY account_id
    ON CONFLICT (account_id) DO UPDATE
        SET amount_minor = b.amount_minor + excluded.amount_minor,
            as_of_entry  = greatest(b.as_of_entry, excluded.as_of_entry);
    RETURN NULL;
END $$;
DROP TRIGGER IF EXISTS postings_after ON postings;
CREATE TRIGGER postings_after AFTER INSERT ON postings
    REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION farmexc_postings_after();

-- At commit, every new entry must have at least two postings summing to zero in each currency.
CREATE OR REPLACE FUNCTION farmexc_entry_balanced() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE n int; bad text;
BEGIN
    SELECT count(*) INTO n FROM postings WHERE entry_id = NEW.id;
    IF n < 2 THEN
        RAISE EXCEPTION 'farmexc ledger: entry % (% %) has % postings; at least 2 required',
            NEW.id, NEW.ref_type, NEW.ref_id, n USING ERRCODE = 'check_violation';
    END IF;
    SELECT a.currency INTO bad FROM postings p JOIN accounts a ON a.id = p.account_id
        WHERE p.entry_id = NEW.id GROUP BY a.currency HAVING sum(p.amount_minor) <> 0 LIMIT 1;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'farmexc ledger: entry % (% %) does not balance in %',
            NEW.id, NEW.ref_type, NEW.ref_id, bad USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END $$;
DROP TRIGGER IF EXISTS journal_entries_balanced ON journal_entries;
CREATE CONSTRAINT TRIGGER journal_entries_balanced AFTER INSERT ON journal_entries
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION farmexc_entry_balanced();
