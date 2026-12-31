-- Owned by the kiff_gateway role (internal/dbrole). apps/api
-- deletes a tenant's rows on erasure, and reads one thing: how a call it
-- authorized ended (invocations' state, message and tool_error).
-- It never writes them otherwise.
-- ApplySchema creates the gateway schema itself when it is missing; see there.

-- One row per tool call the gateway has seen. key is also the proposal
-- id and the ToolCall entity id sent to apps/api.
CREATE TABLE IF NOT EXISTS gateway.invocations (
    key           text PRIMARY KEY,
    tenant_id     text NOT NULL,
    credential_id text NOT NULL,
    agent_id      text NOT NULL,
    tool          text NOT NULL,
    operation_id  text NOT NULL DEFAULT '',
    args_hash     text NOT NULL,
    arguments     jsonb NOT NULL,
    state         text NOT NULL,
    exception_id  text NOT NULL DEFAULT '',
    review_url    text NOT NULL DEFAULT '',
    message       text NOT NULL DEFAULT '',
    result        jsonb,
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL
);

-- The dedup window for calls without kiff_operation_id: the open
-- invocation for identical (credential, tool, arguments), replaced only
-- once the window since it opened has passed.
CREATE TABLE IF NOT EXISTS gateway.dedup_slots (
    credential_id  text NOT NULL,
    tool           text NOT NULL,
    args_hash      text NOT NULL,
    invocation_key text NOT NULL,
    opened_at      timestamptz NOT NULL,
    PRIMARY KEY (credential_id, tool, args_hash)
);

-- Tools an account has connected (remote MCP servers). Stored
-- credentials come with the connect flow.
CREATE TABLE IF NOT EXISTS gateway.tools (
    tenant_id       text NOT NULL,
    name            text NOT NULL,
    description     text NOT NULL DEFAULT '',
    input_schema    jsonb NOT NULL,
    upstream_url    text NOT NULL,
    upstream_tool   text NOT NULL,
    amount_arg      text NOT NULL DEFAULT '',
    idempotency_arg text NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, name)
);

-- In-flight rows the stale sweep looks at.
CREATE INDEX IF NOT EXISTS invocations_in_flight
    ON gateway.invocations (updated_at) WHERE state IN ('deciding', 'forwarding');

-- Stored tool credentials: AES-256-GCM, bound to the
-- account and tool; the key id names the gateway key that sealed it.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS credential_key_id text NOT NULL DEFAULT '';
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS credential bytea;
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now();

-- Erasure: apps/api's Deprovision deletes a tenant's rows from
-- every table in this schema that has a tenant_id column, so every
-- gateway table carries one (enforced by TestEveryGatewayTableIsErasable).
ALTER TABLE gateway.dedup_slots ADD COLUMN IF NOT EXISTS tenant_id text NOT NULL DEFAULT '';
UPDATE gateway.dedup_slots d SET tenant_id = i.tenant_id
  FROM gateway.invocations i WHERE d.tenant_id = '' AND i.key = d.invocation_key;
CREATE INDEX IF NOT EXISTS invocations_tenant ON gateway.invocations (tenant_id);
CREATE INDEX IF NOT EXISTS dedup_slots_tenant ON gateway.dedup_slots (tenant_id);

-- The owner's declaration that a tool only reads. Its calls are
-- still decided against the Card, but are never deduplicated.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS read_only boolean NOT NULL DEFAULT false;

-- The machine-readable codes for how a call ended (apps/api's
-- refusal reasons, or the gateway's own), reported with every replay.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS reasons text[] NOT NULL DEFAULT '{}';

-- When a held call stops waiting for the owner, as apps/api
-- reported it, so the agent is told when to stop retrying.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS hold_expires_at timestamptz;

-- The tool's own error, when a call it received came back as one:
-- its message, redacted. Empty when the tool reported success, or the call
-- was never delivered. Kept when the result is purged, so the record still
-- tells a refusal by the tool from a call it carried out.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS tool_error text NOT NULL DEFAULT '';

-- Whether the gateway recorded how a delivered call ended:
-- 'done' (the tool reported success) or 'error' (tool_error says
-- what). Empty for calls delivered before this column, or by an older
-- gateway during a rollout: their outcome was not recorded, and an empty
-- tool_error there proves nothing.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS tool_outcome text NOT NULL DEFAULT '';

-- Which MCP clients each agent connects with,
-- so we know which to verify for chat approvals next. Only the client's
-- own claims and when it was last seen; never arguments or results.
CREATE TABLE IF NOT EXISTS gateway.agent_clients (
    tenant_id       text NOT NULL,
    agent_id        text NOT NULL,
    client_name     text NOT NULL,
    client_version  text NOT NULL,
    url_elicitation boolean NOT NULL,
    last_seen_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, agent_id, client_name)
);

