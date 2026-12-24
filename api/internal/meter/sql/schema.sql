-- One row per gateway call once it has ended, classified
-- once: whether it counts on the tafs tasks or KIFF actions meter, and if
-- not, why it's free. The gateway's own record is pruned and loses its
-- results, so the meters, the limits and the Stripe reporter read this.
-- Idempotent; applied on every boot.
CREATE TABLE IF NOT EXISTS cloud_meta.billable_calls (
    tenant_id   TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    key         TEXT        NOT NULL, -- the call's key: its proposal id, and its Record id
    agent_id    TEXT        NOT NULL,
    tool        TEXT        NOT NULL,
    unit        TEXT        NOT NULL, -- 'task' or 'action'
    counted     BOOLEAN     NOT NULL,
    free        TEXT        NOT NULL DEFAULT '', -- why it's free; '' when counted
    at          TIMESTAMPTZ NOT NULL, -- when it ended
    reported_at TIMESTAMPTZ NULL,     -- when Stripe was told of it, for overage
    PRIMARY KEY (tenant_id, key)
);

-- The tool's title for people, as the gateway had it when the call was
-- recorded: a taf's tools are disconnected later (a
-- removed taf, an Eval's cleanup), and their gateway rows go with them, so
-- the title is kept with the call. '' when the tool had none.
ALTER TABLE cloud_meta.billable_calls ADD COLUMN IF NOT EXISTS tool_title TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS billable_calls_period
    ON cloud_meta.billable_calls (tenant_id, unit, at);

-- Who asked for each call: the person whose run made it,
-- as KIFF checked their run grant when it decided the call. Written at the
-- decision, read when the call is classified, so usage reads by person.
-- A cost and fair-use figure, never a view of how people work (decision 10).
-- It also keeps a person's reading to their own calls (decision 12).
CREATE TABLE IF NOT EXISTS cloud_meta.call_requesters (
    tenant_id TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    key       TEXT        NOT NULL, -- the call's proposal id, as billable_calls.key
    asked_by  TEXT        NOT NULL, -- the person's subject
    at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, key)
);
CREATE INDEX IF NOT EXISTS call_requesters_asked_by ON cloud_meta.call_requesters (tenant_id, asked_by);

ALTER TABLE cloud_meta.billable_calls ADD COLUMN IF NOT EXISTS asked_by TEXT NOT NULL DEFAULT '';

-- One row per run of a taf or of Setup (Coach) that ended having used AI,
-- as its runtime reported it once, with the run's agent's key: what the run
-- cost the model, and its credits, worked out once when the row is kept.
-- The runtime's own run records go with its agents' keep rules, so the
-- credits read this. A run's first report is kept; one sent again changes
-- nothing.
CREATE TABLE IF NOT EXISTS cloud_meta.billable_runs (
    tenant_id      TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    run_id         TEXT        NOT NULL, -- the run's id in its runtime
    agent_id       TEXT        NOT NULL, -- KIFF's agent: the reporting key's
    runtime_agent  TEXT        NOT NULL DEFAULT '', -- the run's agent in its runtime (a taf's id in tafs)
    setup          BOOLEAN     NOT NULL DEFAULT FALSE, -- reported with Setup's key: a run of Coach's
    trigger        TEXT        NOT NULL DEFAULT '', -- what started it: owner, schedule, event, trial, eval
    source         TEXT        NOT NULL DEFAULT '', -- what within its trigger: a schedule, an event, a door
    requester_kind TEXT        NOT NULL DEFAULT '', -- member, door, manager or agent; '' for none
    asked_by       TEXT        NOT NULL DEFAULT '', -- the person whose run it was, a member's or manager's subject
    started_at     TIMESTAMPTZ NOT NULL,
    ended_at       TIMESTAMPTZ NOT NULL,
    cost_micro_usd BIGINT      NOT NULL, -- what its model turns cost, millionths of a US dollar
    turns          INTEGER     NOT NULL DEFAULT 0,
    status         TEXT        NOT NULL DEFAULT '', -- COMPLETED, ERROR or CANCELLED
    stop           TEXT        NOT NULL DEFAULT '',
    failed         BOOLEAN     NOT NULL DEFAULT FALSE, -- it failed on the runtime's side
    refused        INTEGER     NOT NULL DEFAULT 0, -- its calls KIFF refused outright
    declined       INTEGER     NOT NULL DEFAULT 0, -- its calls held, then refused by the owner
    kept_until     TIMESTAMPTZ NULL,     -- when the runtime may delete the run; NULL, kept
    counted        BOOLEAN     NOT NULL,
    free           TEXT        NOT NULL DEFAULT '', -- why it's free: setup, trial or failed; '' when counted
    credits        BIGINT      NOT NULL DEFAULT 0,  -- 0 when free
    recorded_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, run_id)
);

