-- No Harvest Wasted (ARCHITECTURE.md §12). Applied by rescue.Service.Init; idempotent.
-- Simulation mode (D1): every lot, destination and plan here is simulated.
CREATE TABLE IF NOT EXISTS rescue_lots (
    seq            bigserial PRIMARY KEY,
    id             text   NOT NULL UNIQUE,
    owner          text   NOT NULL,
    product        text   NOT NULL,
    variety        text   NOT NULL DEFAULT '',
    grade          text   NOT NULL,
    kg             bigint NOT NULL CHECK (kg > 0),
    location       jsonb  NOT NULL,
    country        text   NOT NULL,
    storage        text   NOT NULL CHECK (storage IN ('cold', 'ambient')),
    storage_temp_c bigint NOT NULL,
    harvested_ms   bigint NOT NULL,
    sell_by_ms     bigint NOT NULL DEFAULT 0,
    floor_cents_t  bigint NOT NULL DEFAULT 0 CHECK (floor_cents_t >= 0),
    status         text   NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'withdrawn')),
    created_ms     bigint NOT NULL
);
CREATE INDEX IF NOT EXISTS rescue_lots_owner ON rescue_lots (owner, seq);
CREATE INDEX IF NOT EXISTS rescue_lots_open ON rescue_lots (seq) WHERE status = 'open';

CREATE TABLE IF NOT EXISTS rescue_destinations (
    id         text   PRIMARY KEY,
    data       jsonb  NOT NULL,
    active     boolean NOT NULL DEFAULT true,
    updated_ms bigint NOT NULL
);