-- Finished calls keep no arguments (they are never forwarded again).
-- Transition and RecoverStale drop them; this clears rows written before
-- that, and is a no-op afterwards.
UPDATE gateway.invocations SET arguments = '{}'::jsonb
 WHERE state IN ('refused', 'forwarded', 'failed', 'unknown') AND arguments <> '{}'::jsonb;

-- What a tool's amount argument means, for display only (unit EUR, scale 2:
-- 8000 is €80.00). Enforcement sums the whole numbers either way.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS amount_unit text NOT NULL DEFAULT '';
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS amount_scale integer NOT NULL DEFAULT 0;

-- Who holds a connection's downstream credential. sealed: KIFF,
-- encrypted (above). verify: nobody; the tool checks KIFF's execution
-- permit itself. relay: the customer's relay, which checks the permit and
-- adds the key; the stored credential is then only the relay's transport
-- credential. audience is what the tool or relay expects in the permit.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS mode text NOT NULL DEFAULT 'sealed';
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS audience text NOT NULL DEFAULT '';

-- Kiff_pending lists one credential's held, sending and unknown calls.
CREATE INDEX IF NOT EXISTS invocations_pending
    ON gateway.invocations (credential_id, created_at DESC) WHERE state IN ('held', 'forwarding', 'unknown');

-- Owner-selected terminal-outcome adapter and durable evidence.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS outcome_contract text NOT NULL DEFAULT '';
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS no_effect_evidence jsonb;
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS execution_binding jsonb;
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS outcome_lookup_tool text NOT NULL DEFAULT '';

-- The string argument naming what a call is on (an order, a
-- customer), sent to KIFF so a Card's resource scope can read it.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS resource_arg text NOT NULL DEFAULT '';

-- One operation of a generic vendor tool as its own governed tool.
-- amount_path and resource_path say where the call carries the amount and
-- the resource ("parameters.amount"); fixed_args are arguments KIFF always
-- sends and the agent can't set ({"stripe_api_operation_id": "PostRefunds"}).
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS amount_path text NOT NULL DEFAULT '';
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS resource_path text NOT NULL DEFAULT '';
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS fixed_args jsonb;

-- The KIFF key that connected a tool, or '' for a person.
-- A connector key (the one planque keeps) tests and removes only the tools
-- it connected, and apps/api reads this to keep its contract writes to them.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS created_by text NOT NULL DEFAULT '';

-- The name people see for a tool, from the vendor's own
-- MCP title when it gives one, set when the tool is connected. Display
-- only: the domain contract never carries it. Rows from before get their
-- vendor tool's name in words, once.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS title text NOT NULL DEFAULT '';
UPDATE gateway.tools
   SET title = upper(left(replace(upstream_tool, '_', ' '), 1)) || substr(replace(upstream_tool, '_', ' '), 2)
 WHERE title = '' AND upstream_tool <> '';

-- The read that says which unit a call is in (a payment's
-- currency): {"tool", "argument", "path"}. A call in another unit than
-- amount_unit is refused before KIFF decides it. NULL: no check.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS unit_lookup jsonb;

-- A tool whose calls don't carry their amount (answering a dispute) reads it
-- from the call's resource with one of the agent's own reads on the same
-- connection (amount lookups): {"tool", "argument", "path"}. KIFF puts what
-- the read says under amount_arg before deciding; a call that carries the
-- amount itself, or whose amount can't be read, is refused. NULL: none.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS amount_lookup jsonb;
-- recipient_lookup is the read that says whether a send's recipient wrote in
-- (contract.RecipientLookup): KIFF makes it at the call. NULL: none.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS recipient_lookup jsonb;

