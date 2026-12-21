-- Land listings and inquiries (package land). Applied by land.Service.Init; idempotent.
-- Simulation mode (D1): listings are introductions only. FarmExc does not verify title, does not
-- hold deposits and does not offer or sell investments.
CREATE TABLE IF NOT EXISTS land_listings (
    seq        bigserial PRIMARY KEY,
    id         text   NOT NULL UNIQUE,
    owner      text   NOT NULL,
    kind       text   NOT NULL CHECK (kind IN ('sale', 'lease', 'partnership')),
    country    text   NOT NULL,
    area_ha_e1 bigint NOT NULL CHECK (area_ha_e1 > 0),
    status     text   NOT NULL CHECK (status IN ('open', 'closed', 'withdrawn')),
    expires_ms bigint NOT NULL,
    data       jsonb  NOT NULL
);
CREATE INDEX IF NOT EXISTS land_listings_open ON land_listings (kind, country, seq) WHERE status = 'open';
CREATE INDEX IF NOT EXISTS land_listings_owner ON land_listings (owner, seq);

CREATE TABLE IF NOT EXISTS land_inquiries (
    seq        bigserial PRIMARY KEY,
    id         text   NOT NULL UNIQUE,
    listing_id text   NOT NULL REFERENCES land_listings (id),
    party      text   NOT NULL,
    status     text   NOT NULL CHECK (status IN ('open', 'answered', 'declined', 'withdrawn')),
    data       jsonb  NOT NULL
);
CREATE INDEX IF NOT EXISTS land_inquiries_listing ON land_inquiries (listing_id, seq);
CREATE INDEX IF NOT EXISTS land_inquiries_party ON land_inquiries (party, seq);
-- One open inquiry per party and listing.
CREATE UNIQUE INDEX IF NOT EXISTS land_inquiries_one_open ON land_inquiries (listing_id, party) WHERE status = 'open';

-- Append-only log of every action.
CREATE TABLE IF NOT EXISTS land_events (
    seq     bigserial PRIMARY KEY,
    at_ms   bigint NOT NULL,
    actor   text   NOT NULL,
    kind    text   NOT NULL,
    ref     text   NOT NULL,
    data    jsonb  NOT NULL DEFAULT '{}'
);
CREATE OR REPLACE FUNCTION land_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'land_events is append-only'; END $$;
DROP TRIGGER IF EXISTS land_events_no_change ON land_events;
CREATE TRIGGER land_events_no_change BEFORE UPDATE OR DELETE ON land_events
    FOR EACH ROW EXECUTE FUNCTION land_events_append_only();
