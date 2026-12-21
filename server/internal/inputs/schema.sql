-- Farm inputs marketplace, input vouchers and input financing (package inputs). Applied by
-- inputs.Service.Init; idempotent. Simulation mode (D1): no money moves and nothing is lent.
CREATE TABLE IF NOT EXISTS input_offers (
    seq      bigserial PRIMARY KEY,
    id       text NOT NULL UNIQUE,
    supplier text NOT NULL,
    category text NOT NULL,
    status   text NOT NULL CHECK (status IN ('open', 'withdrawn')),
    data     jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS input_offers_open ON input_offers (category, seq) WHERE status = 'open';
CREATE INDEX IF NOT EXISTS input_offers_supplier ON input_offers (supplier, seq);

CREATE TABLE IF NOT EXISTS input_vouchers (
    seq             bigserial PRIMARY KEY,
    id              text   NOT NULL UNIQUE,
    sponsor         text   NOT NULL,
    farmer          text   NOT NULL,
    remaining_minor bigint NOT NULL CHECK (remaining_minor >= 0),
    data            jsonb  NOT NULL
);
CREATE INDEX IF NOT EXISTS input_vouchers_farmer ON input_vouchers (farmer, seq);
CREATE INDEX IF NOT EXISTS input_vouchers_sponsor ON input_vouchers (sponsor, seq);

CREATE TABLE IF NOT EXISTS input_orders (
    seq      bigserial PRIMARY KEY,
    id       text NOT NULL UNIQUE,
    offer_id text NOT NULL REFERENCES input_offers (id),
    farmer   text NOT NULL,
    supplier text NOT NULL,
    status   text NOT NULL CHECK (status IN ('requested', 'confirmed', 'delivered', 'cancelled')),
    data     jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS input_orders_farmer ON input_orders (farmer, seq);
CREATE INDEX IF NOT EXISTS input_orders_supplier ON input_orders (supplier, seq);

CREATE TABLE IF NOT EXISTS finance_requests (
    seq    bigserial PRIMARY KEY,
    id     text NOT NULL UNIQUE,
    farmer text NOT NULL,
    status text NOT NULL CHECK (status IN ('open', 'agreed', 'withdrawn')),
    data   jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS finance_requests_open ON finance_requests (seq) WHERE status = 'open';
CREATE INDEX IF NOT EXISTS finance_requests_farmer ON finance_requests (farmer, seq);

CREATE TABLE IF NOT EXISTS finance_offers (
    seq        bigserial PRIMARY KEY,
    id         text NOT NULL UNIQUE,
    request_id text NOT NULL REFERENCES finance_requests (id),
    funder     text NOT NULL,
    status     text NOT NULL CHECK (status IN ('open', 'accepted', 'declined', 'withdrawn')),
    data       jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS finance_offers_request ON finance_offers (request_id, seq);
CREATE INDEX IF NOT EXISTS finance_offers_funder ON finance_offers (funder, seq);
CREATE UNIQUE INDEX IF NOT EXISTS finance_offers_one_open ON finance_offers (request_id, funder) WHERE status = 'open';

-- Append-only log of every action.
CREATE TABLE IF NOT EXISTS input_events (
    seq     bigserial PRIMARY KEY,
    at_ms   bigint NOT NULL,
    actor   text   NOT NULL,
    kind    text   NOT NULL,
    ref     text   NOT NULL,
    data    jsonb  NOT NULL DEFAULT '{}'
);
CREATE OR REPLACE FUNCTION input_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'input_events is append-only'; END $$;
DROP TRIGGER IF EXISTS input_events_no_change ON input_events;
CREATE TRIGGER input_events_no_change BEFORE UPDATE OR DELETE ON input_events
    FOR EACH ROW EXECUTE FUNCTION input_events_append_only();