-- The account's own control server (kiff/tafs#206): a tool in verify mode
-- that a person connected, never a connector key, and whose tools the
-- contract also grants to setup_reader, so Setup (as Coach) can use them on
-- its own Cards. A vendor's tools never carry it: on them, setup_reader
-- keeps the read-only tools only.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS control boolean NOT NULL DEFAULT false;

-- The tool's own name at its vendor, when a relay names it (the vendor tool's own name): planque connects "create_refund" as "create_refund_repg", and
-- people read the vendor's name, not the relay's. '' for a direct tool.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS vendor_tool text NOT NULL DEFAULT '';

-- The app the tool belongs to, when its connector names it ("qonto"): KIFF classes
-- its calls by that app's reviewed table (K4, gateway/classes). '' when none is named.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS app text NOT NULL DEFAULT '';
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS destructive_hint boolean NOT NULL DEFAULT false;
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS vendor_pins jsonb;
-- A relay's evidence that a create makes a draft and leaves nothing to send
-- it (contract.DraftFixed): KIFF lowers such a create on its own terms only.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS draft_fixed jsonb;

-- Connection profiles: each profile the owner approved, kept by
-- revision so a decided call keeps the profile it was decided under (floor
-- rule 8). A connection points at the revision now in force; NULL: none
-- yet, its settings above stand.
CREATE TABLE IF NOT EXISTS gateway.profiles (
    tenant_id      text NOT NULL,
    revision       bigint NOT NULL,
    profile        jsonb NOT NULL,
    profile_sha256 text NOT NULL,
    words_sha256   text NOT NULL,
    device_id      text NOT NULL,
    signed_at      timestamptz NOT NULL,
    created_by     text NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, revision)
);
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS profile_revision bigint;

-- The connection profile a call was decided under (connection profiles: a call keeps the profile it was decided under):
-- its replay, receipt and reconciliation use this revision, and a held
-- call whose tool moved to another one is not sent under it. NULL: none.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS profile_revision bigint;

-- How a call carries its amount, from the connection's profile (connection profiles):
-- '' or integer_minor, a whole number in minor units; decimal_string, a
-- decimal written as text that KIFF converts exactly at amount_scale.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS amount_format text NOT NULL DEFAULT '';

-- The verify read after a 2xx write (connection profiles: the verify read): what the vendor
-- said back, compared with what KIFF decided. NULL: no verify read.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS verify_evidence jsonb;

-- An operation paused by its verify read, or a missing path: nothing is
-- sent through it until the owner resumes it. '' runs.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS paused_reason text NOT NULL DEFAULT '';
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS paused_at timestamptz;

-- Probation (connection profiles: probation): one of the first three sent calls of a money
-- operation whose profile no test call proved, for the owner to confirm.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS probation boolean NOT NULL DEFAULT false;

-- When the owner last resumed an operation: a verify read that didn't hold
-- before then pauses it no more.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS resumed_at timestamptz;
CREATE INDEX IF NOT EXISTS invocations_verify ON gateway.invocations (tenant_id, tool, updated_at)
    WHERE verify_evidence IS NOT NULL;

-- What a call's amount meant when it was decided: its unit, scale and the
-- tool's title, fixed with the call so a later change to the connection
-- never rewords it (connection profiles: a call keeps the profile it was decided under). NULL: from before this.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS measure jsonb;

-- When a call came back as an error that the connection itself raised
-- before sending anything (its result's structuredContent says
-- refused_by "connection" and sent false), the connection's code for why,
-- e.g. 'halt_unknown'. Empty otherwise. It's the connection's own report,
-- kept for the words only: it doesn't change what counts toward a Card.
-- Kept when the result is purged.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS connection_refusal text NOT NULL DEFAULT '';

-- The same of a call the connection stopped part of the way (sent true): what came before ran, and nothing after it. For the
-- words only, and never as a refusal before anything was sent: a Card gets nothing back for it.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS connection_stopped text NOT NULL DEFAULT '';

-- Check first (kiff/tafs#498): a money call whose outcome wasn't known (its
-- answer lost, or an error from the vendor with nothing proving no effect)
-- that the profile's status read found at the vendor by its operation id.
-- What the read found: which read, the vendor record's id, when, and the
-- profile revision. NULL: not found that way.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS status_evidence jsonb;

