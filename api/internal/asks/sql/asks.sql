-- A computer's asks to its phone (design/add-this-mac.md): the exact request
-- the computer would send for an act, which the phone approves by sending it
-- itself, signed. The body is kept only while the ask is open: it is deleted
-- when the ask is declined, expires, is done or ends. Idempotent; applied on
-- every boot.
CREATE TABLE IF NOT EXISTS cloud_meta.device_asks (
    id            TEXT        PRIMARY KEY,
    tenant_id     TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    subject       TEXT        NOT NULL,
    computer_id   TEXT        NOT NULL,
    computer_name TEXT        NOT NULL DEFAULT '',
    phone_id      TEXT        NOT NULL,
    service       TEXT        NOT NULL CHECK (service IN ('kiff', 'tafs', 'gateway', 'planque')),
    method        TEXT        NOT NULL,
    host          TEXT        NOT NULL,
    path          TEXT        NOT NULL,
    body          BYTEA       NULL,
    body_sha256   TEXT        NOT NULL,
    status        TEXT        NOT NULL CONSTRAINT device_asks_status_check CHECK (status IN ('open', 'declined', 'expired', 'done', 'ended', 'cancelled', 'stale')),
    created_at    TIMESTAMPTZ NOT NULL,
    expires_at    TIMESTAMPTZ NOT NULL,
    ended_at      TIMESTAMPTZ NULL,
    CHECK ((status = 'open') = (ended_at IS NULL)),
    CHECK (status = 'open' OR body IS NULL)
);
-- One open ask per computer.
CREATE UNIQUE INDEX IF NOT EXISTS device_asks_one_open ON cloud_meta.device_asks (tenant_id, computer_id) WHERE status = 'open';
CREATE INDEX IF NOT EXISTS device_asks_phone_open ON cloud_meta.device_asks (tenant_id, phone_id) WHERE status = 'open';
-- A computer's Cancel is a status of its own (it withdrew the ask) and a
-- miss, and a Coach connection's ask whose grant changed ends stale (no
-- miss): a table made before them takes the wider check here.
ALTER TABLE cloud_meta.device_asks DROP CONSTRAINT IF EXISTS device_asks_status_check;
ALTER TABLE cloud_meta.device_asks ADD CONSTRAINT device_asks_status_check
    CHECK (status IN ('open', 'declined', 'expired', 'done', 'ended', 'cancelled', 'stale'));
-- Coach's tools step is asked of the gateway, and a Coach connection's
-- approval of planque: a table made before them takes
-- the wider service check here.
ALTER TABLE cloud_meta.device_asks DROP CONSTRAINT IF EXISTS device_asks_service_check;
ALTER TABLE cloud_meta.device_asks ADD CONSTRAINT device_asks_service_check
    CHECK (service IN ('kiff', 'tafs', 'gateway', 'planque'));
DROP INDEX IF EXISTS cloud_meta.device_asks_misses;
CREATE INDEX IF NOT EXISTS device_asks_missed ON cloud_meta.device_asks (tenant_id, computer_id, ended_at) WHERE status IN ('declined', 'expired', 'cancelled');

-- When the person last lifted a computer's ask pause, on the phone: only the
-- misses after it count toward the next pause.
CREATE TABLE IF NOT EXISTS cloud_meta.device_ask_pauses (
    tenant_id   TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    computer_id TEXT        NOT NULL,
    lifted_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, computer_id)
);
-- The phone's answer takes an open ask before it acts (taken_at), so the
-- computer's Cancel and the answer never both win: a taken ask is still open,
-- and only an untaken one is cancelled or declined.
ALTER TABLE cloud_meta.device_asks ADD COLUMN IF NOT EXISTS taken_at TIMESTAMPTZ NULL;

-- When a computer no phone paired signed in (a browser sign-in): its phone
-- says so on the ask. NULL for a paired one.
ALTER TABLE cloud_meta.device_asks ADD COLUMN IF NOT EXISTS unpaired_since TIMESTAMPTZ NULL;
CREATE INDEX IF NOT EXISTS device_asks_unpaired ON cloud_meta.device_asks (tenant_id, subject) WHERE unpaired_since IS NOT NULL;

-- The phone a computer asks since that phone's yes, once the one that paired
-- it couldn't answer any more: one row per computer.
CREATE TABLE IF NOT EXISTS cloud_meta.device_ask_phones (
    tenant_id   TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    computer_id TEXT        NOT NULL,
    phone_id    TEXT        NOT NULL,
    answered_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, computer_id)
);

-- An ask of a paired computer to a phone that didn't pair it: that phone says
-- who asks, and the computer's own pause counts it, never its person's.
ALTER TABLE cloud_meta.device_asks ADD COLUMN IF NOT EXISTS moved BOOLEAN NOT NULL DEFAULT false;

-- What a done ask's act came to, as whoever acted said it. NULL where nobody
-- was to say it. slip_sha256 is the hash of the slip a service says it with:
-- only while the act runs, so it's gone once it's said.
ALTER TABLE cloud_meta.device_asks ADD COLUMN IF NOT EXISTS came_to TEXT NULL
    CHECK (came_to IN ('acting', 'taken', 'refused', 'unknown'));
ALTER TABLE cloud_meta.device_asks ADD COLUMN IF NOT EXISTS slip_sha256 BYTEA NULL;

-- The ask that ran out and that this one repeats, on another phone its person
-- picked on the computer; and whether that phone was new to the account, so
-- its yes answers this ask alone and isn't kept in device_ask_phones.
ALTER TABLE cloud_meta.device_asks ADD COLUMN IF NOT EXISTS passed_from TEXT NULL;
ALTER TABLE cloud_meta.device_asks ADD COLUMN IF NOT EXISTS once BOOLEAN NOT NULL DEFAULT false;
-- Whether a phone took the ask's alert, as the app backend said. NULL where
-- it said nothing.
ALTER TABLE cloud_meta.device_asks ADD COLUMN IF NOT EXISTS told BOOLEAN NULL;
