-- passkeys.sql
--
-- WebAuthn credentials registered to an account (the desktop client
-- contract, §2.6). Today each is a computer's own platform passkey (Windows
-- Hello), registered by the phone's pairing for that one device and removed
-- with it. KIFF keeps the public key (P-256, SPKI DER) and the last sign
-- counter, never anything secret.
--
-- This file is the source of truth. ApplyPasskeysSchema embeds and runs it
-- at API startup, after approval_devices.sql. All statements are
-- idempotent.

CREATE TABLE IF NOT EXISTS cloud_meta.passkeys (
    tenant_id     TEXT        NOT NULL
        REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    -- The WebAuthn credential id, as the authenticator made it.
    credential_id BYTEA       NOT NULL,
    -- The person it approves for.
    subject       TEXT        NOT NULL,
    -- The device a computer's own passkey belongs to: it counts only for
    -- that device's session.
    device_id     TEXT        NOT NULL DEFAULT '',
    -- ES256 (P-256), SPKI DER.
    public_key    BYTEA       NOT NULL,
    -- The last sign counter an assertion carried; 0 when it keeps none.
    sign_count    BIGINT      NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at    TIMESTAMPTZ NULL,
    PRIMARY KEY (tenant_id, credential_id)
);

-- The passkeys a device holds, removed with it.
CREATE INDEX IF NOT EXISTS passkeys_device_idx
    ON cloud_meta.passkeys (device_id) WHERE device_id <> '' AND revoked_at IS NULL;

-- A passkey the person registered for the account (POST /v1/me/passkeys):
-- KIFF's id for it, the person's name for it, and whether its last assertion
-- said it's synced (NULL until one has). A computer's own has no key_id.
ALTER TABLE cloud_meta.passkeys ADD COLUMN IF NOT EXISTS key_id TEXT NULL;
ALTER TABLE cloud_meta.passkeys ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT '';
ALTER TABLE cloud_meta.passkeys ADD COLUMN IF NOT EXISTS synced BOOLEAN NULL;
CREATE UNIQUE INDEX IF NOT EXISTS passkeys_key_id_idx ON cloud_meta.passkeys (key_id) WHERE key_id IS NOT NULL;

-- A passkey added in a browser (POST /v1/me/passkeys/browser): how
-- ('passkey', approved by one of the person's own; 'email', on a code sent to
-- the account's email; '' for the tafs app's), until when one added by email
-- approves nothing (hold_until, server time at the add, written once), and
-- the SHA-256 of its cancel link's token (single use, while held).
ALTER TABLE cloud_meta.passkeys ADD COLUMN IF NOT EXISTS added_by TEXT NOT NULL DEFAULT '';
ALTER TABLE cloud_meta.passkeys ADD COLUMN IF NOT EXISTS hold_until TIMESTAMPTZ NULL;
ALTER TABLE cloud_meta.passkeys ADD COLUMN IF NOT EXISTS cancel_hash BYTEA NULL;
CREATE UNIQUE INDEX IF NOT EXISTS passkeys_cancel_hash_idx ON cloud_meta.passkeys (cancel_hash) WHERE cancel_hash IS NOT NULL;
-- A credential is on one account at most, whatever its state.
CREATE INDEX IF NOT EXISTS passkeys_credential_idx ON cloud_meta.passkeys (credential_id);
-- The day limits read these.
CREATE INDEX IF NOT EXISTS passkeys_browser_adds_idx ON cloud_meta.passkeys (tenant_id, created_at) WHERE added_by <> '';

-- hold_until is written once, at the add: no update sets or shortens it.
CREATE OR REPLACE FUNCTION cloud_meta.passkeys_keep_hold() RETURNS trigger AS $$
BEGIN
    NEW.hold_until := OLD.hold_until;
    NEW.added_by := OLD.added_by;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS passkeys_keep_hold ON cloud_meta.passkeys;
CREATE TRIGGER passkeys_keep_hold BEFORE UPDATE ON cloud_meta.passkeys
    FOR EACH ROW EXECUTE FUNCTION cloud_meta.passkeys_keep_hold();

-- A browser's add of a passkey, from its start to its one use: the challenge's
-- issued_at, which path approves it ('passkey' or 'email'), and for email the
-- SHA-256 of the code sent. A new start spends the person's earlier ones. KIFF
-- keeps the flow id and the code only hashed.
CREATE TABLE IF NOT EXISTS cloud_meta.passkey_browser_flows (
    flow_hash  BYTEA       PRIMARY KEY,
    tenant_id  TEXT        NOT NULL
        REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    subject    TEXT        NOT NULL,
    issued_at  TEXT        NOT NULL,
    path       TEXT        NOT NULL CHECK (path IN ('passkey', 'email')),
    code_hash  BYTEA       NULL,
    tries      INT         NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    spent_at   TIMESTAMPTZ NULL
);
CREATE INDEX IF NOT EXISTS passkey_browser_flows_person_idx
    ON cloud_meta.passkey_browser_flows (tenant_id, subject) WHERE spent_at IS NULL;
