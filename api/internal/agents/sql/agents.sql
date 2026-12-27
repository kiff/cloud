-- The tenant's agents as first-class records. The id is the
-- one name an agent has everywhere: its cards' holder, its bound keys'
-- agent_id, its guard runtime's agent_id, its decisions' actor_id.
-- Idempotent; applied on every boot.
CREATE TABLE IF NOT EXISTS cloud_meta.agents (
    tenant_id   TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    id          TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by  TEXT        NOT NULL DEFAULT '',
    archived_at TIMESTAMPTZ NULL,
    PRIMARY KEY (tenant_id, id)
);

-- What kind of agent it is, for the two meters: 'taf'
-- for an agent the tafs app made (a phone's signed request), whose calls
-- are tafs tasks; '' for the account's own agents, whose calls are KIFF
-- actions.
ALTER TABLE cloud_meta.agents ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT '';

-- The agents made before the mark: every agent a confirmed draft names
-- is a taf's (the drafts path is the tafs app's). Only ever adds the mark.
DO $$
BEGIN
    IF to_regclass('cloud_meta.agent_drafts') IS NOT NULL THEN
        UPDATE cloud_meta.agents a SET kind = 'taf'
         WHERE a.kind = ''
           AND EXISTS (SELECT 1 FROM cloud_meta.agent_drafts d
                        WHERE d.tenant_id = a.tenant_id AND d.agent_id = a.id
                          AND d.confirmed_at IS NOT NULL);
    END IF;
END $$;

-- The name people read an agent by: the label
-- its first confirmed draft was submitted with ("Refunds 4", "Coach"), until its
-- person gives it another. Usage, the apps and a change's card say it instead of
-- the agent's id. '' when it has none.
ALTER TABLE cloud_meta.agents ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT '';

-- When its person gave it a name (Rename): from then on no draft's label is
-- its name, here either.
ALTER TABLE cloud_meta.agents ADD COLUMN IF NOT EXISTS renamed_at TIMESTAMPTZ NULL;

-- Until now each confirmed draft wrote its label over the name, a change's and
-- a restore's too ("Refunds, version 1"). A name that a later draft wrote, and
-- an empty one, becomes the label of the agent's first confirmed draft; a
-- restore's never is one. Found by which draft wrote it, never by how it reads.
-- Coach is named by KIFF itself.
DO $$
BEGIN
    IF to_regclass('cloud_meta.agent_drafts') IS NOT NULL THEN
        WITH said AS (
            SELECT tenant_id, agent_id, id, btrim(label) AS label, retire_rest, confirmed_at
              FROM cloud_meta.agent_drafts
             WHERE status IN ('confirmed', 'claimed') AND confirmed_at IS NOT NULL
               AND btrim(label) <> '' AND agent_id <> 'setup'
        ), first AS (
            SELECT DISTINCT ON (tenant_id, agent_id) tenant_id, agent_id, id, label
              FROM said WHERE NOT retire_rest
             ORDER BY tenant_id, agent_id, confirmed_at, id
        ), right_name AS (
            SELECT a.tenant_id, a.id, COALESCE(f.label, '') AS name
              FROM cloud_meta.agents a
              LEFT JOIN first f ON f.tenant_id = a.tenant_id AND f.agent_id = a.id
             WHERE a.renamed_at IS NULL
               AND (a.name = '' OR EXISTS (SELECT 1 FROM said d
                     WHERE d.tenant_id = a.tenant_id AND d.agent_id = a.id
                       AND d.label = a.name AND d.id IS DISTINCT FROM f.id))
        )
        UPDATE cloud_meta.agents a SET name = r.name
          FROM right_name r
         WHERE r.tenant_id = a.tenant_id AND r.id = a.id AND a.name <> r.name;
    END IF;
END $$;
