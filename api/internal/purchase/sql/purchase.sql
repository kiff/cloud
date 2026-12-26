CREATE SCHEMA IF NOT EXISTS purchase;

-- One row per case version. Only the newest version of a case is live: a
-- new version supersedes the earlier ones and releases their reservation.
CREATE TABLE IF NOT EXISTS purchase.cases (
    tenant_id     TEXT        NOT NULL,
    case_id       TEXT        NOT NULL,
    version       INT         NOT NULL,
    digest        TEXT        NOT NULL,
    body          JSONB       NOT NULL,
    state         TEXT        NOT NULL,
    ended         TEXT        NOT NULL DEFAULT '',
    card_id       TEXT        NOT NULL,
    currency      TEXT        NOT NULL,
    max_amount    BIGINT      NOT NULL,
    decided       JSONB,
    reserved      BIGINT      NOT NULL DEFAULT 0,
    room_day      DATE,
    decided_at    TIMESTAMPTZ,
    valid_until   TIMESTAMPTZ,
    approved_once BOOLEAN     NOT NULL DEFAULT false,
    authorized    BIGINT      NOT NULL DEFAULT 0,
    lease_holder  TEXT        NOT NULL DEFAULT '',
    lease_until   TIMESTAMPTZ,
    outcome       TEXT        NOT NULL DEFAULT 'none',
    issued_card   TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, case_id, version)
);

-- The live authorization finds a case by its issued card: one card per case.
CREATE UNIQUE INDEX IF NOT EXISTS purchase_cases_card ON purchase.cases (issued_card) WHERE issued_card <> '';

-- A Card's room, per day and currency: a reservation is a conditional
-- update here, in the decision's transaction.
CREATE TABLE IF NOT EXISTS purchase.room (
    tenant_id TEXT   NOT NULL,
    card_id   TEXT   NOT NULL,
    day       DATE   NOT NULL,
    currency  TEXT   NOT NULL,
    used      BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, card_id, day, currency)
);

-- Each live authorization's answer, once: a repeat of the same
-- authorization id gets the same answer.
CREATE TABLE IF NOT EXISTS purchase.authorizations (
    authorization_id TEXT        PRIMARY KEY,
    tenant_id        TEXT        NOT NULL,
    case_id          TEXT        NOT NULL,
    version          INT         NOT NULL,
    approved         BOOLEAN     NOT NULL,
    reason           TEXT        NOT NULL,
    amount           BIGINT      NOT NULL,
    at               TIMESTAMPTZ NOT NULL
);

-- Each business is its own connected account at the issuer, and the
-- cardholder: an authorization counts only on its tenant's account.
CREATE TABLE IF NOT EXISTS purchase.accounts (
    tenant_id TEXT PRIMARY KEY,
    account   TEXT NOT NULL
);
-- A real connected account is one tenant's. The platform's own test account
-- ('platform', PlatformAccount) serves every test tenant recorded on it: an
-- issuer event on it names its tenant by the card's case, never by the
-- account. A table made before keeps its plain unique key until this drops it.
ALTER TABLE purchase.accounts DROP CONSTRAINT IF EXISTS accounts_account_key;
CREATE UNIQUE INDEX IF NOT EXISTS purchase_accounts_account ON purchase.accounts (account) WHERE account <> 'platform';

-- The issuer's events, once each: a replayed event id is refused.
CREATE TABLE IF NOT EXISTS purchase.events (
    event_id TEXT        PRIMARY KEY,
    at       TIMESTAMPTZ NOT NULL
);

-- The hold KIFF opened for a case the owner decides: its answer signs the
-- case's purchase line.
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS exception_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS purchase_cases_exception ON purchase.cases (tenant_id, exception_id) WHERE exception_id <> '';

-- What the receipt says of each authorization: the issuer's merchant beside
-- the case's, and the issuer's verification result.
ALTER TABLE purchase.authorizations ADD COLUMN IF NOT EXISTS merchant_name TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.authorizations ADD COLUMN IF NOT EXISTS merchant_category TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.authorizations ADD COLUMN IF NOT EXISTS verification TEXT NOT NULL DEFAULT '';
-- The rest of the issuer's merchant identity on each authorization: the
-- network merchant id, the category's code, the merchant's city, postal
-- code and address, and the acquiring institution. No card data.
ALTER TABLE purchase.authorizations ADD COLUMN IF NOT EXISTS merchant_network_id TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.authorizations ADD COLUMN IF NOT EXISTS merchant_category_code TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.authorizations ADD COLUMN IF NOT EXISTS merchant_city TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.authorizations ADD COLUMN IF NOT EXISTS merchant_postal TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.authorizations ADD COLUMN IF NOT EXISTS merchant_url TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.authorizations ADD COLUMN IF NOT EXISTS acquirer TEXT NOT NULL DEFAULT '';

