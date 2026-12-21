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
-- How the settlement price was found (session.Decide): vwap, mid, thin_vwap, spread, prior.
ALTER TABLE settlements ADD COLUMN IF NOT EXISTS method text NOT NULL DEFAULT '';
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

-- Participant profiles and the operator's identity (KYC) review (ARCHITECTURE.md §8, D10).
-- Simulated: no identity documents are collected. A profile holds the participant type and the
-- beneficial owner that wash-trade surveillance groups accounts by; plan is the revenue tier
-- (free by default, D10). The profile row is current state; kyc_events is the append-only history.
CREATE TABLE IF NOT EXISTS kyc_profiles (
    account          text   PRIMARY KEY CHECK (account ~ '^[a-z0-9_-]{3,32}$'),
    account_type     text   NOT NULL CHECK (account_type IN ('farmer', 'cooperative', 'trader', 'institution', 'broker', 'landowner', 'investor', 'input_supplier')),
    legal_name       text   NOT NULL,
    country          text   NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
    organisation     text   NOT NULL DEFAULT '',
    beneficial_owner text   NOT NULL,
    owner_key        text   NOT NULL,
    plan             text   NOT NULL DEFAULT 'free',
    status           text   NOT NULL CHECK (status IN ('submitted', 'approved', 'rejected')),
    submitted_ms     bigint NOT NULL,
    decided_ms       bigint,
    decided_by       text   NOT NULL DEFAULT '',
    note             text   NOT NULL DEFAULT ''
);
-- Cooperatives (BACKLOG R2) register lots for member farmers.
ALTER TABLE kyc_profiles DROP CONSTRAINT IF EXISTS kyc_profiles_account_type_check;
ALTER TABLE kyc_profiles ADD CONSTRAINT kyc_profiles_account_type_check
    CHECK (account_type IN ('farmer', 'cooperative', 'trader', 'institution', 'broker', 'landowner', 'investor', 'input_supplier'));
CREATE INDEX IF NOT EXISTS kyc_profiles_status ON kyc_profiles (status, submitted_ms);
CREATE INDEX IF NOT EXISTS kyc_profiles_owner ON kyc_profiles (owner_key) WHERE status = 'approved';

CREATE TABLE IF NOT EXISTS kyc_events (
    id      bigserial PRIMARY KEY,
    account text   NOT NULL REFERENCES kyc_profiles (account),
    ts_ms   bigint NOT NULL,
    actor   text   NOT NULL,
    action  text   NOT NULL CHECK (action IN ('submitted', 'approved', 'rejected')),
    note    text   NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS kyc_events_account ON kyc_events (account);
DROP TRIGGER IF EXISTS kyc_events_append_only ON kyc_events;
CREATE TRIGGER kyc_events_append_only BEFORE UPDATE OR DELETE ON kyc_events
    FOR EACH ROW EXECUTE FUNCTION farmexc_append_only();
DROP TRIGGER IF EXISTS kyc_events_no_truncate ON kyc_events;
CREATE TRIGGER kyc_events_no_truncate BEFORE TRUNCATE ON kyc_events
    FOR EACH STATEMENT EXECUTE FUNCTION farmexc_append_only();

-- Market surveillance alerts (ARCHITECTURE.md §8): raised by the detector from the engine's
-- committed events, reviewed by the operator. ref makes raising idempotent. Only the review
-- fields change, once (open → dismissed | escalated); alert_events keeps the history.
CREATE TABLE IF NOT EXISTS surveillance_alerts (
    id        bigserial PRIMARY KEY,
    ref       text   NOT NULL UNIQUE,
    kind      text   NOT NULL CHECK (kind IN ('wash_trade', 'spoofing', 'layering', 'order_to_trade', 'large_trader')),
    symbol    text   NOT NULL DEFAULT '',
    accounts  text[] NOT NULL,
    ts_ms     bigint NOT NULL,
    summary   text   NOT NULL,
    detail    jsonb  NOT NULL DEFAULT '{}',
    status    text   NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'dismissed', 'escalated')),
    closed_by text   NOT NULL DEFAULT '',
    closed_ms bigint,
    note      text   NOT NULL DEFAULT ''
);
-- 21 Dec 2026: large-trader reports (risk.Engine.OnLargeTrader) join the alert kinds.
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'surveillance_alerts_kind_check'
                   AND pg_get_constraintdef(oid) LIKE '%large_trader%') THEN
        ALTER TABLE surveillance_alerts DROP CONSTRAINT IF EXISTS surveillance_alerts_kind_check;
        ALTER TABLE surveillance_alerts ADD CONSTRAINT surveillance_alerts_kind_check
            CHECK (kind IN ('wash_trade', 'spoofing', 'layering', 'order_to_trade', 'large_trader'));
    END IF;