-- Append-only history: lot submitted/withdrawn, destination changes, optimiser plans.
CREATE TABLE IF NOT EXISTS rescue_events (
    id     bigserial PRIMARY KEY,
    ts_ms  bigint NOT NULL,
    actor  text   NOT NULL,
    kind   text   NOT NULL,
    lot_id text   NOT NULL DEFAULT '',
    data   jsonb  NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS rescue_events_kind ON rescue_events (kind, id);
CREATE OR REPLACE FUNCTION rescue_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'rescue_events is append-only';
END $$;
DROP TRIGGER IF EXISTS rescue_events_append_only ON rescue_events;
CREATE TRIGGER rescue_events_append_only BEFORE UPDATE OR DELETE ON rescue_events
    FOR EACH ROW EXECUTE FUNCTION rescue_events_append_only();
DROP TRIGGER IF EXISTS rescue_events_no_truncate ON rescue_events;
CREATE TRIGGER rescue_events_no_truncate BEFORE TRUNCATE ON rescue_events
    FOR EACH STATEMENT EXECUTE FUNCTION rescue_events_append_only();

-- Fast sales (offers, clock auctions, standing orders) and the simulated shipments they create.
ALTER TABLE rescue_lots ADD COLUMN IF NOT EXISTS sold_kg bigint NOT NULL DEFAULT 0;
ALTER TABLE rescue_lots DROP CONSTRAINT IF EXISTS rescue_lots_status_check;
ALTER TABLE rescue_lots ADD CONSTRAINT rescue_lots_status_check CHECK (status IN ('open', 'withdrawn', 'sold'));
ALTER TABLE rescue_lots DROP CONSTRAINT IF EXISTS rescue_lots_sold_kg_check;
ALTER TABLE rescue_lots ADD CONSTRAINT rescue_lots_sold_kg_check CHECK (sold_kg >= 0 AND sold_kg <= kg);

CREATE TABLE IF NOT EXISTS rescue_offers (
    seq        bigserial PRIMARY KEY,
    id         text   NOT NULL UNIQUE,
    lot_id     text   NOT NULL REFERENCES rescue_lots (id),
    kind       text   NOT NULL CHECK (kind IN ('instant', 'clock')),
    state      text   NOT NULL CHECK (state IN ('open', 'accepted', 'expired', 'withdrawn')),
    data       jsonb  NOT NULL,
    expires_ms bigint NOT NULL,
    created_ms bigint NOT NULL
);
CREATE INDEX IF NOT EXISTS rescue_offers_lot ON rescue_offers (lot_id, seq);
CREATE INDEX IF NOT EXISTS rescue_offers_open ON rescue_offers (seq) WHERE state = 'open';

CREATE TABLE IF NOT EXISTS rescue_standing_orders (
    seq        bigserial PRIMARY KEY,
    id         text   NOT NULL UNIQUE,
    account    text   NOT NULL,
    data       jsonb  NOT NULL,
    created_ms bigint NOT NULL
);
CREATE INDEX IF NOT EXISTS rescue_standing_orders_account ON rescue_standing_orders (account, seq);

CREATE TABLE IF NOT EXISTS rescue_shipments (
    seq           bigserial PRIMARY KEY,
    id            text   NOT NULL UNIQUE,
    lot_id        text   NOT NULL REFERENCES rescue_lots (id),
    source        text   NOT NULL, -- offer or standing order id
    farmer        text   NOT NULL,
    buyer         text   NOT NULL,
    kg            bigint NOT NULL CHECK (kg > 0),
    price_cents_t bigint NOT NULL CHECK (price_cents_t >= 0),
    state         text   NOT NULL,
    data          jsonb  NOT NULL,
    created_ms    bigint NOT NULL
);
CREATE INDEX IF NOT EXISTS rescue_shipments_farmer ON rescue_shipments (farmer, seq);
CREATE INDEX IF NOT EXISTS rescue_shipments_buyer ON rescue_shipments (buyer, seq);

-- R5: inspection-gated simulated escrow on every rescue deal.
ALTER TABLE rescue_shipments ADD COLUMN IF NOT EXISTS escrow jsonb NOT NULL DEFAULT '{}';
ALTER TABLE rescue_shipments ADD COLUMN IF NOT EXISTS escrow_state text NOT NULL DEFAULT 'held';
CREATE INDEX IF NOT EXISTS rescue_shipments_escrow ON rescue_shipments (escrow_state, seq);

-- R1: farm-level traceability, carried from lot to shipment. R2: cooperative members.
ALTER TABLE rescue_lots ADD COLUMN IF NOT EXISTS trace jsonb NOT NULL DEFAULT '{}';
ALTER TABLE rescue_shipments ADD COLUMN IF NOT EXISTS trace jsonb NOT NULL DEFAULT 'null';
CREATE TABLE IF NOT EXISTS rescue_coop_members (
    coop       text    NOT NULL,
    id         text    NOT NULL,
    name       text    NOT NULL,
    village    text    NOT NULL DEFAULT '',
    active     boolean NOT NULL DEFAULT true,
    created_ms bigint  NOT NULL,
    PRIMARY KEY (coop, id)
);

-- R3: buyer tenders (reverse auction) and sellers' bids. R4: in-app alerts.
CREATE TABLE IF NOT EXISTS rescue_tenders (
    seq        bigserial PRIMARY KEY,
    id         text   NOT NULL UNIQUE,
    buyer      text   NOT NULL,
    product    text   NOT NULL,
    state      text   NOT NULL CHECK (state IN ('open', 'filled', 'closed')),
    closes_ms  bigint NOT NULL,
    data       jsonb  NOT NULL
);
CREATE INDEX IF NOT EXISTS rescue_tenders_buyer ON rescue_tenders (buyer, seq);
CREATE INDEX IF NOT EXISTS rescue_tenders_open ON rescue_tenders (closes_ms) WHERE state = 'open';
CREATE TABLE IF NOT EXISTS rescue_tender_bids (
    seq        bigserial PRIMARY KEY,
    id         text   NOT NULL UNIQUE,
    tender_id  text   NOT NULL REFERENCES rescue_tenders (id),
    seller     text   NOT NULL,
    lot_id     text   NOT NULL REFERENCES rescue_lots (id),
    cents_t    bigint NOT NULL CHECK (cents_t > 0),
    state      text   NOT NULL CHECK (state IN ('open', 'awarded', 'replaced', 'lost')),
    data       jsonb  NOT NULL
);
CREATE INDEX IF NOT EXISTS rescue_tender_bids_tender ON rescue_tender_bids (tender_id, seq);
CREATE TABLE IF NOT EXISTS rescue_alerts (
    id         bigserial PRIMARY KEY,
    account    text    NOT NULL,
    kind       text    NOT NULL,
    ref        text    NOT NULL,
    text       text    NOT NULL,
    created_ms bigint  NOT NULL,
    read       boolean NOT NULL DEFAULT false
);
CREATE INDEX IF NOT EXISTS rescue_alerts_account ON rescue_alerts (account, id);

-- Shipment passport: a public code (the QR) per shipment, issued on request by a party.
ALTER TABLE rescue_shipments ADD COLUMN IF NOT EXISTS passport text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS rescue_shipments_passport ON rescue_shipments (passport) WHERE passport <> '';

-- Live & Freshness (freshness.go): the seller's last report or confirmation, and the No Harvest
-- Wasted record fields (category, chain stage, region, reason, recurrence).
ALTER TABLE rescue_lots ADD COLUMN IF NOT EXISTS updated_ms bigint NOT NULL DEFAULT 0;
ALTER TABLE rescue_lots ADD COLUMN IF NOT EXISTS details jsonb NOT NULL DEFAULT '{}';
UPDATE rescue_lots SET updated_ms = created_ms WHERE updated_ms = 0;

-- Exchange sharing (exchange.go): live lots listed on the exchange's rescue board.
CREATE TABLE IF NOT EXISTS rescue_exchange_shares (
    seq         bigserial PRIMARY KEY,
    id          text   NOT NULL UNIQUE,
    lot_id      text   NOT NULL REFERENCES rescue_lots (id),
    owner       text   NOT NULL,
    symbol      text   NOT NULL DEFAULT '',
    kg          bigint NOT NULL CHECK (kg >= 0),
    ask_cents_t bigint NOT NULL CHECK (ask_cents_t > 0),
    state       text   NOT NULL CHECK (state IN ('listed', 'withdrawn', 'sold')),
    expires_ms  bigint NOT NULL,
    created_ms  bigint NOT NULL
);
CREATE INDEX IF NOT EXISTS rescue_exchange_shares_listed ON rescue_exchange_shares (symbol, seq) WHERE state = 'listed';
CREATE INDEX IF NOT EXISTS rescue_exchange_shares_owner ON rescue_exchange_shares (owner, seq);
CREATE UNIQUE INDEX IF NOT EXISTS rescue_exchange_shares_one_per_lot ON rescue_exchange_shares (lot_id) WHERE state = 'listed';