-- The issuer's money events on a case's card (a capture, a refund), once
-- each by the issuer's event id: what the money's status is read from. An
-- event for a card in no case is kept with an empty case, to be found.
CREATE TABLE IF NOT EXISTS purchase.card_events (
    event_id         TEXT        PRIMARY KEY,
    tenant_id        TEXT        NOT NULL,
    case_id          TEXT        NOT NULL,
    version          INT         NOT NULL,
    card             TEXT        NOT NULL,
    kind             TEXT        NOT NULL,
    authorization_id TEXT        NOT NULL,
    amount           BIGINT      NOT NULL,
    at               TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS purchase_card_events_case ON purchase.card_events (tenant_id, case_id, version);

-- A Card whose buying is paused: a force capture or an over-capture on one
-- of its purchases, or a capture on one KIFF has as not bought. card_id '*'
-- pauses every Card of the account: a capture on a card no case issued.
-- Within limits buys nothing until the owner resumes it; the owner's own
-- approval still decides.
CREATE TABLE IF NOT EXISTS purchase.paused (
    tenant_id TEXT        NOT NULL,
    card_id   TEXT        NOT NULL,
    reason    TEXT        NOT NULL,
    case_id   TEXT        NOT NULL,
    at        TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, card_id)
);

-- The order the shop confirmed, as the execution read it on the page.
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS order_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS order_confirmed_at TIMESTAMPTZ;

-- A case's pay, once submitted to planque-pay: the browser grant whose relay
-- KIFF pulls the outcome from, the assignment planque gave, and when.
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS pay_grant TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS pay_assignment TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS pay_submitted_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS purchase_cases_submitted ON purchase.cases (pay_submitted_at) WHERE state = 'executing' AND pay_assignment <> '';

-- The checkout planque signed for a case (its block's lines, total,
-- currency, shipping, tax, merchant, delivery and Stripe profile), kept as
-- planque wrote it: the pay's purchase argument carries it back verbatim.
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS checkout JSONB;

-- Where a case's pay goes and acts, kept at opening: the relay audience its
-- checkout block came through, and the checkout page and control. The pay's
-- permit is minted from these, never from a call.
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS pay_audience TEXT NOT NULL DEFAULT '';
-- The pay's tool as its connection serves it for the grant (browse_pay, or with the grant's mark): its permit is bound to that name.
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS pay_tool TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS pay_url TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS pay_ref TEXT NOT NULL DEFAULT '';

-- The card and pay permits KIFF minted from a case, kept until they expire:
-- the same holder asking again gets the same permit back, never a second.
CREATE TABLE IF NOT EXISTS purchase.minted (
    tenant_id  TEXT        NOT NULL,
    op         TEXT        NOT NULL,
    permit     TEXT        NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, op)
);

-- A v2 checkout block's nonce, taken when its pay is released (never when
-- it's held, so the owner's own approval isn't a replay): the same pay may
-- show it again, another pay never. A block holds 15 minutes, so a day's
-- nonces are enough to keep.
CREATE TABLE IF NOT EXISTS purchase.checkout_nonces (
    tenant_id TEXT        NOT NULL,
    nonce     TEXT        NOT NULL,
    op        TEXT        NOT NULL,
    at        TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, nonce)
);
CREATE INDEX IF NOT EXISTS purchase_checkout_nonces_at ON purchase.checkout_nonces (at);

-- The shops KIFF knows, per account: for each site and seller (a
-- marketplace's sellers are each their own key), the set of issuer
-- identities seen on its first settled, reconciled order, and those the
-- owner allowed (known.go). An authorization at a key with entries must be
-- one of them.
CREATE TABLE IF NOT EXISTS purchase.known_merchants (
    tenant_id  TEXT        NOT NULL,
    site       TEXT        NOT NULL,
    seller     TEXT        NOT NULL,
    network_id TEXT        NOT NULL,
    acquirer   TEXT        NOT NULL,
    descriptor TEXT        NOT NULL DEFAULT '',
    at         TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, site, seller, network_id, acquirer)
);