END $$;
CREATE INDEX IF NOT EXISTS surveillance_alerts_open ON surveillance_alerts (ts_ms) WHERE status = 'open';

CREATE OR REPLACE FUNCTION farmexc_alert_review_once() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status <> 'open' OR NEW.status = 'open'
       OR (NEW.id, NEW.ref, NEW.kind, NEW.symbol, NEW.accounts, NEW.ts_ms, NEW.summary, NEW.detail)
          IS DISTINCT FROM (OLD.id, OLD.ref, OLD.kind, OLD.symbol, OLD.accounts, OLD.ts_ms, OLD.summary, OLD.detail) THEN
        RAISE EXCEPTION 'farmexc surveillance: an alert is reviewed once and its facts never change'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS surveillance_alerts_review_once ON surveillance_alerts;
CREATE TRIGGER surveillance_alerts_review_once BEFORE UPDATE ON surveillance_alerts
    FOR EACH ROW EXECUTE FUNCTION farmexc_alert_review_once();
DROP TRIGGER IF EXISTS surveillance_alerts_no_delete ON surveillance_alerts;
CREATE TRIGGER surveillance_alerts_no_delete BEFORE DELETE ON surveillance_alerts
    FOR EACH ROW EXECUTE FUNCTION farmexc_append_only();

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

-- Login credentials (ARCHITECTURE.md §9): one Argon2id password hash per account, in PHC string
-- form. Never the password itself. Written once at account creation; a password change replaces
-- the row (not built yet).
CREATE TABLE IF NOT EXISTS account_credentials (
    account    text   PRIMARY KEY CHECK (account ~ '^[a-z0-9][a-z0-9_-]{2,31}$'),
    hash       text   NOT NULL CHECK (hash LIKE '$argon2id$%'),
    created_ms bigint NOT NULL
);

-- Launch waitlist (audit 7 Dec, P1): people who asked on the public site to be told when FarmExc
-- opens. Opt-in only, one row per email address (lower-case), nothing else is kept. The operator
-- can list and delete rows (a person may ask to be removed).
CREATE TABLE IF NOT EXISTS waitlist_signups (
    id         bigserial PRIMARY KEY,
    email      text   NOT NULL UNIQUE CHECK (email = lower(email) AND length(email) BETWEEN 6 AND 254),
    name       text   NOT NULL CHECK (length(name) BETWEEN 2 AND 80),
    country    text   NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
    role       text   NOT NULL CHECK (role IN ('farmer', 'cooperative', 'buyer', 'processor', 'other')),
    produce    text   NOT NULL DEFAULT '' CHECK (length(produce) <= 120),
    created_ms bigint NOT NULL
);

-- Data consent (BACKLOG G1, /data/ page): two opt-in choices per account, off unless the account
-- turns them on. Every change is kept in consent_events (append-only).
CREATE TABLE IF NOT EXISTS data_consents (
    account             text    PRIMARY KEY CHECK (account ~ '^[a-z0-9][a-z0-9_-]{2,31}$'),
    share_with_buyers   boolean NOT NULL DEFAULT false,
    contact_by_partners boolean NOT NULL DEFAULT false,
    updated_ms          bigint  NOT NULL
);
CREATE TABLE IF NOT EXISTS consent_events (
    id                  bigserial PRIMARY KEY,
    account             text    NOT NULL,
    ts_ms               bigint  NOT NULL,
    share_with_buyers   boolean NOT NULL,
    contact_by_partners boolean NOT NULL
);
CREATE INDEX IF NOT EXISTS consent_events_account ON consent_events (account, ts_ms);
DROP TRIGGER IF EXISTS consent_events_append_only ON consent_events;
DROP TRIGGER IF EXISTS consent_events_no_truncate ON consent_events;
CREATE TRIGGER consent_events_append_only BEFORE UPDATE OR DELETE ON consent_events
    FOR EACH ROW EXECUTE FUNCTION farmexc_append_only();
CREATE TRIGGER consent_events_no_truncate BEFORE TRUNCATE ON consent_events
    FOR EACH STATEMENT EXECUTE FUNCTION farmexc_append_only();

