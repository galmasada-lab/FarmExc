-- Easy farmer onboarding (package onboard, docs/farmer-onboarding.md). Applied on every start;
-- every statement is idempotent. Times are Unix milliseconds; coordinates are degrees x 10^4
-- (about 11 m), the same grid as package agdata; quantities are kg (D3).

-- One row per farmer, keyed by the account the phone number signs in to. The phone number is
-- kept because it is how FarmExc reaches the farmer (SMS, WhatsApp); it is never shown publicly.
CREATE TABLE IF NOT EXISTS farmers (
    account           text   PRIMARY KEY CHECK (account ~ '^f-[0-9a-f]{12}$'),
    phone             text   NOT NULL UNIQUE CHECK (phone ~ '^\+[1-9][0-9]{7,14}$'),
    phone_verified_ms bigint NOT NULL DEFAULT 0,
    name              text   NOT NULL DEFAULT '',
    village           text   NOT NULL DEFAULT '',
    country           text   NOT NULL DEFAULT '' CHECK (country = '' OR country ~ '^[A-Z]{2}$'),
    lat_e4            bigint,
    lon_e4            bigint,
    lang              text   NOT NULL DEFAULT 'en',
    crops             text   NOT NULL DEFAULT '', -- comma-separated commodity ids, first is main
    farm_ha_e1        bigint NOT NULL DEFAULT 0 CHECK (farm_ha_e1 >= 0), -- hectares x 10
    channel           text   NOT NULL DEFAULT 'web',
    enrolled_by       text   NOT NULL DEFAULT '', -- co-op or institution account that listed them
    vouched_by        text   NOT NULL DEFAULT '', -- approved co-op or institution that vouches
    vouched_ms        bigint NOT NULL DEFAULT 0,
    asked             text   NOT NULL DEFAULT '', -- the question the assistant asked last
    opted_out         boolean NOT NULL DEFAULT false,
    created_ms        bigint NOT NULL,
    updated_ms        bigint NOT NULL
);
CREATE INDEX IF NOT EXISTS farmers_enrolled_by ON farmers (enrolled_by) WHERE enrolled_by <> '';

-- What a farmer expects to have: the supply data the platform is built on.
CREATE TABLE IF NOT EXISTS farmer_supply (
    account       text   NOT NULL REFERENCES farmers (account) ON DELETE CASCADE,
    product       text   NOT NULL CHECK (product ~ '^[a-z_]{2,32}$'),
    harvest_month text   NOT NULL CHECK (harvest_month ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
    kg            bigint NOT NULL CHECK (kg > 0 AND kg <= 100000000),
    storage       text   NOT NULL DEFAULT '' CHECK (storage IN ('', 'cold', 'ambient', 'field')),
    updated_ms    bigint NOT NULL,
    PRIMARY KEY (account, product, harvest_month)
);
CREATE INDEX IF NOT EXISTS farmer_supply_board ON farmer_supply (product, harvest_month);

-- One-time sign-in codes, stored only as a keyed hash.
CREATE TABLE IF NOT EXISTS farmer_otps (
    phone        text   PRIMARY KEY,
    code_hash    bytea  NOT NULL,
    expires_ms   bigint NOT NULL,
    attempts     int    NOT NULL DEFAULT 0,
    window_ms    bigint NOT NULL, -- start of the current one-hour sending window
    sends        int    NOT NULL DEFAULT 0
);

-- Invite links for organisations (ministries, farmer organisations, co-ops) to forward to their
-- farmers: farmexc.com/farmers/?i=<code>, or "JOIN <code>" by SMS or WhatsApp. An invite
-- attributes the farmers who join through it to the organisation; it does not vouch for them
-- (a forwarded link can reach anyone), the organisation confirms its own members. The operator
-- creates invites for organisations before they have an account (ref = outreach database id)
-- and links the invite to the organisation's account when it joins.
CREATE TABLE IF NOT EXISTS farmer_invites (
    code        text   PRIMARY KEY CHECK (code ~ '^[a-z0-9]{8}$'),
    org_name    text   NOT NULL,
    country     text   NOT NULL DEFAULT '',
    ref         text   NOT NULL DEFAULT '',
    org_account text   NOT NULL DEFAULT '',
    active      boolean NOT NULL DEFAULT true,
    created_ms  bigint NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS farmer_invites_ref ON farmer_invites (ref) WHERE ref <> '';
CREATE INDEX IF NOT EXISTS farmer_invites_org ON farmer_invites (org_account) WHERE org_account <> '';
ALTER TABLE farmers ADD COLUMN IF NOT EXISTS invite text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS farmers_invite ON farmers (invite) WHERE invite <> '';
