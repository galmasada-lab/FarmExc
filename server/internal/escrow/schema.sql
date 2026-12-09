-- Escrow provider layer (ARCHITECTURE.md §6a). Idempotent. Separate from the exchange's own
-- spot escrows (ledger schema: escrows, escrow_events), which are unchanged.
CREATE TABLE IF NOT EXISTS deal_escrows (
    id           text   PRIMARY KEY,
    provider     text   NOT NULL,
    provider_ref text   NOT NULL,
    ref_kind     text   NOT NULL,
    ref_deal     text   NOT NULL,
    status       text   NOT NULL,
    created_ms   bigint NOT NULL,
    updated_ms   bigint NOT NULL,
    doc          jsonb  NOT NULL,
    UNIQUE (provider, ref_kind, ref_deal),
    UNIQUE (provider, provider_ref)
);
CREATE INDEX IF NOT EXISTS deal_escrows_status ON deal_escrows (status, created_ms DESC);
-- Audit log: one row per change, hash-chained per escrow (hash = sha256(prev_hash | body)).
CREATE TABLE IF NOT EXISTS deal_escrow_events (
    escrow_id text   NOT NULL REFERENCES deal_escrows (id),
    seq       bigint NOT NULL,
    body      text   NOT NULL,
    hash      text   NOT NULL,
    PRIMARY KEY (escrow_id, seq)
);
-- Provider webhooks processed (deduplication and audit); the body is not kept, only its hash.
CREATE TABLE IF NOT EXISTS escrow_webhooks (
    provider    text   NOT NULL,
    event_id    text   NOT NULL,
    type        text   NOT NULL,
    escrow_id   text   NOT NULL DEFAULT '',
    outcome     text   NOT NULL,
    body_sha256 text   NOT NULL,
    at_ms       bigint NOT NULL,
    PRIMARY KEY (provider, event_id)
);
CREATE OR REPLACE FUNCTION deal_escrow_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME;
END $$;
DROP TRIGGER IF EXISTS deal_escrow_events_append_only ON deal_escrow_events;
CREATE TRIGGER deal_escrow_events_append_only BEFORE UPDATE OR DELETE ON deal_escrow_events
    FOR EACH ROW EXECUTE FUNCTION deal_escrow_append_only();
DROP TRIGGER IF EXISTS escrow_webhooks_append_only ON escrow_webhooks;
CREATE TRIGGER escrow_webhooks_append_only BEFORE UPDATE OR DELETE ON escrow_webhooks
    FOR EACH ROW EXECUTE FUNCTION deal_escrow_append_only();
