package tenant

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Prune keeps a test account small: what it
// finished with before a cutoff is deleted, and the account goes on as it
// was. Its people and roles, its settings, its live keys, live Cards in use
// and what they have drawn, and anything still open stay. A control version
// replaced before the cutoff goes, and on an account the operators label
// "eval", a Card issued before the cutoff that has drawn nothing since is
// retired (archived): Eval runs leave both behind
// by the thousand, and a live Card is re-read for warnings every minute. A
// test account a person uses keeps its Cards between tests. Only for accounts an
// operator names (KIFF_PRUNE_TENANTS, kiff-tenant prune): a customer's
// Record is never pruned. Pruning also forgets what makes an old
// operation old: its permit binding, its first decision and its gateway
// call. A retry of an operation id from before the cutoff is then decided
// as new, may bind other arguments, and no longer counts as asked before a
// halt. That is fine for test accounts, which never replay work that old,
// and is why a customer's account must never be named.
//
// An operation's history (its events, decisions, Record entries and
// approvals, in the account's schema) goes only once none of it is newer
// than the cutoff and none of it waits for an answer, so an entity's state
// is never rebuilt from part of its history.
//
// Every cloud_meta table appears in exactly one of cloudMetaPruned,
// cloudMetaKeptOnPrune or cloudMetaNotPerTenant;
// TestCloudMetaTablesAreClassifiedForPrune fails on a table in none.

// pruneStep deletes from one table. Its statement takes $1, the tenant,
// and $2, the cutoff.
type pruneStep struct {
	table string
	sql   string
}

// pruneKeptBy are the steps whose statement reads another cloud_meta table
// whose rows keep some of the step's (keptBy): a database without that
// table keeps none by it, and bare runs in the step's place.
var pruneKeptBy = map[string]struct{ keptBy, bare string }{
	// A reported payment's receipt stays (payreports).
	"receipts": {"payment_reports", `DELETE FROM cloud_meta.receipts WHERE tenant_id = $1 AND created_at < $2`},
}

// endedCards are the account's Cards revoked, expired or archived before
// the cutoff.
const endedCards = `SELECT id FROM cloud_meta.mandates WHERE tenant_id = $1
	AND (revoked_at < $2 OR valid_until < $2 OR archived_at < $2)`