-- Object claims (one object, one agent): which agent is acting on an
-- object, for one kind of action the profile marks (its operation's
-- claim, such as dispute_answer or reminder), keyed by the object the
-- call names (its resource). One row per call of that agent's that holds
-- it: the claim counts while any of them is being decided, held for the
-- owner or being sent, within its lease, so the agent's own later call
-- never hands the object away while an earlier one still waits. Once none
-- counts, or the lease passes, the next agent takes it. Refunds keep
-- thune's own claims (gateway.thune_claims).
CREATE TABLE IF NOT EXISTS gateway.object_claims (
    tenant_id text        NOT NULL,
    kind      text        NOT NULL,
    object    text        NOT NULL,
    agent_id  text        NOT NULL,
    holder    text        NOT NULL,
    taken_at  timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, kind, object, holder)
);

-- Each tool's class (K4: read, write, irreversible, delete, money) and the
-- narrow openings its app's reviewed table gives it ([{"argument","value"}]),
-- which apps/api reads to fill a Card draft's openings: the narrowest first,
-- the whole class only when there is none. Set when a tool is connected and
-- written again at each gateway start, so a table change reaches rows
-- connected before it, and when a profile is applied (its money mark).
-- '' or NULL: not known yet, and a draft opens nothing for the tool (its
-- calls are refused until the owner opens them). class_conditioned: the
-- table has a condition that lowers the class on a call
-- (create_client_invoice with status draft); a draft opens nothing for it,
-- so its other calls stay refused.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class text NOT NULL DEFAULT '';
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_opens jsonb;
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_conditioned boolean NOT NULL DEFAULT false;
-- class_unknown: the class is irreversible by "unknown is closed" alone (no
-- verb or noun any rule knows), on no reviewed route (no reviewed table names
-- it, and it isn't the platform's own on its control host). A draft opens
-- nothing for it: each of its calls asks its owner whatever a Card counts, so
-- no Card says it opens them. Written again at each gateway start.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_unknown boolean NOT NULL DEFAULT false;
-- class_unproved: the class is irreversible because the tool's write is one no
-- review proves (gateway Tool.unproved): no reviewed table names it and no
-- catalog profile says what it does. Its calls are closed like any other
-- irreversible call, and a Card that opens it reads that its app doesn't say
-- what it does, never that it can't be undone. Written again at each gateway
-- start.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_unproved boolean NOT NULL DEFAULT false;
-- class_floor: the lowest kind a Card may sign for the tool (gateway
-- Tool.ClassFloor of its class): the class itself unless only the tool's
-- name says what it does, then one step down (delete to irreversible,
-- irreversible to write), never to a read. KIFF refuses a Card whose kind is
-- lower when it's issued; each call still sends its own floor. '' with class
-- '': not known yet. Written again at each gateway start.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_floor text NOT NULL DEFAULT '';
-- class_known: review says what the tool does (gateway ClassRecord.Known: a
-- reviewed row, a reviewed catalog profile, a control-host tool or the app's
-- destructive mark), and its class doesn't rest on "unknown is closed" alone.
-- KIFF shows it on a drafted grant (kind_known); it changes no class, floor
-- or gate. false until written. Written again at each gateway start.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_known boolean NOT NULL DEFAULT false;
-- class_hands_out: which calls of the tool hand out access (gateway
-- Tool.HandsOutCalls): 'every' where the tool hands out on its own (its row
-- or its twin's, a spelling no twin matches, an output schema that hands
-- out), 'some' where only a call's arguments can make it (a hands_out_unless
-- rule naming it, or a hands_out_when rule of its app), else 'none'. Each
-- such call asks its owner whatever a Card counts. NULL until
-- written, and again while a relay's change is being recorded: KIFF's served
-- gate reads an opened tool with NULL here as "not known", never as running
-- within the Card's limits, so a row stored before this column, or by a
-- gateway that doesn't write it, never says less asking than KIFF does.
-- Written again at each gateway start.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_hands_out text CHECK (class_hands_out IN ('none', 'some', 'every'));

-- class_sheds: a call of the tool that sends only the arguments its reviewed
-- row names harmless is a plain change, never of class (gateway shed.go).
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_sheds boolean NOT NULL DEFAULT false;

-- class_platform: the tool is the platform's own (a control-marked tool on one of
-- KIFF_CONTROL_HOSTS, never a person's server marked control). A Card of such
-- tools alone is one the platform drafts for itself, as a door's or a phone
-- line's, so no rule of its owner's writes over it. NULL until written: KIFF
-- then writes no Card over one of its tools. Written again at each gateway start.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_platform boolean;

