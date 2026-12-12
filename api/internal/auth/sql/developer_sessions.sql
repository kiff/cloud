-- developer_sessions.sql
--
-- Cloud-meta table for developer sessions.
-- One row per issued session minted through `kiff auth login`'s device
-- flow. The plaintext token is NEVER stored — only its SHA-256 hash.
-- Lookups go: presented token -> hash -> row -> subject + tenant.
--
-- A stored row (rather than a stateless signed token) is deliberate:
-- a developer session can mint runtime keys and drive the operator
-- CLI, so per-device revocation (delete/flag one row) is required —
-- all-or-nothing revoke would be a brand liability for a governance
-- product.
--
-- This file is the source of truth. ApplyDeveloperSessionsSchema
-- embeds and runs it at API startup. All statements are idempotent.

CREATE TABLE IF NOT EXISTS cloud_meta.developer_sessions (
    -- Stable ULID identifier for the session (per-device revoke keys
    -- on this via Revoke(id); `kiff auth logout` revokes by hash).
    id              TEXT        PRIMARY KEY,

    -- Tenant the session acts within, bound at approval time. Foreign
    -- key to cloud_meta.tenants so a tenant delete cascades.
    tenant_id       TEXT        NOT NULL
        REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,

    -- The human subject that approved the device flow (the OIDC sub).
    subject         TEXT        NOT NULL,

    -- Device label for the human to recognize the session (e.g. the
    -- CLI host). Free-form, set at approval.
    label           TEXT        NOT NULL DEFAULT '',

    -- SHA-256 of the plaintext token, lowercase hex (64 chars).
    -- Lookups use this column; the plaintext is delivered once via the
    -- device-token poll and never persisted.
    token_hash      TEXT        NOT NULL,

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- Bounded TTL backstop (revocation is the primary lever).
    expires_at      TIMESTAMPTZ NOT NULL,
    last_seen_at    TIMESTAMPTZ NULL,
    revoked_at      TIMESTAMPTZ NULL,

    CONSTRAINT developer_sessions_hash_key UNIQUE (token_hash)
);

-- Active-session lookups for `kiff auth status` are per subject.
CREATE INDEX IF NOT EXISTS developer_sessions_subject_active_idx
    ON cloud_meta.developer_sessions (subject) WHERE revoked_at IS NULL;

CREATE INDEX IF NOT EXISTS developer_sessions_tenant_idx
    ON cloud_meta.developer_sessions (tenant_id);

-- The phone's P-256 public key (SPKI DER), bound when its device flow was
-- approved. An answer to a held call through the session counts
-- only with a signature from this key. NULL for sessions without one.
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS device_public_key BYTEA NULL;

-- The approval device the session signed in from, when it has a
-- key. Its foreign key to cloud_meta.approval_devices is added by
-- approval_devices.sql, which runs after this file. NULL for a session
-- without a device (the CLI's), and for a phone from before approval devices until
-- LinkLegacyDevices gives it one.
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS device_id TEXT NULL;

-- The phone's approval key (P-256, SPKI DER; kiff/tafs#233): the key whose
-- own access control requires Face ID or the passcode. Once set, what
-- grants authority through the session (approving a held call, raising
-- a Card, confirming a draft, resuming) counts only with its signature.
-- Set once per session, at sign-in or by the session's first
-- registration; replacing it means signing in again. NULL until then.
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS approval_public_key BYTEA NULL;

-- How what grants authority through the session is approved
-- (the desktop client contract, §1.1): 'key', with its approval key; 'view',
-- never; 'passkey', only with a passkey's assertion (a computer's own platform
-- passkey, §2.6); '' for a session from before approval modes, which approves
-- as it always has.
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS approval_mode TEXT NOT NULL DEFAULT ''
        CHECK (approval_mode IN ('', 'key', 'view', 'passkey'));

-- 'phone' (design/add-this-mac.md): a computer whose device key is in
-- software, paired by a phone's approval. It approves nothing itself and
-- holds no approval key; it asks the phone that paired it
-- (approves_through), which approves each ask with its own key. The check
-- above is widened to take it, once.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint c
        JOIN pg_class r ON r.oid = c.conrelid
        JOIN pg_namespace n ON n.oid = r.relnamespace
        WHERE n.nspname = 'cloud_meta' AND r.relname = 'developer_sessions'
          AND c.conname = 'developer_sessions_approval_mode_check'
          AND pg_get_constraintdef(c.oid) LIKE '%phone%'
    ) THEN
        ALTER TABLE cloud_meta.developer_sessions DROP CONSTRAINT IF EXISTS developer_sessions_approval_mode_check;
        ALTER TABLE cloud_meta.developer_sessions ADD CONSTRAINT developer_sessions_approval_mode_check
            CHECK (approval_mode IN ('', 'key', 'view', 'passkey', 'phone'));
    END IF;
END
$$;

-- The device id of the phone whose approval paired a 'phone' session: its
-- asks go to that phone only, and end when it's removed. NULL for every
-- other session.
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS approves_through TEXT NULL;

-- A voice call's session (auth.SessionPurposeVoice): 'voice', with the taf it
-- was asked for, that taf's agent and the session it was asked on (its
-- parent, which it ends with); '' for every other session. A voice session
-- never takes an approval key.
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS purpose TEXT NOT NULL DEFAULT ''
        CHECK (purpose IN ('', 'voice'));
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS taf_id TEXT NULL;
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS agent_id TEXT NULL;
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS parent_id TEXT NULL;

-- A revoke ends the parent's voice sessions in the same statement.
CREATE INDEX IF NOT EXISTS developer_sessions_parent_idx
    ON cloud_meta.developer_sessions (parent_id) WHERE parent_id IS NOT NULL;

-- One voice session per person not yet ended: a second insert fails here,
-- so two calls started at once can't both get one. The insert first ends
-- the person's voice sessions past their expiry or whose parent has ended.
CREATE UNIQUE INDEX IF NOT EXISTS developer_sessions_voice_open_key
    ON cloud_meta.developer_sessions (tenant_id, subject) WHERE purpose = 'voice' AND revoked_at IS NULL;

-- When KIFF last told the account's app backend that this session ended
-- (alert.SessionEnded), so the phone it signed in stops getting the
-- account's alerts. A session whose end (revoked, or past its expiry, the
-- earlier of the two) is after this mark hasn't been told yet. The sessions
-- already here when the column came count as told up to then: no app
-- backend could have recorded a session before /v1/me gave its id, so an
-- end before then has no one to tell. New sessions start with none.
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS end_told_at TIMESTAMPTZ NULL DEFAULT now();
ALTER TABLE cloud_meta.developer_sessions
    ALTER COLUMN end_told_at SET DEFAULT NULL;

-- The sessions a device signed in whose end isn't told yet, by their end:
-- the pass reads only those that have ended.
CREATE INDEX IF NOT EXISTS developer_sessions_end_untold_idx
    ON cloud_meta.developer_sessions ((LEAST(COALESCE(revoked_at, 'infinity'::timestamptz), expires_at)))
    WHERE purpose = '' AND (device_id IS NOT NULL OR device_public_key IS NOT NULL)
      AND (end_told_at IS NULL OR end_told_at < LEAST(COALESCE(revoked_at, 'infinity'::timestamptz), expires_at));

-- When a voice session's long call last renewed it: it then lives
-- VoiceSessionTTL from here, never past its parent. Null if never renewed.
ALTER TABLE cloud_meta.developer_sessions
    ADD COLUMN IF NOT EXISTS renewed_at TIMESTAMPTZ NULL;