// cloudMetaPruned run in order, children before parents.
var cloudMetaPruned = []pruneStep{
	// A control version replaced before the cutoff: a newer version of the
	// same domain and environment was activated before the cutoff too, so no
	// decision since then can name it. The active version always stays.
	{"tenant_controls", `DELETE FROM cloud_meta.tenant_controls c WHERE c.tenant_id = $1
		AND c.status = 'superseded' AND c.activated_at < $2
		AND EXISTS (SELECT 1 FROM cloud_meta.tenant_controls n
			WHERE n.tenant_id = c.tenant_id AND n.domain = c.domain AND n.environment = c.environment
			AND n.activated_at > c.activated_at AND n.activated_at < $2)`},
	// Cards that ended, and what only they hold. Their draws, holders,
	// revisions and warnings go with them (ON DELETE CASCADE).
	{"approver_grants", `DELETE FROM cloud_meta.approver_grants WHERE tenant_id = $1
		AND (revoked_at < $2 OR card_id IN (` + endedCards + `))`},
	{"mandate_effect_releases", `DELETE FROM cloud_meta.mandate_effect_releases WHERE tenant_id = $1
		AND mandate_id IN (` + endedCards + `)`},
	{"mandate_effect_surcharges", `DELETE FROM cloud_meta.mandate_effect_surcharges WHERE tenant_id = $1
		AND mandate_id IN (` + endedCards + `)`},
	{"mandate_exception_entries", `DELETE FROM cloud_meta.mandate_exception_entries WHERE tenant_id = $1
		AND mandate_id IN (` + endedCards + `)`},
	{"trial_draws", `DELETE FROM cloud_meta.trial_draws WHERE tenant_id = $1
		AND mandate_id IN (` + endedCards + `)`},
	// The same statement retires the Cards an Eval account no longer uses:
	// issued before the cutoff, with nothing drawn since. Only an account the
	// operators label "eval" (ops_label): a test account a person uses keeps
	// its Cards between tests. They're archived now, so warnings stop reading
	// them at once, and a later prune deletes them as ended. (Each table has
	// one step; the two don't meet, since a Card archived now isn't archived
	// before the cutoff.)
	{"mandates", `WITH retired AS (UPDATE cloud_meta.mandates m SET archived_at = now() WHERE m.tenant_id = $1
			AND EXISTS (SELECT 1 FROM cloud_meta.tenants t WHERE t.id = $1 AND t.metadata->>'ops_label' = 'eval')
			AND m.revoked_at IS NULL AND m.archived_at IS NULL AND m.issued_at < $2
			AND (m.valid_until IS NULL OR m.valid_until >= $2)
			AND NOT EXISTS (SELECT 1 FROM cloud_meta.mandate_draws d
				WHERE d.tenant_id = m.tenant_id AND d.mandate_id = m.id AND d.drawn_at >= $2)
			RETURNING m.id)
		DELETE FROM cloud_meta.mandates WHERE tenant_id = $1
		AND id IN (` + endedCards + `)`},
	// Holds that ended and count toward no live Card.
	{"mandate_exceptions", `DELETE FROM cloud_meta.mandate_exceptions e WHERE e.tenant_id = $1
		AND e.created_at < $2 AND e.status NOT IN ('held', 'approved')
		AND NOT EXISTS (SELECT 1 FROM cloud_meta.mandate_exception_entries x
			WHERE x.tenant_id = e.tenant_id AND x.exception_id = e.id)`},
	{"hold_answers", `DELETE FROM cloud_meta.hold_answers a WHERE a.tenant_id = $1 AND a.at < $2
		AND NOT EXISTS (SELECT 1 FROM cloud_meta.mandate_exceptions e
			WHERE e.tenant_id = a.tenant_id AND e.id = a.hold_id)`},
	// What a call was about, once it's older than the cutoff: its Record
	// entry goes with the account's schema's history, and this with it.
	{"call_about", `DELETE FROM cloud_meta.call_about WHERE tenant_id = $1 AND created_at < $2`},
	// A step handed to the owner, once it closed with its settled receipt
	// saved and is older than the cutoff: its receipts keep only a hash of
	// its words, so they still verify.
	{"handoffs", `DELETE FROM cloud_meta.handoffs WHERE tenant_id = $1 AND settled_at IS NOT NULL AND created_at < $2`},
	// A "not sure" mark once it has run out.
	{"happened_checking", `DELETE FROM cloud_meta.happened_checking c WHERE c.tenant_id = $1 AND c.until_at < $2`},
	// "Did this happen?" answers once their call no longer counts on a Card.
	{"happened_answers", `DELETE FROM cloud_meta.happened_answers h WHERE h.tenant_id = $1
		AND h.answered_at < $2
		AND NOT EXISTS (SELECT 1 FROM cloud_meta.mandate_draws d
			WHERE d.tenant_id = h.tenant_id AND d.proposal_id = h.proposal_id)`},
	// A refund notice once its call's record is pruned: the notices are
	// found through that record, and until it goes the notice row is what
	// keeps the owner from being told twice.
	{"refund_notices", `DELETE FROM cloud_meta.refund_notices n WHERE n.tenant_id = $1
		AND n.sent_at < $2
		AND NOT EXISTS (SELECT 1 FROM gateway.invocations i
			WHERE i.tenant_id = n.tenant_id AND i.key = n.proposal_id)`},
	{"mandate_proposal_claims", `DELETE FROM cloud_meta.mandate_proposal_claims c WHERE c.tenant_id = $1
		AND c.claimed_at < $2
		AND NOT EXISTS (SELECT 1 FROM cloud_meta.mandate_draws d
			WHERE d.tenant_id = c.tenant_id AND d.proposal_id = c.proposal_id)`},
	// Warnings sent, resolved or done with.
	{"mandate_warning_deliveries", `DELETE FROM cloud_meta.mandate_warning_deliveries WHERE tenant_id = $1
		AND (delivered_at < $2 OR cancelled_at < $2)`},
	{"mandate_warnings", `DELETE FROM cloud_meta.mandate_warnings WHERE tenant_id = $1 AND resolved_at < $2`},
	{"mandate_warning_work", `DELETE FROM cloud_meta.mandate_warning_work WHERE tenant_id = $1 AND completed_at < $2`},
	// Calls on the meters. A test account is never billed.
	{"billable_calls", `DELETE FROM cloud_meta.billable_calls WHERE tenant_id = $1 AND at < $2`},
	{"call_requesters", `DELETE FROM cloud_meta.call_requesters WHERE tenant_id = $1 AND at < $2`},
	// Runs and their credits, by when they ended; a counted run still owed
	// to the balance or to Stripe stays until it's settled.
	{"billable_runs", `DELETE FROM cloud_meta.billable_runs WHERE tenant_id = $1 AND ended_at < $2
		AND (NOT counted OR settled_at IS NOT NULL)`},
	// What was set aside for a run at KIFF's cost that never reported.
	{"making_holds", `DELETE FROM cloud_meta.making_holds WHERE tenant_id = $1 AND made_at < $2`},
	// Voice calls' holds once settled, and the periods' counts of included
	// voice seconds, by when the period started; an open hold stays until
	// it's settled.
	{"voice_holds", `DELETE FROM cloud_meta.voice_holds WHERE tenant_id = $1 AND settled_at < $2`},
	{"voice_included", `DELETE FROM cloud_meta.voice_included WHERE tenant_id = $1 AND period_start < $2`},
	// Hosted browser sessions' holds once settled; an open hold stays until
	// it's settled (the sweep settles one past its bound).
	{"browser_holds", `DELETE FROM cloud_meta.browser_holds WHERE tenant_id = $1 AND settled_at < $2`},
	// Runs' browser seconds, once their period ended: by then each run was
	// charged, with its report or alone.
	{"run_browser", `DELETE FROM cloud_meta.run_browser WHERE tenant_id = $1 AND period_end < $2`},
	// Phone line claims' holds once settled; an open hold stays until it's
	// settled (the sweep releases one past its bound).
	{"phone_holds", `DELETE FROM cloud_meta.phone_holds WHERE tenant_id = $1 AND settled_at < $2`},
	// A page's picture hosts, once expired (each lives 30 minutes).
	{"picture_hosts", `DELETE FROM cloud_meta.picture_hosts WHERE tenant_id = $1 AND expires_at < $2`},
	// Requests for packs, answered or ended.
	{"task_pack_requests", `DELETE FROM cloud_meta.task_pack_requests WHERE tenant_id = $1 AND created_at < $2
		AND (status <> 'open' OR expires_at < $2)`},
	// Records.
	// A reported payment's receipt stays, and its report with it.
	{"receipts", `DELETE FROM cloud_meta.receipts WHERE tenant_id = $1 AND created_at < $2
		AND NOT EXISTS (SELECT 1 FROM cloud_meta.payment_reports p
			WHERE p.tenant_id = cloud_meta.receipts.tenant_id AND p.trace_id = cloud_meta.receipts.trace_id)`},
	{"permit_bindings", `DELETE FROM cloud_meta.permit_bindings WHERE tenant_id = $1 AND created_at < $2`},
	{"alert_deliveries", `DELETE FROM cloud_meta.alert_deliveries WHERE tenant_id = $1 AND attempted_at < $2`},
	{"alert_retries", `DELETE FROM cloud_meta.alert_retries WHERE tenant_id = $1 AND created_at < $2`},
	{"guard_observations", `DELETE FROM cloud_meta.guard_observations WHERE tenant_id = $1 AND observed_at < $2`},
	{"operator_alerts", `DELETE FROM cloud_meta.operator_alerts WHERE tenant_id = $1 AND last_seen_at < $2`},
	{"halt_events", `DELETE FROM cloud_meta.halt_events WHERE tenant_id = $1 AND at < $2`},
	// A computer's asks that ended: their bodies went when they did.
	{"device_asks", `DELETE FROM cloud_meta.device_asks WHERE tenant_id = $1 AND status <> 'open' AND ended_at < $2`},
	// Credentials, sessions and drafts that ended.
	{"developer_sessions", `DELETE FROM cloud_meta.developer_sessions WHERE tenant_id = $1
		AND (revoked_at < $2 OR expires_at < $2)`},
	// An approval check counts 30 minutes after KIFF made it (auth.ApprovalCheck).
	{"approval_checks", `DELETE FROM cloud_meta.approval_checks WHERE tenant_id = $1 AND checked_at < $2`},
	// An approval window is over once it has expired (kiff/tafs#494).
	{"approval_windows", `DELETE FROM cloud_meta.approval_windows WHERE tenant_id = $1 AND expires_at < $2`},
	// A pairing is over once its exp has passed, claimed or not (§5).
	{"pairings", `DELETE FROM cloud_meta.pairings WHERE tenant_id = $1 AND expires_at < $2`},
	// A browser's passkey add is over once its flow has expired, used or not.
	{"passkey_browser_flows", `DELETE FROM cloud_meta.passkey_browser_flows WHERE tenant_id = $1 AND expires_at < $2`},
	// A passkey removed with its device is kept no longer than the device.
	{"passkeys", `DELETE FROM cloud_meta.passkeys WHERE tenant_id = $1 AND revoked_at < $2`},
	{"approval_devices", `DELETE FROM cloud_meta.approval_devices d WHERE d.tenant_id = $1 AND d.revoked_at < $2
		AND NOT EXISTS (SELECT 1 FROM cloud_meta.developer_sessions s WHERE s.device_id = d.id)`},
	{"api_keys", `DELETE FROM cloud_meta.api_keys WHERE tenant_id = $1 AND revoked_at < $2`},
	{"oauth_tokens", `DELETE FROM cloud_meta.oauth_tokens WHERE tenant_id = $1 AND expires_at < $2`},
	{"oauth_codes", `DELETE FROM cloud_meta.oauth_codes WHERE tenant_id = $1 AND expires_at < $2`},
	{"oauth_grants", `DELETE FROM cloud_meta.oauth_grants WHERE tenant_id = $1 AND ended_at < $2`},
	{"oauth_connect_links", `DELETE FROM cloud_meta.oauth_connect_links WHERE tenant_id = $1 AND revoked_at < $2`},
	{"oauth_device_codes", `DELETE FROM cloud_meta.oauth_device_codes WHERE tenant_id = $1 AND expires_at < $2`},
	{"agent_drafts", `DELETE FROM cloud_meta.agent_drafts WHERE tenant_id = $1 AND created_at < $2
		AND (status IN ('discarded', 'failed') OR (status = 'draft' AND expires_at < $2))`},
	{"tenant_invites", `DELETE FROM cloud_meta.tenant_invites WHERE tenant_id = $1
		AND (accepted_at < $2 OR revoked_at < $2 OR expires_at < $2)`},
	{"agents", `DELETE FROM cloud_meta.agents WHERE tenant_id = $1 AND archived_at < $2`},
}