CREATE INDEX IF NOT EXISTS billable_runs_period
    ON cloud_meta.billable_runs (tenant_id, ended_at);

-- How each run stood against the balance: no_plan, it ended while the
-- account had no plan (Setup's runs then are free: KIFF pays
-- for them); settled_at, when its credits were taken from the
-- balance (on Solo: the included credits, then the packs); over_credits,
-- what of them was past Solo's balance, which nothing pays for.
ALTER TABLE cloud_meta.billable_runs ADD COLUMN IF NOT EXISTS no_plan BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE cloud_meta.billable_runs ADD COLUMN IF NOT EXISTS settled_at TIMESTAMPTZ NULL;
ALTER TABLE cloud_meta.billable_runs ADD COLUMN IF NOT EXISTS over_credits BIGINT NOT NULL DEFAULT 0;

-- on_kiff: a run of Setup's that KIFF paid for, with no plan or past one's
-- credits; a day of them is held to a ceiling (making.go).
ALTER TABLE cloud_meta.billable_runs ADD COLUMN IF NOT EXISTS on_kiff BOOLEAN NOT NULL DEFAULT FALSE;
CREATE INDEX IF NOT EXISTS billable_runs_on_kiff
    ON cloud_meta.billable_runs (ended_at) WHERE on_kiff;

-- What each such run may still cost, set aside until it reports.
CREATE TABLE IF NOT EXISTS cloud_meta.making_holds (
    tenant_id TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    run_id    TEXT        NOT NULL,
    made_at   TIMESTAMPTZ NOT NULL,
    micro_usd BIGINT      NOT NULL,
    PRIMARY KEY (tenant_id, run_id)
);
CREATE INDEX IF NOT EXISTS making_holds_made ON cloud_meta.making_holds (made_at);

CREATE INDEX IF NOT EXISTS billable_runs_unsettled
    ON cloud_meta.billable_runs (tenant_id, ended_at) WHERE counted AND settled_at IS NULL;

-- One row per voice call's hold, made with the call's voice session: the
-- most the call may last, the included seconds of it and the credits held
-- for the rest. Only the relay's counts reach it, through tafs cloud with
-- the hold's key, of which only the hash is kept. Settled once; the paid
-- part is then a billable_runs row, voice:<id>. A settled hold is deleted
-- 30 days after its settle.
CREATE TABLE IF NOT EXISTS cloud_meta.voice_holds (
    id               TEXT        PRIMARY KEY,
    tenant_id        TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    taf              TEXT        NOT NULL, -- the call's taf in tafs
    agent_id         TEXT        NOT NULL, -- its KIFF agent
    subject          TEXT        NOT NULL, -- the person
    session_id       TEXT        NOT NULL, -- the call's voice session
    key_hash         BYTEA       NOT NULL UNIQUE, -- SHA-256 of the hold's key
    period_start     TIMESTAMPTZ NOT NULL, -- the period it opened in
    period_end       TIMESTAMPTZ NOT NULL,
    made_at          TIMESTAMPTZ NOT NULL,
    opened_at        TIMESTAMPTZ NULL,     -- when tafs cloud redeemed its call
    max_seconds      BIGINT      NOT NULL,
    included_seconds BIGINT      NOT NULL, -- of max_seconds, held from the period's included ones
    held_credits     BIGINT      NOT NULL, -- held for the rest
    last_seconds     BIGINT      NOT NULL DEFAULT 0,
    last_check_at    TIMESTAMPTZ NULL,
    settled_at       TIMESTAMPTZ NULL,
    seconds          BIGINT      NOT NULL DEFAULT 0, -- what the call used, once settled
    credits          BIGINT      NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS voice_holds_open ON cloud_meta.voice_holds (tenant_id) WHERE settled_at IS NULL;

-- Each extend of an open call's hold, by its key: a retried extend takes
-- once. Deleted with its hold.
CREATE TABLE IF NOT EXISTS cloud_meta.voice_hold_extends (
    hold_id          TEXT        NOT NULL REFERENCES cloud_meta.voice_holds(id) ON DELETE CASCADE,
    op               TEXT        NOT NULL, -- the extend's idempotency key
    added_seconds    BIGINT      NOT NULL,
    added_included   BIGINT      NOT NULL,
    added_credits    BIGINT      NOT NULL,
    made_at          TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (hold_id, op)
);

-- Each account's included voice seconds used in a period, open calls' held
-- ones included: no call in it. Deleted 62 days after the period starts.
CREATE TABLE IF NOT EXISTS cloud_meta.voice_included (
    tenant_id    TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    period_start TIMESTAMPTZ NOT NULL,
    used_seconds BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, period_start)
);

