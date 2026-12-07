-- Liquidity and the order-book opening rule (BACKLOG G6, ARCHITECTURE.md D11). Idempotent.
CREATE TABLE IF NOT EXISTS liquidity_books (
    product    text   PRIMARY KEY,
    state      text   NOT NULL CHECK (state IN ('building', 'live')),
    mode       text   NOT NULL DEFAULT 'auto' CHECK (mode IN ('auto', 'open', 'closed')),
    since_ms   bigint NOT NULL,
    updated_ms bigint NOT NULL,
    reason     text   NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS liquidity_events (
    id     bigserial PRIMARY KEY,
    ts_ms  bigint NOT NULL,
    actor  text   NOT NULL,
    product text  NOT NULL,
    kind   text   NOT NULL,
    data   jsonb  NOT NULL DEFAULT '{}'
);
CREATE OR REPLACE FUNCTION liquidity_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'liquidity_events is append-only';
END $$;
DROP TRIGGER IF EXISTS liquidity_events_append_only ON liquidity_events;
CREATE TRIGGER liquidity_events_append_only BEFORE UPDATE OR DELETE ON liquidity_events
    FOR EACH ROW EXECUTE FUNCTION liquidity_events_append_only();
