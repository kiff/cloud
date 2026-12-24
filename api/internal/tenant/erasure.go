package tenant

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// What a hard delete does to cloud_meta. Every cloud_meta table, whatever it is keyed by, appears
// in exactly one of the lists below; TestCloudMetaTablesAreClassified
// fails on a table in none of them, so a new table cannot skip the
// decision. eraseCloudMeta reads the same lists.

// cloudMetaErased are deleted, children before parents.
var cloudMetaErased = []string{
	"mandate_warning_deliveries",
	"mandate_warnings",
	"mandate_warning_episodes",
	"mandate_warning_work",
	"mandate_warning_settings",
	"approver_grants",
	"mandate_effect_releases",
	"mandate_effect_surcharges",
	"happened_answers",
	"happened_checking",
	"refund_notices", // which refund notices the owner was sent
	"mandate_draws",
	"trial_draws",
	// Which call each operation is bound to, and its permit id.
	"permit_bindings",
	"permit_targets",
	"call_about", // what each call is about, in the taf's words
	"handoffs",   // steps a taf handed to its owner: their words, and who answered
	"mandate_exception_entries",
	"mandate_exceptions",
	"mandate_revisions",
	"mandate_proposal_claims",
	"mandate_holders",
	"mandates",
	"access_reads",  // who read whose work, and why: its notes may hold personal details
	"access_grants", // who each agent is shared with
	"access_backfill_invites",
	"access_group_members", // the account's groups' people
	"access_groups",
	"agent_starts", // which new tafs wait for their person to start them
	"agents",
	"guard_observations",
	"guard_connections",
	"guard_decision_cursors",
	"tenant_controls",
	"tenant_domain_drafts",
	"tenant_domains",
	"alert_retries", // queued deliveries hold the payload body
	"agent_drafts",  // drafts of new agents and their Cards
	"halt_events",   // the owner's halts and resumes
	"halts",
	"alert_deliveries",
	"alert_targets",
	// Agent connections and their tokens (tokens and codes
	// first). The keys they own are api_keys rows, erased just below.
	"oauth_tokens",
	"oauth_codes",
	"oauth_grants",
	"oauth_connect_links",
	"oauth_device_codes", // pending codes carry no tenant until approved
	"app_terms_consents", // the terms each person agreed to when signing in inside the tafs apps
	"api_keys",
	// A computer's asks to its phone (design/add-this-mac.md): an open one
	// holds the request it asks for; and when its pause was last lifted.
	"device_asks",
	"device_ask_pauses",
	"device_ask_phones",
	"developer_sessions",
	"pairings",              // computers a phone approved, with their keys and names
	"passkey_browser_flows", // a browser's passkey adds: their flow and code, only hashed
	"passkeys",              // a computer's own passkey: its public key and counter
	"approval_checks",       // KIFF's checks of approvals, before the devices they name
	"approval_windows",      // Before the devices they name
	"approval_devices",      // After the sessions that name them
	"support_tickets",       // its messages are deleted first, through ticket_id
	// The database copy. Anchored hashes stay on chain, unlinkable once
	// the salt is destroyed. A reported payment's report goes with it.
	"payment_reports",
	"receipts",
	"operator_alerts",
	// The account's people, invitations (email addresses),
	// policy, and who answered each hold.
	"hold_answers",
	"tenant_governance",
	"tenant_invites",
	"tenant_memberships", // like subject_tenants: wallets of people left with no account follow
	"subject_tenants",    // wallets of people left with no account follow
	// Each call's agent, tool and how it counted on the meters. What
	// Stripe was told stays in billing_usage_events.
	"billable_calls",
	"call_requesters",
	// Each run of a taf or of Coach that used AI, and its credits.
	"billable_runs",
	// What each run going at KIFF's cost may still cost.
	"making_holds",
	// Each voice call's hold (its seconds), and the periods' counts of
	// included voice seconds.
	"voice_holds",
	"voice_included",
	// Each hosted browser session's hold (its bound, then its seconds and
	// credits once settled).
	"browser_holds",
	// Each run's browser seconds and what of them was charged.
	"run_browser",
	// Each phone line claim's hold (its credits, and whether it was charged).
	"phone_holds",
	// The hosts each page of the account's runs loaded its pictures from.
	"picture_hosts",
	// Which task each pack paid for, and the members' requests for packs
	// or a raise (their reasons and the answers' notes).
	"task_pack_draws",
	"task_pack_requests",
	// Which run each pack of credits paid for.
	"credit_pack_draws",
	// Who raised the spend limit or turned voice past the credits, and on
	// which device: the account's own record of what it let itself spend.
	"billing_changes",
}

