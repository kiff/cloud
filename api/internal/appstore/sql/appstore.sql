-- The tafs app's Apple purchases. Idempotent; applied on every boot, after
-- cloud_meta.tenants.

-- Each account's appAccountToken: the UUID the app attaches to every
-- purchase, so Apple's transactions and notifications name their account.
-- Made the first time the account is read for it, and never changed.
CREATE TABLE IF NOT EXISTS cloud_meta.apple_accounts (
    tenant_id         TEXT        PRIMARY KEY REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    app_account_token UUID        NOT NULL UNIQUE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- App Review's test grants: a Sandbox Solo on an account that never paid,
-- granted once per account and once per subscription, for a bounded time
-- (TestGrants). Counted per UTC day for the cap and the operators' alert.
CREATE TABLE IF NOT EXISTS cloud_meta.apple_test_grants (
    tenant_id            TEXT        PRIMARY KEY REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    original_transaction TEXT        NOT NULL UNIQUE,
    product              TEXT        NOT NULL,
    granted_at           TIMESTAMPTZ NOT NULL,
    until                TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS apple_test_grants_day ON cloud_meta.apple_test_grants (granted_at);