// cloudMetaKeptOnPrune stay, with the reason.
var cloudMetaKeptOnPrune = map[string]string{
	"schemas_applied":                "not an account's: the hash of each store's schema last applied (pgschema)",
	"switches":                       "not an account's: the kill switches, platform-wide (switches)",
	"tenants":                        "the account itself",
	"device_ask_pauses":              "settings: when the person last lifted a computer's ask pause, one row per computer",
	"device_ask_phones":              "settings: the phone a computer asks since that phone's yes, one row per computer",
	"app_terms_consents":             "evidence: the terms each person agreed to at sign-in, kept while the account is",
	"signin_settings":                "a person's own setting (code sign-in), kept while they have a sign-in",
	"signin_codes":                   "no tenant column: a code lapses in ten minutes and codesignin sweeps it",
	"signin_code_uses":               "no tenant column: codesignin sweeps each after a quarter of an hour",
	"signin_counts":                  "no tenant column, only keyed hashes: codesignin sweeps each after a day",
	"tenant_memberships":             "the account's people and roles",
	"subject_tenants":                "who signs in to the account",
	"tenant_governance":              "the account's policy",
	"access_groups":                  "settings: the account's groups",
	"access_group_members":           "settings: who is in each group",
	"access_grants":                  "settings: who each agent is shared with",
	"access_backfill_invites":        "settings: invitations to welcome into Everyone; each goes once accepted",
	"access_reads":                   "security: who read whose work, when and why; kept as the audit is",
	"tenant_domains":                 "settings",
	"tenant_domain_drafts":           "settings",
	"permit_targets":                 "settings: how each tool's permits bind",
	"alert_targets":                  "settings: where alerts go",
	"guard_connections":              "the guards connected; their observations are pruned",
	"guard_decision_cursors":         "how far each guard has reconciled",
	"agent_starts":                   "whether a taf was started; without it, one that waits would run",
	"halts":                          "each agent's halt, on or off; a resumed one's time refuses permits from before it",
	"payment_reports":                "a payment its owner reported as unexpected: kept with its receipt",
	"mandate_draws":                  "what a live Card has drawn, its accounting; goes with its Card",
	"mandate_holders":                "goes with its Card",
	"mandate_revisions":              "goes with its Card",
	"voice_hold_extends":             "goes with its voice call's hold (ON DELETE CASCADE)",
	"mandate_warning_settings":       "goes with its Card",
	"mandate_warning_episodes":       "a live Card's warning state; goes with its Card",
	"support_tickets":                "support history",
	"support_ticket_messages":        "support history",
	"billing_customers":              "billing",
	"task_packs":                     "billing: the packs bought",
	"apple_accounts":                 "billing: the account's App Store token",
	"apple_test_grants":              "billing: the account's App Store sandbox test grant, once per account",
	"google_purchases":               "billing: the account's Google Play purchases",
	"task_pack_draws":                "billing: what each pack paid for; goes with its pack",
	"credit_packs":                   "billing: the packs of credits bought, which never expire",
	"credit_pack_draws":              "billing: which run each pack of credits paid for; goes with its pack",
	"billing_changes":                "billing: who raised the spend limit or turned voice past the credits, kept like the invoices; goes with the account",
	"task_pack_takebacks":            "billing: a payment taken back before its pack was recorded; no tenant column, pruned after 30 days by the ledger",
	"credit_pack_share_takebacks":    "billing: a payment partly refunded before its pack of credits was recorded; no tenant column, pruned after 30 days by the ledger",
	"billing_usage_events":           "billing",
	"billing_discounts":              "billing: the account's rates, what its invoices were discounted at",
	"tenant_usage":                   "billing",
	"operator_audit":                 "security: what operators did",
	"membership_audit":               "security: who changed who could do what",
	"user_wallets":                   "a person's, not the account's",
	"wallet_nonces":                  "a person's, not the account's; expire on their own",
	"known_devices":                  "a person's, not the account's; a device unseen for 180 days goes on its own (newdevice)",
	"new_device_emails":              "a person's, not the account's; gone within minutes, sent or not (newdevice)",
	"device_sign_ins":                "a device sign-in waiting for approval; gone when approved, and expired ones are swept at the next start (10 minutes)",
	"billing_processed_events":       "no account's data",
	"mandate_accounting_cutover":     "no account's data",
	"oauth_clients":                  "no account's data",
	"oauth_requests":                 "no account's data; expire in 10 minutes",
	"signed_requests":                "no account's data; pruned after use",
	"pairing_refusals":               "no account's data; expire with their QR, swept a day later",
	"proof_runs":                     "no customer's data: KIFF's test tenants' integration proofs, swept after 60 days (proofs)",
	"proof_overrides":                "no account's data; swept after 60 days (proofs)",
	"access_backfilled":              "no account's data: that the groups backfill ran",
	"access_archived_grants_cleared": "no account's data: that archived agents' grants were cleared",
}