// cloudMetaErasedThroughParent are keyed by their parent, not the
// tenant, and are deleted through it first: table → (column, parent).
var cloudMetaErasedThroughParent = map[string][2]string{
	"support_ticket_messages": {"ticket_id", "support_tickets"},
	// Each extend of a voice call's hold: its seconds and credits.
	"voice_hold_extends": {"hold_id", "voice_holds"},
}

// cloudMetaErasedBySubject are keyed by a person, not the tenant. A
// person belongs to one account (subject_tenants is keyed by subject), so
// the erased account's members are left with none and these rows go.
var cloudMetaErasedBySubject = []string{
	"wallet_nonces",
	"user_wallets",
	// A hash of each device a person signed in on, and a new-device email
	// waiting a moment to go (newdevice): the person's, not the account's.
	"new_device_emails",
	"known_devices",
	// A device sign-in waiting for approval carries a person only for a
	// re-link (the session's); gone when approved or within 10 minutes.
	"device_sign_ins",
	// Signing in with a code sent by email (codesignin): the person's
	// setting, a code waiting (a keyed hash, ten minutes) and when they
	// last signed in with one (a quarter of an hour).
	"signin_settings",
	"signin_codes",
	"signin_code_uses",
}

// cloudMetaNotPerTenant hold no tenant's or person's data.
var cloudMetaNotPerTenant = map[string]string{
	"access_backfilled":              "one row: that the groups backfill ran, and when; no tenant or personal data",
	"access_archived_grants_cleared": "one row: that archived agents' grants were cleared, and when; no tenant or personal data",
	"mandate_accounting_cutover":     "global accounting version and activation date; no tenant or personal data",
	"billing_processed_events":       "Stripe webhook event ids and App Store notification ids, for idempotent processing",
	"oauth_clients":                  "registered OAuth clients (an app's name and redirect addresses), not an account's",
	"oauth_requests":                 "pending sign-in requests, expire in 10 minutes; no account is known until consent",
	"signed_requests":                "sha256 replay ids of a phone's signed setup calls, pruned 10 minutes after use; no tenant column, nothing readable",
	"task_pack_takebacks":            "store payment ids refunded or disputed before their pack was recorded; no tenant column, removed when the pack is recorded or after 30 days",
	"credit_pack_share_takebacks":    "store payment ids partly refunded before their pack of credits was recorded, with the amounts; no tenant column, removed when the pack is recorded or after 30 days",
	"schemas_applied":                "the hash of each store's schema last applied at boot (pgschema); no tenant or personal data",
	"switches":                       "the kill switches, platform-wide (switches); an operator's subject on the last change, no tenant data",
	"pairing_refusals":               "sha256 of a pairing QR's nonce, the refused computer key's sha256 and a refusal code, kept until the QR's exp (at most 5 minutes) and swept a day later; no tenant column, no person, no key",
	"proof_runs":                     "integration proofs' run summaries, of KIFF's own test tenants only (the ingest refuses any other), with no person and no secret; swept after 60 days (proofs)",
	"proof_overrides":                "operators' holds and releases of an app's writes; no tenant column, no customer's data; swept after 60 days (proofs)",
	"signin_counts":                  "code sign-in's rate limits: counts per keyed hash of an address, an IP address or a person, no tenant column, nothing readable; swept after a day (codesignin)",
}

