-- pairings.sql
--
-- Computers a person's phone approved with its approval key
-- (the desktop client contract, §5). The computer claims each once, proving it
-- holds the device key, and gets a session bound to the keys kept here.
-- KIFF keeps the nonce's SHA-256, never the nonce, and no token.
--
-- This file is the source of truth. ApplyPairingsSchema embeds and runs it
-- at API startup, after approval_devices.sql. All statements are
-- idempotent.

CREATE TABLE IF NOT EXISTS cloud_meta.pairings (
    -- "pair_" and 26 base32 characters, made by KIFF.
    id                  TEXT        PRIMARY KEY,
    tenant_id           TEXT        NOT NULL
        REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    -- The person whose phone approved it.
    subject             TEXT        NOT NULL,
    -- The device whose approval key approved it.
    approved_by         TEXT        NOT NULL,
    -- The computer's device and approval keys (P-256, SPKI DER).
    public_key          BYTEA       NOT NULL,
    approval_public_key BYTEA       NULL,
    name                TEXT        NOT NULL,
    -- windows, macos or linux.
    platform            TEXT        NOT NULL,
    -- The QR's kind: hello or enclave, or passkey (the computer's own
    -- platform passkey, below).
    kind                TEXT        NOT NULL,
    -- sha256 of the QR's 32-byte nonce: approved once.
    nonce_hash          BYTEA       NOT NULL UNIQUE,
    expires_at          TIMESTAMPTZ NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- Set once, when the computer claims it.
    claimed_at          TIMESTAMPTZ NULL
);

-- A passkey computer's own credential (the desktop client contract, §5.1):
-- its WebAuthn id and its P-256 key (SPKI DER), registered for the device at
-- the claim. NULL for hello and enclave.
ALTER TABLE cloud_meta.pairings ADD COLUMN IF NOT EXISTS credential_id BYTEA NULL;
ALTER TABLE cloud_meta.pairings ADD COLUMN IF NOT EXISTS credential_public_key BYTEA NULL;

-- A phone or tablet paired from another phone (the desktop client contract,
-- §5.8): its device kind (iphone, ipad, android_phone, android_tablet), ''
-- for a computer.
ALTER TABLE cloud_meta.pairings ADD COLUMN IF NOT EXISTS device_kind TEXT NOT NULL DEFAULT '';

-- A computer whose device key is in software (the desktop client contract,
-- §5.1): 'software', and it pairs as a view device that never approves; ''
-- otherwise.
ALTER TABLE cloud_meta.pairings ADD COLUMN IF NOT EXISTS key_store TEXT NOT NULL DEFAULT '';

-- A phone's approve that KIFF refused for a valid nonce (the desktop client
-- contract, §5.4), so the computer's claim answers pairing_refused instead of
-- authorization_pending until its code expires. Only the nonce's SHA-256, the
-- refused computer key's SHA-256 and the refusal's code: no account, no
-- person, no key. The claim is answered only when it proves that key.
-- expires_at is no later than the QR's exp, and the pairings sweep deletes it
-- after that.
CREATE TABLE IF NOT EXISTS cloud_meta.pairing_refusals (
    nonce_hash  BYTEA       PRIMARY KEY,
    -- sha256 of the computer's device key (the QR's pub) the approve named.
    pub_hash    BYTEA       NOT NULL,
    -- The approve's refusal code, such as key_registered.
    reason      TEXT        NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- A computer whose claim answer was lost (the claim landed, its session
-- never reached it) finishes its pairing with a later code, once, while the
-- first code would still be valid: when it did. NULL until then.
ALTER TABLE cloud_meta.pairings ADD COLUMN IF NOT EXISTS late_claimed_at TIMESTAMPTZ;

-- For an already_paired refusal: the id of the claimed pairing that made the
-- computer's device, so a claim proving the key can finish it late. '' for
-- any other refusal. An id, not an account or a person.
ALTER TABLE cloud_meta.pairing_refusals ADD COLUMN IF NOT EXISTS pairing_id TEXT NOT NULL DEFAULT '';
