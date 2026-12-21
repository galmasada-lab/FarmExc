-- API keys for buyers' and traders' own systems (package apikeys). Applied by apikeys.Store.Init.
-- Only a SHA-256 hash of each secret is stored; the full key is shown once, when it is made.
CREATE TABLE IF NOT EXISTS api_keys (
    id           text   PRIMARY KEY,
    account      text   NOT NULL,
    name         text   NOT NULL,
    scope        text   NOT NULL CHECK (scope IN ('read', 'trade')),
    secret_hash  bytea  NOT NULL,
    created_ms   bigint NOT NULL,
    last_used_ms bigint NOT NULL DEFAULT 0,
    revoked_ms   bigint NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS api_keys_account ON api_keys (account, created_ms);
