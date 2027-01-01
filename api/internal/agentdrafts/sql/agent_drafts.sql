-- agent_drafts: a draft of a new agent and its Cards. It
-- grants nothing until an owner confirms it; its key is minted only when
-- the holder of the draft's claim secret collects it, once. Idempotent.
CREATE TABLE IF NOT EXISTS cloud_meta.agent_drafts (
    id            TEXT        PRIMARY KEY,
    tenant_id     TEXT        NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    agent_id      TEXT        NOT NULL,
    label         TEXT        NOT NULL DEFAULT '',
    cards         JSONB       NOT NULL,
    version       TEXT        NOT NULL,
    status        TEXT        NOT NULL,
    created_by    TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at    TIMESTAMPTZ NOT NULL,
    confirmed_by  TEXT        NOT NULL DEFAULT '',
    confirmed_role TEXT       NOT NULL DEFAULT '',
    confirmed_at  TIMESTAMPTZ NULL,
    card_ids      JSONB       NOT NULL DEFAULT '[]'::JSONB,
    claim_hash    TEXT        NOT NULL,
    claimed_at    TIMESTAMPTZ NULL,
    key_id        TEXT        NOT NULL DEFAULT '',
    reason        TEXT        NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS agent_drafts_tenant_idx ON cloud_meta.agent_drafts (tenant_id, created_at DESC);

-- The drafts a sweep must finish: rolling back, discarding, or confirming.
CREATE INDEX IF NOT EXISTS agent_drafts_unsettled_idx ON cloud_meta.agent_drafts (status)
    WHERE status IN ('confirming', 'rolling_back', 'discarding');

-- A revision draft (kiff/tafs#107): for an agent that already holds Cards.
-- Its Cards revise or add to the agent's, it mints no key, and revises
-- lists the Cards it revises with the revision each was drafted from.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS revision BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS revises JSONB NOT NULL DEFAULT '[]'::JSONB;

-- The agent's Cards a revision draft revokes on confirmation, with the
-- revision each was drafted from: going back to a version that didn't hold
-- them (kiff/tafs#107).
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS retires JSONB NOT NULL DEFAULT '[]'::JSONB;
-- Whether it is a restore, which retires the agent's other Cards: retires
-- can be empty, and a Card issued before confirmation must still be caught.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS retire_rest BOOLEAN NOT NULL DEFAULT false;

-- A draft's latest trial (kiff/tafs#173): its trial Cards, when it started,
-- when they lapse, and how it ended. NULL when it was never tried.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS trial JSONB NULL;
CREATE INDEX IF NOT EXISTS agent_drafts_trying_idx ON cloud_meta.agent_drafts (tenant_id, agent_id)
    WHERE status = 'trying';

-- The held call a draft was made for ("Allow this from now on"): the
-- exception's id; '' for every other draft.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS from_hold TEXT NOT NULL DEFAULT '';

-- The lines its owner reads (the Card as lines by category,
-- its own design): part of what's confirmed, never what's enforced.
-- NULL for a draft with none, drawn from its Cards as before.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS lines JSONB NULL;

-- Unused: no draft takes another's place any more. Nothing reads or writes these three, and they stay until the table's
-- next clean-up, so the KIFF before this one still runs on it.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS replaces_draft TEXT NOT NULL DEFAULT '';
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS replaces_version TEXT NOT NULL DEFAULT '';
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS replaced_by TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS agent_drafts_replaces_idx ON cloud_meta.agent_drafts (tenant_id, replaces_draft)
    WHERE replaces_draft <> '';

-- The new taf waits for its person's Start: nothing it calls is sent until then
-- (cloud_meta.agent_starts, written as it's confirmed).
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS waits_for_start BOOLEAN NOT NULL DEFAULT false;
-- Read at each call of an agent with no such record (SignedToWait).
CREATE INDEX IF NOT EXISTS agent_drafts_waits_idx ON cloud_meta.agent_drafts (tenant_id, agent_id)
    WHERE waits_for_start;

-- The connections a draft's one approval also connects, as planque named them and as its version holds them; and that
-- approval as its person signed it, for planque to check itself. NULL for every other draft.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS connects JSONB NULL;
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS inner_version TEXT NOT NULL DEFAULT ''; -- the version before they were folded in
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS approval JSONB NULL;

-- The rules its owner agreed, for a draft whose Cards KIFF wrote from them, and their digest, which its version names.
-- NULL and '' for a draft made from Cards.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS rules JSONB NULL;
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS rules_digest TEXT NOT NULL DEFAULT '';
-- Which of the account's tools each rule is for, and what of the rules was the assistant's idea ('[]': nothing was). NULL
-- until it's said, on its owner's own session.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS rule_actions JSONB NULL;
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS suggested JSONB NULL;

-- Who gets the agent's work when it's done, by id, with the name each was read by and what's handed over, as the draft's
-- version holds them. NULL for a draft whose agent hands its work to nobody.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS hands_to JSONB NULL;

-- Who discarded the draft, and when: a no is kept with whose it was, as a yes is (confirmed_by). '' and NULL for one nobody
-- discarded, and for one discarded before this.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS withdrawn_by TEXT NOT NULL DEFAULT '';
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS withdrawn_at TIMESTAMPTZ NULL;

-- The names the draft's tools were read by on its lines, as its version holds them: what tells two accounts of one app apart,
-- to the agent and on a call that waits. NULL for a draft with no lines, and for one made before this.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS tool_names JSONB NULL;
CREATE INDEX IF NOT EXISTS agent_drafts_tool_names_idx ON cloud_meta.agent_drafts (tenant_id, confirmed_at)
    WHERE tool_names IS NOT NULL;

-- The tools of Coach's own that the draft's confirm also gave, each with the terms its person was shown: what's ever connected
-- on that yes. NULL for a yes to the job alone, and for every draft confirmed before this.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS coach_given JSONB NULL;
-- When those were connected and their Cards issued: a yes is carried out once. NULL until then.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS coach_done_at TIMESTAMPTZ NULL;
CREATE INDEX IF NOT EXISTS agent_drafts_coach_pending_idx ON cloud_meta.agent_drafts (tenant_id, confirmed_at)
    WHERE coach_given IS NOT NULL AND coach_done_at IS NULL;
-- When Coach was last given its tools on an account: a card made before that gives them no more.
CREATE INDEX IF NOT EXISTS agent_drafts_coach_done_idx ON cloud_meta.agent_drafts (tenant_id, coach_done_at)
    WHERE coach_done_at IS NOT NULL;

-- What the taf is for, in one line, as its version holds it: its person signs it, and it stands on no Card. '' for a draft that
-- says nothing of it, and for every one made before this.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS job TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS agent_drafts_job_idx ON cloud_meta.agent_drafts (tenant_id, agent_id, confirmed_at)
    WHERE job <> '';

-- When tafs cloud took the word of its approval (tell.go); NULL while it's owed. Those approved before this column are marked as
-- told, once, as it's added: nothing old is made by itself.
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'cloud_meta' AND table_name = 'agent_drafts' AND column_name = 'approval_told_at') THEN
        ALTER TABLE cloud_meta.agent_drafts ADD COLUMN approval_told_at TIMESTAMPTZ NULL;
        UPDATE cloud_meta.agent_drafts SET approval_told_at = confirmed_at WHERE confirmed_at IS NOT NULL;
    END IF;
END $$;
CREATE INDEX IF NOT EXISTS agent_drafts_untold_idx ON cloud_meta.agent_drafts (confirmed_at)
    WHERE status = 'confirmed' AND approval_told_at IS NULL;
-- One whose yes was given back (YesGivenBack, tell.go) stays owed until it's taken.
CREATE INDEX IF NOT EXISTS agent_drafts_given_back_untold_idx ON cloud_meta.agent_drafts (confirmed_at)
    WHERE withdrawn_by = 'kiff:approved-step' AND approval_told_at IS NULL;

-- The language the draft's person was answered in as it was made, and who they are: its lines are written in it for them alone,
-- and it's in no version. '' for a draft that nobody said it of, and for every one made before this.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS chat_lang TEXT NOT NULL DEFAULT '';
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS chat_user TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS agent_drafts_chat_lang_idx ON cloud_meta.agent_drafts (tenant_id, agent_id, confirmed_at)
    WHERE chat_lang <> '';

-- When the draft's taf works, as its person signs it (starts.go); NULL for a draft that says nothing of it, and for every one
-- made before this.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS starts JSONB NULL;

-- The agent whose own key submitted the draft: the one that may take it back while nobody has said yes to it (D.TakenBackBy).
-- '' for one that a person or an account's key submitted, and for every one made before this.
ALTER TABLE cloud_meta.agent_drafts ADD COLUMN IF NOT EXISTS by_agent TEXT NOT NULL DEFAULT '';