-- A hosted browser session's hold (meter.BrowserHold): made by planque when
-- the session takes its leases, for the session's longest lease, the whole
-- of it held in credits; settled once, at the close, to the seconds from
-- lease to close; swept to its whole bound if no close comes. Its key is
-- answered once, to planque; only its hash is kept. Deleted 30 days after
-- it settles.
CREATE TABLE IF NOT EXISTS cloud_meta.browser_holds (
    id            TEXT        PRIMARY KEY,
    tenant_id     TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    session_id    TEXT        NOT NULL, -- planque's session
    key_hash      BYTEA       NOT NULL UNIQUE, -- SHA-256 of the hold's key
    period_start  TIMESTAMPTZ NOT NULL, -- the period it was made in
    period_end    TIMESTAMPTZ NOT NULL,
    made_at       TIMESTAMPTZ NOT NULL,
    bound_seconds BIGINT      NOT NULL, -- the session's longest lease
    held_credits  BIGINT      NOT NULL,
    settled_at    TIMESTAMPTZ NULL,
    seconds       BIGINT      NOT NULL DEFAULT 0, -- what the session used, once settled
    credits       BIGINT      NOT NULL DEFAULT 0,
    UNIQUE (tenant_id, session_id)
);
CREATE INDEX IF NOT EXISTS browser_holds_open ON cloud_meta.browser_holds (tenant_id) WHERE settled_at IS NULL;

-- A session's run, as KIFF signed it into its call's permit ('' for a
-- session in no run): a run's sessions are charged together, once.
ALTER TABLE cloud_meta.browser_holds ADD COLUMN IF NOT EXISTS run_id TEXT NOT NULL DEFAULT '';

-- A run's browser seconds, from its settled holds, rounded once with its AI
-- credits when its report is kept (billable_runs' row of the same run_id),
-- or on their own once its first hold's period has ended with no report.
-- charged: the browser credits already kept as rows (browser-run:<run>:<n>).
CREATE TABLE IF NOT EXISTS cloud_meta.run_browser (
    tenant_id    TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    run_id       TEXT        NOT NULL,
    period_start TIMESTAMPTZ NOT NULL, -- its first hold's period
    period_end   TIMESTAMPTZ NOT NULL,
    first_at     TIMESTAMPTZ NOT NULL,
    last_at      TIMESTAMPTZ NOT NULL,
    seconds      BIGINT      NOT NULL DEFAULT 0,
    charged      BIGINT      NOT NULL DEFAULT 0,
    alone        BOOLEAN     NOT NULL DEFAULT FALSE, -- charged with no report, after its period
    PRIMARY KEY (tenant_id, run_id)
);

-- A phone line's claim (the phone door's design, §0b condition 7): the
-- line's month in credits, held from the balance before KIFF sends the
-- claim, once per approval; charged only when the claim succeeds.
CREATE TABLE IF NOT EXISTS cloud_meta.phone_holds (
    id            TEXT        PRIMARY KEY,
    tenant_id     TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    approval_id   TEXT        NOT NULL, -- the owner's approval the claim runs on
    operation_id  TEXT        NOT NULL, -- the claim's operation, whose outcome settles the hold
    period_start  TIMESTAMPTZ NOT NULL, -- the period it was made in
    period_end    TIMESTAMPTZ NOT NULL,
    made_at       TIMESTAMPTZ NOT NULL,
    held_credits  BIGINT      NOT NULL CHECK (held_credits > 0),
    settled_at    TIMESTAMPTZ NULL,
    charged       BOOLEAN     NOT NULL DEFAULT FALSE, -- the claim succeeded, so its credits were used
    UNIQUE (tenant_id, approval_id)
);
CREATE INDEX IF NOT EXISTS phone_holds_open ON cloud_meta.phone_holds (tenant_id) WHERE settled_at IS NULL;