// cloudMetaRetained are kept, with the reason.
var cloudMetaRetained = map[string]string{
	"billing_customers":    "billing: the Stripe customer link, for invoices and disputes",
	"task_packs":           "billing: the packs bought, by store transaction, for refunds and disputes",
	"credit_packs":         "billing: the packs of credits bought, by store transaction, for refunds and disputes",
	"apple_accounts":       "billing: the token Apple's transactions name the account by, for refunds and disputes",
	"apple_test_grants":    "billing: App Review's sandbox test grant, once per account and subscription, so none is granted twice",
	"google_purchases":     "billing: the Google Play purchases applied, by purchase token, for refunds and disputes",
	"billing_usage_events": "billing: operation ids and outcomes reported to Stripe",
	"billing_discounts":    "billing: the rates set in /ops that the account's invoices were discounted at, for invoices and disputes",
	"tenant_usage":         "billing: hourly counts",
	"operator_audit":       "security: what operators did",
	"membership_audit":     "security: who changed who could do what on the account",
	"tenants":              "audit: reduced to id, slug, status, dates and the deletion stamps",
}

// eraseCloudMeta applies these lists to the tenant's rows, in one
// transaction. Tables that do not exist (a database where a feature's
// schema was never applied) are skipped. Idempotent.
func (p *Provisioner) eraseCloudMeta(ctx context.Context, tenantID string) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("erase cloud_meta: %w", err)
	}
	defer tx.Rollback(ctx)

	exists := func(table string) (bool, error) {
		var ok bool
		err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, MetaSchema+"."+table).Scan(&ok)
		return ok, err
	}
	ident := func(table string) string { return pgx.Identifier{MetaSchema, table}.Sanitize() }

	for table, via := range cloudMetaErasedThroughParent {
		ok, err := exists(table)
		if err != nil {
			return fmt.Errorf("erase cloud_meta: %w", err)
		}
		if !ok {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+ident(table)+` WHERE `+pgx.Identifier{via[0]}.Sanitize()+
			` IN (SELECT id FROM `+ident(via[1])+` WHERE tenant_id = $1)`, tenantID); err != nil {
			return fmt.Errorf("erase cloud_meta: %s: %w", table, err)
		}
	}

	var subjects []string
	for _, table := range cloudMetaErased {
		ok, err := exists(table)
		if err != nil {
			return fmt.Errorf("erase cloud_meta: %w", err)
		}
		if !ok {
			continue
		}
		if table == "subject_tenants" || table == "tenant_memberships" {
			rows, err := tx.Query(ctx, `DELETE FROM `+ident(table)+` WHERE tenant_id = $1 RETURNING subject`, tenantID)
			if err != nil {
				return fmt.Errorf("erase cloud_meta: %s: %w", table, err)
			}
			for rows.Next() {
				var s string
				if err := rows.Scan(&s); err != nil {
					rows.Close()
					return fmt.Errorf("erase cloud_meta: %s: %w", table, err)
				}
				subjects = append(subjects, s)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return fmt.Errorf("erase cloud_meta: %s: %w", table, err)
			}
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+ident(table)+` WHERE tenant_id = $1`, tenantID); err != nil {
			return fmt.Errorf("erase cloud_meta: %s: %w", table, err)
		}
	}

	// A person belongs to one account (subject_tenants is keyed by
	// subject), so the account's members are left with none and their
	// wallet links go. The NOT EXISTS guard keeps a wallet whose subject
	// has meanwhile been linked to another account.
	for _, table := range cloudMetaErasedBySubject {
		ok, err := exists(table)
		if err != nil {
			return fmt.Errorf("erase cloud_meta: %w", err)
		}
		if !ok || len(subjects) == 0 {
			continue
		}
		// With memberships a person can belong to other
		// accounts too; their wallet stays while any membership does.
		stillMember := ""
		if ok, err := exists("tenant_memberships"); err != nil {
			return fmt.Errorf("erase cloud_meta: %w", err)
		} else if ok {
			stillMember = ` AND NOT EXISTS (SELECT 1 FROM ` + ident("tenant_memberships") + ` tm WHERE tm.subject = ` +
				ident(table) + `.subject AND tm.status <> 'removed')`
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+ident(table)+` WHERE subject = ANY($1)
			AND NOT EXISTS (SELECT 1 FROM `+ident("subject_tenants")+` st WHERE st.subject = `+ident(table)+`.subject)`+stillMember,
			subjects); err != nil {
			return fmt.Errorf("erase cloud_meta: %s: %w", table, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("erase cloud_meta: %w", err)
	}
	return nil
}

// reduceTenantRow clears the retained tenant row down to what audit
// needs: the display name goes, and metadata keeps only the deletion
// stamps.
func (p *Provisioner) reduceTenantRow(ctx context.Context, tenantID string) error {
	_, err := p.pool.Exec(ctx, `UPDATE `+pgx.Identifier{MetaSchema, "tenants"}.Sanitize()+`
		SET display_name = '',
		    metadata = COALESCE((SELECT jsonb_object_agg(k, v) FROM jsonb_each(COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb)) AS e(k, v)
		                         WHERE k IN ($2, $3)), '{}'::jsonb)
		WHERE id = $1`, tenantID, MetadataKeyDeletedAt, MetadataKeyGraceWindowEnds)
	if err != nil {
		return fmt.Errorf("reduce tenant row: %w", err)
	}
	return nil
}

// eraseIdentities deletes the sign-in of each of the account's people
// that it leaves with no account: no other account's subject_tenants row
// and no live membership elsewhere, the same rule that removes their
// wallets. Without an IdentityEraser it does nothing.
func (p *Provisioner) eraseIdentities(ctx context.Context, tenantID string) error {
	if p.identities == nil {
		return nil
	}
	subjects, err := p.leftWithNoAccount(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("erase sign-ins: %w", err)
	}
	for _, s := range subjects {
		if err := p.identities.EraseIdentity(ctx, s); err != nil {
			return fmt.Errorf("erase sign-ins: %w", err)
		}
	}
	return nil
}

// leftWithNoAccount lists the account's people who belong to no other.
func (p *Provisioner) leftWithNoAccount(ctx context.Context, tenantID string) ([]string, error) {
	ident := func(table string) string { return pgx.Identifier{MetaSchema, table}.Sanitize() }
	has := map[string]bool{}
	for _, table := range []string{"subject_tenants", "tenant_memberships"} {
		var ok bool
		if err := p.pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, MetaSchema+"."+table).Scan(&ok); err != nil {
			return nil, err
		}
		has[table] = ok
	}
	var parts, elsewhere []string
	if has["subject_tenants"] {
		parts = append(parts, `SELECT subject FROM `+ident("subject_tenants")+` WHERE tenant_id = $1`)
		elsewhere = append(elsewhere, `NOT EXISTS (SELECT 1 FROM `+ident("subject_tenants")+` st WHERE st.subject = s.subject AND st.tenant_id <> $1)`)
	}
	if has["tenant_memberships"] {
		parts = append(parts, `SELECT subject FROM `+ident("tenant_memberships")+` WHERE tenant_id = $1`)
		elsewhere = append(elsewhere, `NOT EXISTS (SELECT 1 FROM `+ident("tenant_memberships")+` tm WHERE tm.subject = s.subject AND tm.tenant_id <> $1 AND tm.status <> 'removed')`)
	}
	if len(parts) == 0 {
		return nil, nil
	}
	rows, err := p.pool.Query(ctx, `SELECT DISTINCT s.subject FROM (`+strings.Join(parts, " UNION ")+`) s WHERE `+
		strings.Join(elsewhere, " AND ")+` ORDER BY s.subject`, tenantID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
