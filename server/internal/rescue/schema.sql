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
