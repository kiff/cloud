-- The tafs made waiting for their person's Start: one row each, written before
-- the draft that makes the taf issues anything. While started_at is NULL,
-- nothing the taf calls is sent. An agent with no row was never made waiting,
-- so it runs. A row is started once, for good. Idempotent; applied on every
-- boot.
CREATE TABLE IF NOT EXISTS cloud_meta.agent_starts (
    tenant_id  TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    agent_id   TEXT        NOT NULL,
    made_at    TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ NULL,
    started_by TEXT        NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, agent_id)
);
