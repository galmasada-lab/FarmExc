-- Offer and request board (package board). Applied by board.Service.Init; idempotent.
-- Simulation mode (D1): every listing, bid and deal here is simulated.
CREATE TABLE IF NOT EXISTS board_listings (
    seq        bigserial PRIMARY KEY,
    id         text   NOT NULL UNIQUE,
    owner      text   NOT NULL,
    side       text   NOT NULL CHECK (side IN ('sell', 'buy')),
    fao        integer NOT NULL,
    country    text   NOT NULL,
    left_kg    bigint NOT NULL CHECK (left_kg >= 0),
    status     text   NOT NULL CHECK (status IN ('open', 'closed', 'withdrawn', 'expired')),
    expires_ms bigint NOT NULL,
    data       jsonb  NOT NULL
);
CREATE INDEX IF NOT EXISTS board_listings_open ON board_listings (fao, seq) WHERE status = 'open';
CREATE INDEX IF NOT EXISTS board_listings_owner ON board_listings (owner, seq);

CREATE TABLE IF NOT EXISTS board_bids (
    seq        bigserial PRIMARY KEY,
    id         text   NOT NULL UNIQUE,
    listing_id text   NOT NULL REFERENCES board_listings (id),
    party      text   NOT NULL,
    status     text   NOT NULL CHECK (status IN ('open', 'countered', 'accepted', 'rejected', 'withdrawn')),
    data       jsonb  NOT NULL
);
CREATE INDEX IF NOT EXISTS board_bids_thread ON board_bids (listing_id, party, seq);
CREATE INDEX IF NOT EXISTS board_bids_party ON board_bids (party, seq);
-- At most one open bid per negotiation thread.
CREATE UNIQUE INDEX IF NOT EXISTS board_bids_one_open ON board_bids (listing_id, party) WHERE status = 'open';

CREATE TABLE IF NOT EXISTS board_deals (
    seq        bigserial PRIMARY KEY,
    id         text   NOT NULL UNIQUE,
    bid_id     text   NOT NULL UNIQUE REFERENCES board_bids (id),
    seller     text   NOT NULL,
    buyer      text   NOT NULL,
    data       jsonb  NOT NULL
);
CREATE INDEX IF NOT EXISTS board_deals_seller ON board_deals (seller, seq);
CREATE INDEX IF NOT EXISTS board_deals_buyer ON board_deals (buyer, seq);

-- Append-only log of every action, for audit and disputes.
CREATE TABLE IF NOT EXISTS board_events (
    seq     bigserial PRIMARY KEY,
    at_ms   bigint NOT NULL,
    actor   text   NOT NULL,
    kind    text   NOT NULL,
    ref     text   NOT NULL,
    data    jsonb  NOT NULL DEFAULT '{}'
);
CREATE OR REPLACE FUNCTION board_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'board_events is append-only'; END $$;
DROP TRIGGER IF EXISTS board_events_no_change ON board_events;
CREATE TRIGGER board_events_no_change BEFORE UPDATE OR DELETE ON board_events
    FOR EACH ROW EXECUTE FUNCTION board_events_append_only();