// gatewayPruned are the gateway's rows the account finished with: calls
// settled before the cutoff, and their dedup slots. Its tools and clients
// stay.
var gatewayPruned = []pruneStep{
	{"invocations", `DELETE FROM gateway.invocations WHERE tenant_id = $1 AND updated_at < $2
		AND state NOT IN ('deciding', 'forwarding', 'held')`},
	{"dedup_slots", `DELETE FROM gateway.dedup_slots WHERE tenant_id = $1 AND opened_at < $2`},
}

// schemaPruned run in the account's own schema, with $1 the cutoff.
// prune_active, built first, holds every entity with anything newer than
// the cutoff or waiting for an answer; nothing of those is deleted.
var schemaPruned = []pruneStep{
	{"kiff_approvals", `DELETE FROM kiff_approvals WHERE inserted_at < $1
		AND entity_id NOT IN (SELECT entity_id FROM pg_temp.prune_active)`},
	{"kiff_decisions", `DELETE FROM kiff_decisions WHERE inserted_at < $1
		AND entity_id NOT IN (SELECT entity_id FROM pg_temp.prune_active)`},
	{"kiff_audit", `DELETE FROM kiff_audit WHERE inserted_at < $1
		AND entity_id NOT IN (SELECT entity_id FROM pg_temp.prune_active)`},
	{"kiff_events", `DELETE FROM kiff_events WHERE inserted_at < $1
		AND entity_id NOT IN (SELECT entity_id FROM pg_temp.prune_active)`},
	{"cloud_attention", `DELETE FROM cloud_attention WHERE status = 'resolved' AND updated_at < $1`},
	{"cloud_attention_events", `DELETE FROM cloud_attention_events e WHERE e.created_at < $1
		AND NOT EXISTS (SELECT 1 FROM cloud_attention_jobs j WHERE j.event_id = e.id AND j.completed_at IS NULL)`},
}