-- reaches_only: the addresses its relay says each call of the tool goes to alone (contract.Registration.ReachesOnly). NULL: it says none.
-- class_reaches: whether the tool sends, and who its calls can reach (gateway Reaches), so a Card's line says what they do. '{}': none is held for that.
-- NULL until written: KIFF then says of the tool what it did before. Written again at each gateway start.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS reaches_only jsonb;
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_reaches jsonb;

-- class_runs_text: the tool takes nothing out as its connection fixes it, and its text may run as a formula where it lands (gateway
-- Tool.RunsText), so a Card's line says that and not a delete. NULL until written: the line says what class says.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_runs_text boolean;

-- class_by_itself: whether a call of the tool may ever run with nobody asked, and by what (contract.ByItself…), as the decision takes
-- a Card's count or total for its class. '': not written yet, and a Card's line goes by class_known as before.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_by_itself text NOT NULL DEFAULT '';

-- class_said_of: the digest of a tool nobody reviewed, that its person's own word on it is bound to (gateway Tool.SaidOf). '': no word
-- of theirs lowers what its calls ask, or none is written yet. Written again at each gateway start.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_said_of text NOT NULL DEFAULT '';

-- class_was: the classes the tool had before the one it has, oldest first, each with when it had it (contract.ClassSpan): what a Card
-- says of a tool is what KIFF knew when it was signed. class_last: what class was when a change of the connection cleared it, so one
-- that comes back as it was is no change, and one that doesn't is kept.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_was jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_last text NOT NULL DEFAULT '';

-- class_plain: KIFF can tell a call of the tool that's a plain change by what it sends (gateway Tool.sheds). NULL: not written yet.
-- class_plain_since: when it came to, where it couldn't before. A Card signed earlier said that each call asks, and each still does.
-- A tool from before this column has it from its first record on, where it's told by an argument's value (unless_value).
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_plain boolean;
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS class_plain_since timestamptz;

-- app_name: the app as its people know it ("Google Calendar"), from the relay's
-- own catalog (contract.Connection.AppName). For the lines somebody approves,
-- and nothing else. '' for a tool whose relay hasn't said.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS app_name text NOT NULL DEFAULT '';

-- vendor_args: the tool's relay says that the arguments it takes are the
-- vendor's own, and all that's sent (contract.Connection.VendorArgs).
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS vendor_args boolean NOT NULL DEFAULT false;

-- no_sign_in: the tool is on a server that asks no sign-in (contract.Connection.NoSignIn). Once true, it stays.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS no_sign_in boolean NOT NULL DEFAULT false;