-- Trade documents (ARCHITECTURE.md §6c, package tradedocs): the documents a seller hands in for
-- a deal escrow (phytosanitary, origin, health, analysis certificates, ...). Only the file's
-- SHA-256 fingerprint is kept, never the file. One live (not rejected) document per type and
-- deal; the buyer or the operator accepts or rejects it once. trade_document_events is the
-- append-only history.
CREATE TABLE IF NOT EXISTS trade_documents (
    id           bigserial PRIMARY KEY,
    deal_id      text   NOT NULL CHECK (length(deal_id) BETWEEN 1 AND 128),
    doc_type     text   NOT NULL CHECK (doc_type ~ '^[a-z][a-z0-9_]{1,47}$'),
    issuer       text   NOT NULL CHECK (length(issuer) BETWEEN 2 AND 120),
    number       text   NOT NULL CHECK (length(number) BETWEEN 1 AND 64),
    issued_on    text   NOT NULL CHECK (issued_on ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'),
    sha256       text   NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    submitted_by text   NOT NULL,
    submitted_ms bigint NOT NULL,
    status       text   NOT NULL CHECK (status IN ('submitted', 'accepted', 'rejected')),
    decided_by   text   NOT NULL DEFAULT '',
    decided_ms   bigint,
    note         text   NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS trade_documents_deal ON trade_documents (deal_id, id);
CREATE UNIQUE INDEX IF NOT EXISTS trade_documents_one_live ON trade_documents (deal_id, doc_type) WHERE status <> 'rejected';
CREATE TABLE IF NOT EXISTS trade_document_events (
    id      bigserial PRIMARY KEY,
    doc_id  bigint NOT NULL REFERENCES trade_documents (id),
    ts_ms   bigint NOT NULL,
    actor   text   NOT NULL,
    action  text   NOT NULL CHECK (action IN ('submitted', 'accepted', 'rejected')),
    note    text   NOT NULL DEFAULT ''
);
DROP TRIGGER IF EXISTS trade_document_events_append_only ON trade_document_events;
DROP TRIGGER IF EXISTS trade_document_events_no_truncate ON trade_document_events;
CREATE TRIGGER trade_document_events_append_only BEFORE UPDATE OR DELETE ON trade_document_events
    FOR EACH ROW EXECUTE FUNCTION farmexc_append_only();
CREATE TRIGGER trade_document_events_no_truncate BEFORE TRUNCATE ON trade_document_events
    FOR EACH STATEMENT EXECUTE FUNCTION farmexc_append_only();

-- Sanctions screening (ARCHITECTURE.md §8a, package sanctions). sanctions_lists keeps the latest
-- parsed copy of each official list (UN, EU, OFAC) as gzip JSON, with the download's SHA-256.
-- sanctions_screenings is one row per screening of an account whose result changed; only the
-- review fields change, once (pending → false_positive | confirmed).
CREATE TABLE IF NOT EXISTS sanctions_lists (
    list       text   PRIMARY KEY CHECK (list IN ('un', 'eu', 'ofac')),
    source     text   NOT NULL,
    fetched_ms bigint NOT NULL,
    sha256     text   NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    entries    int    NOT NULL CHECK (entries >= 0),
    data       bytea  NOT NULL
);
CREATE TABLE IF NOT EXISTS sanctions_screenings (
    id          bigserial PRIMARY KEY,
    account     text   NOT NULL,
    ts_ms       bigint NOT NULL,
    names       text   NOT NULL,
    country     text   NOT NULL,
    lists       text   NOT NULL,
    hits        text   NOT NULL,
    result      text   NOT NULL CHECK (result IN ('clear', 'possible_match', 'not_screened')),
    review      text   NOT NULL CHECK (review IN ('none', 'pending', 'false_positive', 'confirmed')),
    reviewed_by text   NOT NULL DEFAULT '',
    reviewed_ms bigint,
    note        text   NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS sanctions_screenings_account ON sanctions_screenings (account, id);
CREATE INDEX IF NOT EXISTS sanctions_screenings_review ON sanctions_screenings (review, id);
CREATE OR REPLACE FUNCTION farmexc_screening_review_once() RETURNS trigger AS $$
BEGIN
    IF OLD.review <> 'pending' OR NEW.account <> OLD.account OR NEW.ts_ms <> OLD.ts_ms OR NEW.names <> OLD.names
        OR NEW.country <> OLD.country OR NEW.lists <> OLD.lists OR NEW.hits <> OLD.hits OR NEW.result <> OLD.result THEN
        RAISE EXCEPTION 'sanctions screenings are append-only; only a pending review can be decided, once';
    END IF;
    RETURN NEW;
END $$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS sanctions_screenings_review_once ON sanctions_screenings;
CREATE TRIGGER sanctions_screenings_review_once BEFORE UPDATE ON sanctions_screenings
    FOR EACH ROW EXECUTE FUNCTION farmexc_screening_review_once();
DROP TRIGGER IF EXISTS sanctions_screenings_no_delete ON sanctions_screenings;
CREATE TRIGGER sanctions_screenings_no_delete BEFORE DELETE ON sanctions_screenings
    FOR EACH ROW EXECUTE FUNCTION farmexc_append_only();