const pruneActiveSQL = `CREATE TEMP TABLE prune_active ON COMMIT DROP AS
	SELECT entity_id FROM kiff_events WHERE inserted_at >= $1
	UNION SELECT entity_id FROM kiff_decisions WHERE inserted_at >= $1
	UNION SELECT entity_id FROM kiff_audit WHERE inserted_at >= $1
	UNION SELECT entity_id FROM kiff_approvals WHERE inserted_at >= $1 OR status = 'pending'`

// MinPruneAge is the youngest cutoff Prune accepts: a day, so a slip in
// configuration can't empty an account's Record of today's work.
const MinPruneAge = 24 * time.Hour

// Pruned is how many rows each table lost, keyed schema.table.
type Pruned map[string]int64

// Total is every row pruned.
func (p Pruned) Total() int64 {
	var n int64
	for _, v := range p {
		n += v
	}
	return n
}

// Prune deletes what tenantID finished with before now-age, in one
// transaction. dry counts the same rows and keeps them. Tables a database
// doesn't have are skipped.
func (p *Provisioner) Prune(ctx context.Context, tenantID string, age time.Duration, now time.Time, dry bool) (Pruned, error) {
	if age < MinPruneAge {
		return nil, fmt.Errorf("prune: %s is younger than %s", age, MinPruneAge)
	}
	t, err := p.store.Get(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("prune: %w", err)
	}
	if t.Status != StatusActive {
		return nil, fmt.Errorf("prune: tenant %s is %s, not active", tenantID, t.Status)
	}
	schema := SchemaNameFor(tenantID)
	if !validSchemaName(schema) {
		return nil, fmt.Errorf("%w: derived schema name failed validation: %s", ErrInvalidTenant, schema)
	}
	cutoff := now.Add(-age)

	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("prune: %w", err)
	}
	defer tx.Rollback(ctx)

	out := Pruned{}
	exists := func(schema, table string) (bool, error) {
		var ok bool
		err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, pgx.Identifier{schema, table}.Sanitize()).Scan(&ok)
		return ok, err
	}
	run := func(schema string, steps []pruneStep, args ...any) error {
		for _, s := range steps {
			ok, err := exists(schema, s.table)
			if err != nil {
				return fmt.Errorf("prune %s.%s: %w", schema, s.table, err)
			}
			if !ok {
				continue
			}
			sql := s.sql
			if k, ok := pruneKeptBy[s.table]; ok && schema == MetaSchema {
				kept, err := exists(MetaSchema, k.keptBy)
				if err != nil {
					return fmt.Errorf("prune %s.%s: %w", schema, s.table, err)
				}
				if !kept {
					sql = k.bare
				}
			}
			tag, err := tx.Exec(ctx, sql, args...)
			if err != nil {
				return fmt.Errorf("prune %s.%s: %w", schema, s.table, err)
			}
			if n := tag.RowsAffected(); n > 0 {
				out[schema+"."+s.table] += n
			}
		}
		return nil
	}
	if err := run(MetaSchema, cloudMetaPruned, tenantID, cutoff); err != nil {
		return nil, err
	}
	if err := run(gatewaySchema, gatewayPruned, tenantID, cutoff); err != nil {
		return nil, err
	}

	// The account's own schema: its framework tables must all be there,
	// or an entity's activity could be missed.
	for _, table := range []string{"kiff_events", "kiff_decisions", "kiff_audit", "kiff_approvals"} {
		ok, err := exists(schema, table)
		if err != nil {
			return nil, fmt.Errorf("prune %s.%s: %w", schema, table, err)
		}
		if !ok {
			return nil, fmt.Errorf("prune: %s has no %s", schema, table)
		}
	}
	if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+pgx.Identifier{schema}.Sanitize()); err != nil {
		return nil, fmt.Errorf("prune: %w", err)
	}
	if _, err := tx.Exec(ctx, pruneActiveSQL, cutoff); err != nil {
		return nil, fmt.Errorf("prune: active entities: %w", err)
	}
	if err := run(schema, schemaPruned, cutoff); err != nil {
		return nil, err
	}

	if dry {
		return out, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("prune: %w", err)
	}
	return out, nil
}