-- calls: where the tool's calls go at its vendor, {method, address}, for one
-- on a person's own key; NULL for none (contract.Registration.Calls). Written
-- when the tool is made, and never after.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS calls jsonb;
-- amount_unit_said: each of the tool's calls is known to be in amount_unit
-- (gateway Tool.EveryCallSaysCurrency): a lookup reads it, the connection fixes
-- it, or the tool requires an argument that names it, and a call that leaves it
-- off goes back to the agent. Only then does a Card's
-- total in money read as enough by itself. false until written, and while a
-- relay's change is being recorded. Written again at each gateway start.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS amount_unit_said boolean NOT NULL DEFAULT false;
-- output_schema: the output schema the tool's server listed for it at connect
-- (MCP's outputSchema), or NULL for none. A read whose output schema hands
-- out access is irreversible and asks every call (gateway shapeHandsOut); it
-- only raises, so a tool with none classes as before.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS output_schema jsonb;

-- What a relay changed on a tool it registered (PATCH /v1/connections/{name}):
-- the relay-owned fields (app, destructive_hint, vendor_pins) before and
-- after, when, and the key that changed them. Never a call's contents.
CREATE TABLE IF NOT EXISTS gateway.tool_patches (
    id         bigserial   PRIMARY KEY,
    tenant_id  text        NOT NULL,
    name       text        NOT NULL,
    at         timestamptz NOT NULL DEFAULT now(),
    key_id     text        NOT NULL,
    old        jsonb       NOT NULL,
    new        jsonb       NOT NULL
);
CREATE INDEX IF NOT EXISTS tool_patches_tool ON gateway.tool_patches (tenant_id, name, at);

-- The call's class (K4) as KIFF was told it when the call was decided, so
-- the call's outcome line logs that class, never one worked out again
-- later. '' for a call from before it was kept.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS kiff_class text NOT NULL DEFAULT '';

-- A pay's checkout block as planque signed it, kept from its describe so a
-- retry sends it again (and its pins, the total and currency KIFF signs into
-- the permit), until it expires and the pay is described again.
-- Text, not jsonb: a retry sends planque's bytes as they came, never a rewrite.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS checkout_block text;

-- How many times a pay's checkout was described: the first describe is
-- "<call>:describe", each one after it "<call>:describe:<n>", n from 2 to 9999,
-- so each describe is its own decision and planque reads n as the pay's own.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS checkout_describes integer NOT NULL DEFAULT 1;

-- A call whose send the connection held and handed to the person, who sees
-- what it would send and sends it exactly as held, or not (planque's
-- held_send with state "handed"): the connection's code. Empty otherwise.
-- Never also a connection_refusal: nothing is known to have left or not, so
-- it's no evidence of no effect, its Card's room stays drawn and a refund's
-- claim is kept (thune: unknown). Kept when the result is purged.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS connection_held text NOT NULL DEFAULT '';

-- A held call's hand (connection_held): the id planque gave the person for
-- it, and how it ended, as planque later answered for that hand to the
-- taf's read on the same connection: 'sent', 'declined' or 'expired'; ''
-- until then. Set once. Declined or expired is evidence of no effect.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS held_hand text NOT NULL DEFAULT '';
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS held_end text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS invocations_held_hand ON gateway.invocations (tenant_id, held_hand) WHERE held_hand <> '';

-- When KIFF last asked the connection itself how a handed send ended (OpenHands); NULL for one it never asked about.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS held_asked_at timestamptz NULL;
CREATE INDEX IF NOT EXISTS invocations_open_hands ON gateway.invocations (updated_at) WHERE held_hand <> '' AND held_end = '';
-- Those that weren't sent, whose Card's room apps/api gives back (tooloutcome.HandWatch).
CREATE INDEX IF NOT EXISTS invocations_unsent_hands ON gateway.invocations (updated_at) WHERE held_end IN ('declined', 'expired');

-- A read's second form, whose answer comes with the links and codes that let
-- somebody in (contract.Registration's hand_over): KIFF asks about each of its
-- calls. false for every tool connected before it.
ALTER TABLE gateway.tools ADD COLUMN IF NOT EXISTS hand_over boolean NOT NULL DEFAULT false;

-- An operation id whose call joined one already waiting for its person: the
-- same tool and arguments, asked for by another run. It names that call for
-- good, so a later try of it is answered with what became of it, never sent
-- again. Goes with the call (invocation_key).
CREATE TABLE IF NOT EXISTS gateway.joined_operations (
    key            text        PRIMARY KEY,
    invocation_key text        NOT NULL REFERENCES gateway.invocations (key) ON DELETE CASCADE,
    tenant_id      text        NOT NULL,
    joined_at      timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS joined_operations_call ON gateway.joined_operations (invocation_key);
CREATE INDEX IF NOT EXISTS joined_operations_tenant ON gateway.joined_operations (tenant_id);
-- The held calls an identical call is looked for among.
CREATE INDEX IF NOT EXISTS invocations_held_same
    ON gateway.invocations (credential_id, tool, args_hash) WHERE state = 'held';

-- What tells that two calls ask for one change, as hashes: a finished call keeps no arguments (invocation.Alike).
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS alike jsonb;

-- What was sent and whose answer was lost, by account and tool: looked for before each change is sent (Store.Lost).
CREATE INDEX IF NOT EXISTS invocations_lost
    ON gateway.invocations (tenant_id, tool) WHERE state = 'unknown';

-- made: the id of the record the call made, as the account's own hash (contract.MadeRecord): '' where it made none, or that can't be
-- said. The answer that named it is dropped after some days, and a later call's card says what the record was made with.
ALTER TABLE gateway.invocations ADD COLUMN IF NOT EXISTS made text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS invocations_made
    ON gateway.invocations (tenant_id, agent_id, made) WHERE made <> '';