-- An authorization declined because its issuer identity isn't one KIFF
-- knows for its key: the owner's question, once per key and identity,
-- until they allow it with the approval key.
CREATE TABLE IF NOT EXISTS purchase.merchant_asks (
    ask_id      TEXT        PRIMARY KEY,
    tenant_id   TEXT        NOT NULL,
    site        TEXT        NOT NULL,
    seller      TEXT        NOT NULL,
    network_id  TEXT        NOT NULL,
    acquirer    TEXT        NOT NULL,
    descriptor  TEXT        NOT NULL DEFAULT '',
    case_id     TEXT        NOT NULL,
    version     INT         NOT NULL,
    state       TEXT        NOT NULL,
    at          TIMESTAMPTZ NOT NULL,
    answered_at TIMESTAMPTZ,
    answered_by TEXT        NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS purchase_merchant_asks_pending ON purchase.merchant_asks (tenant_id, at) WHERE state = 'pending';

-- Every change to a key's set: what was added, how (learned or allowed),
-- by whom, from which case, and when. Never updated or deleted.
CREATE TABLE IF NOT EXISTS purchase.merchant_changes (
    id         BIGSERIAL   PRIMARY KEY,
    tenant_id  TEXT        NOT NULL,
    site       TEXT        NOT NULL,
    seller     TEXT        NOT NULL,
    network_id TEXT        NOT NULL,
    acquirer   TEXT        NOT NULL,
    change     TEXT        NOT NULL,
    by_whom    TEXT        NOT NULL,
    case_id    TEXT        NOT NULL,
    version    INT         NOT NULL,
    at         TIMESTAMPTZ NOT NULL
);

-- The issuer's final decline of a request (KIFF's request id,
-- "<authorization>#<i>"), kept whether or not KIFF's own answer is recorded
-- yet: an approval KIFF commits after the issuer already declined it is
-- recorded as declined (Authorize), and one recorded before is marked so.
CREATE TABLE IF NOT EXISTS purchase.issuer_declines (
    request_id TEXT        PRIMARY KEY,
    tenant_id  TEXT        NOT NULL,
    at         TIMESTAMPTZ NOT NULL
);

-- The issuer's mode a case was opened in (false: test mode): an
-- authorization in another mode is declined, so a test-mode event never
-- acts on a live case, or the reverse.
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS livemode BOOLEAN NOT NULL DEFAULT false;

-- The business's country, as the issuer verified it (its account.updated), for the Cards-that-buy gate (country.go).
-- Empty until the issuer says; reset when a tenant's connected account changes.
ALTER TABLE purchase.accounts ADD COLUMN IF NOT EXISTS country TEXT NOT NULL DEFAULT '';
-- When the issuer's event that gave the country was created (unix seconds): an older account.updated never replaces it.
ALTER TABLE purchase.accounts ADD COLUMN IF NOT EXISTS country_at BIGINT NOT NULL DEFAULT 0;

-- A capture as the issuer wrote it: the card's currency, and the shop's own amount and currency when it charged in
-- another (its FX), with the shop's name as the capture names it.
ALTER TABLE purchase.card_events ADD COLUMN IF NOT EXISTS currency TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.card_events ADD COLUMN IF NOT EXISTS merchant_amount BIGINT NOT NULL DEFAULT 0;
ALTER TABLE purchase.card_events ADD COLUMN IF NOT EXISTS merchant_currency TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.card_events ADD COLUMN IF NOT EXISTS merchant_name TEXT NOT NULL DEFAULT '';

-- A capture the owner must see that no case's settlement shows (card_exceptions.go): one on a card no case issued
-- (capture_no_case, card_id '*': the account's buying by card is paused, since no Card can be named), and one on a case
-- KIFF has as not bought (capture_after_end). Codes and facts only, never words: tafs cloud words them. Open until
-- the owner resumes the Card (or the account) it paused.
CREATE TABLE IF NOT EXISTS purchase.card_exceptions (
    event_id          TEXT        PRIMARY KEY,
    tenant_id         TEXT        NOT NULL,
    code              TEXT        NOT NULL,
    card_id           TEXT        NOT NULL,
    issued_card       TEXT        NOT NULL,
    case_id           TEXT        NOT NULL,
    agent             TEXT        NOT NULL,
    merchant_name     TEXT        NOT NULL,
    amount            BIGINT      NOT NULL,
    currency          TEXT        NOT NULL,
    merchant_amount   BIGINT      NOT NULL,
    merchant_currency TEXT        NOT NULL,
    at                TIMESTAMPTZ NOT NULL,
    resumed_at        TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS purchase_card_exceptions_open ON purchase.card_exceptions (tenant_id) WHERE resumed_at IS NULL;

-- When the account was told of a purchase its Card decided, once the bank had said yes to it: NULL until then, and for every
-- purchase its owner approved themselves.
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS told_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS purchase_cases_untold ON purchase.cases (decided_at) WHERE told_at IS NULL AND approved_once;

-- The run its taf paid in, as the call's own key said ('' for a call that named none), and whether the case waits because the same
-- was bought in that run already (Store.boughtInThisRun): why it asks, as its owner reads it.
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS agent_run TEXT NOT NULL DEFAULT '';
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS asks_again BOOLEAN NOT NULL DEFAULT false;

-- Why the connection server refused the case's pay before anything left for the shop, by its signed word ('' for none): with nothing
-- of the bank's on the case, it ends as not bought once its lease is over (Store.EndUnsent).
ALTER TABLE purchase.cases ADD COLUMN IF NOT EXISTS pay_refused TEXT NOT NULL DEFAULT '';

-- When the account was told by mail of a charge that no purchase's outcome shows: NULL until then.
ALTER TABLE purchase.card_exceptions ADD COLUMN IF NOT EXISTS told_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS purchase_card_exceptions_untold ON purchase.card_exceptions (at) WHERE told_at IS NULL;
