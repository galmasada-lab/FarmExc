-- Official market data (package marketintel). Idempotent.
-- One row per observation of one official series. FarmExc keeps every observation it has seen,
-- so sources that only publish "today" (India's Agmarknet) still build a history here.
-- value is in hundredths of the unit (D3: integers): 263.65 EUR/t is 26365.
CREATE TABLE IF NOT EXISTS ref_observations (
    source     text   NOT NULL,
    country    text   NOT NULL,           -- ISO 3166-1 alpha-2, 'WLD' for world prices
    market     text   NOT NULL DEFAULT '',
    commodity  text   NOT NULL,           -- FarmExc commodity id (see commodities.go)
    item       text   NOT NULL,           -- the publisher's own product name
    stage      text   NOT NULL DEFAULT '', -- wholesale, retail, FOB, condition, production…
    unit       text   NOT NULL,
    currency   text   NOT NULL DEFAULT '',
    freq       text   NOT NULL CHECK (freq IN ('D', 'W', 'M', 'Y')),
    period     date   NOT NULL,
    value      bigint NOT NULL,
    fetched_ms bigint NOT NULL,
    PRIMARY KEY (source, country, market, item, stage, unit, period)
);
CREATE INDEX IF NOT EXISTS ref_observations_commodity ON ref_observations (commodity, period DESC);
-- When each source was last synced, and how it went.
CREATE TABLE IF NOT EXISTS ref_sync (
    source   text PRIMARY KEY,
    ok_ms    bigint NOT NULL DEFAULT 0,
    tried_ms bigint NOT NULL DEFAULT 0,
    rows     bigint NOT NULL DEFAULT 0,
    problem  text   NOT NULL DEFAULT ''
);
