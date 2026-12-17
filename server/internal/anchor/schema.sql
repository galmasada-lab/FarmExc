-- Public blockchain anchoring (package anchor). Idempotent.
-- One batch = one Merkle root stamped at the OpenTimestamps calendars; ots is the serialized
-- timestamp of the root (no file header), upgraded in place once Bitcoin confirms it.
CREATE TABLE IF NOT EXISTS anchor_batches (
    id             bigserial PRIMARY KEY,
    root           text   NOT NULL,
    leaves         int    NOT NULL CHECK (leaves > 0),
    calendars      jsonb  NOT NULL,
    ots            bytea  NOT NULL,
    status         text   NOT NULL CHECK (status IN ('pending', 'confirmed')),
    bitcoin_height bigint NOT NULL DEFAULT 0,
    created_ms     bigint NOT NULL,
    checked_ms     bigint NOT NULL DEFAULT 0,
    confirmed_ms   bigint NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS anchor_batches_pending ON anchor_batches (id) WHERE status = 'pending';
-- The leaves of each batch, in tree order. A (kind, ref, digest) is anchored once.
CREATE TABLE IF NOT EXISTS anchor_leaves (
    batch_id bigint NOT NULL REFERENCES anchor_batches (id),
    idx      int    NOT NULL,
    kind     text   NOT NULL,
    ref      text   NOT NULL,
    digest   text   NOT NULL,
    PRIMARY KEY (batch_id, idx),
    UNIQUE (kind, ref, digest)
);
CREATE INDEX IF NOT EXISTS anchor_leaves_ref ON anchor_leaves (kind, ref, batch_id DESC);
CREATE OR REPLACE FUNCTION anchor_leaves_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'anchor_leaves is append-only';
END $$;
DROP TRIGGER IF EXISTS anchor_leaves_append_only ON anchor_leaves;
CREATE TRIGGER anchor_leaves_append_only BEFORE UPDATE OR DELETE ON anchor_leaves
    FOR EACH ROW EXECUTE FUNCTION anchor_leaves_append_only();
