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
-- FAOSTAT item code of the product page (faomap.go), 0 when the product has no page.
ALTER TABLE ref_observations ADD COLUMN IF NOT EXISTS fao integer NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS ref_observations_fao ON ref_observations (fao, period DESC) WHERE fao > 0;
CREATE INDEX IF NOT EXISTS ref_observations_country ON ref_observations (country, period DESC);
-- When each source was last synced, and how it went.
CREATE TABLE IF NOT EXISTS ref_sync (
    source   text PRIMARY KEY,
    ok_ms    bigint NOT NULL DEFAULT 0,
    tried_ms bigint NOT NULL DEFAULT 0,
    rows     bigint NOT NULL DEFAULT 0,
    problem  text   NOT NULL DEFAULT ''
);
-- FAOSTAT yearly figures per item and country (faostat.go): production (t), area (ha), yield
-- (kg/ha), stocks (head), price and price_lw (USD/t). value in hundredths; country ISO alpha-2 or WLD.
CREATE TABLE IF NOT EXISTS ref_fao (
    dataset text     NOT NULL,           -- QCL or PP
    item    integer  NOT NULL,           -- FAOSTAT item code
    country text     NOT NULL,
    measure text     NOT NULL,
    year    smallint NOT NULL,
    value   bigint   NOT NULL,
    flag    text     NOT NULL DEFAULT '',
    PRIMARY KEY (item, country, measure, year)
);
CREATE INDEX IF NOT EXISTS ref_fao_country ON ref_fao (country, measure, year);
CREATE INDEX IF NOT EXISTS ref_fao_year ON ref_fao (item, measure, year);
CREATE TABLE IF NOT EXISTS ref_fao_meta (
    dataset text PRIMARY KEY,
    updated text   NOT NULL,
    rows    bigint NOT NULL DEFAULT 0
);
