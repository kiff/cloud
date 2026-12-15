package tenant_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/payreports"
	"github.com/kiff/cloud/api/internal/receipt"
	"github.com/kiff/cloud/api/internal/tenant"
)

// A prune deletes what a test account finished with before the cutoff and
// keeps the account going: its live key and live Card with what that Card
// has drawn, its newer records, any operation with recent activity or an
// open approval, and every other account's rows.
func TestPruneKeepsTheAccountGoing(t *testing.T) {
	pool := requirePostgres(t)
	truncateTenants(t, pool)
	dropTenantSchemas(t, pool)
	ctx := context.Background()
	defer func() { dropTenantSchemas(t, pool); truncateTenants(t, pool) }()
	for name, apply := range map[string]func(context.Context, *pgxpool.Pool) error{
		"keys": auth.ApplyAPIKeysSchema, "subjects": tenant.ApplySubjectTenantsSchema,
		"mandate": mandate.ApplySchema, "receipt": receipt.ApplySchema, "controls": domain.ApplyTenantControlsSchema,
		"payment reports": payreports.ApplySchema, "meter": meter.ApplySchema,
	} {
		if err := apply(ctx, pool); err != nil {
			t.Fatalf("apply %s: %v", name, err)
		}
	}
	// The run ledger's table, as the meter makes it, for the columns this
	// test writes; the meter's own schema is a superset.
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS cloud_meta.billable_runs (
		tenant_id TEXT NOT NULL, run_id TEXT NOT NULL, agent_id TEXT NOT NULL, started_at TIMESTAMPTZ NOT NULL,
		ended_at TIMESTAMPTZ NOT NULL, cost_micro_usd BIGINT NOT NULL, counted BOOLEAN NOT NULL, settled_at TIMESTAMPTZ NULL,
		PRIMARY KEY (tenant_id, run_id))`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE cloud_meta.billable_runs ADD COLUMN IF NOT EXISTS settled_at TIMESTAMPTZ NULL`); err != nil {
		t.Fatal(err)
	}
	store := tenant.NewPostgresStore(pool)
	prov := tenant.NewProvisioner(pool, store)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	now := time.Now()
	old, recent := now.Add(-72*time.Hour), now.Add(-time.Hour)
	a, b := sampleTenant("prune-a"), sampleTenant("prune-b")
	for _, tt := range []tenant.Tenant{a, b} {
		if err := store.Create(ctx, tt); err != nil {
			t.Fatal(err)
		}
		if err := prov.Provision(ctx, tt.ID); err != nil {
			t.Fatal(err)
		}
		id, schema := tt.ID, tenant.SchemaNameFor(tt.ID)
		exec(`INSERT INTO cloud_meta.subject_tenants (subject, tenant_id) VALUES ($1 || '-owner', $1)`, id)
		exec(`INSERT INTO cloud_meta.mandates (id, tenant_id, subject, revoked_at) VALUES ($1 || '-ended', $1, 'agent-a', $2)`, id, old)
		exec(`INSERT INTO cloud_meta.mandates (id, tenant_id, subject) VALUES ($1 || '-live', $1, 'agent-a')`, id)
		exec(`INSERT INTO cloud_meta.mandate_draws (tenant_id, mandate_id, proposal_id, quantity_key, amount, drawn_at) VALUES
			($1, $1 || '-ended', 'p-ended', 'count', 1, $2), ($1, $1 || '-live', 'p-live', 'count', 1, $2)`, id, old)
		// Cards issued before the cutoff: one idle since, one that drew recently.
		exec(`INSERT INTO cloud_meta.mandates (id, tenant_id, subject, issued_at) VALUES ($1 || '-idle', $1, 'agent-a', $2), ($1 || '-busy', $1, 'agent-a', $2)`, id, old)
		exec(`INSERT INTO cloud_meta.mandate_draws (tenant_id, mandate_id, proposal_id, quantity_key, amount, drawn_at) VALUES ($1, $1 || '-busy', 'p-busy', 'count', 1, $2)`, id, recent)
		// Control versions: v1 replaced by v2 before the cutoff; v2 replaced by
		// v3 after it; v3 active.
		exec(`INSERT INTO cloud_meta.tenant_controls (id, tenant_id, domain, entity, actions, environment, version, activated_at, status) VALUES
			($1 || '-v1', $1, 'd', 'E', '["A"]', 'prod', 1, $2, 'superseded'),
			($1 || '-v2', $1, 'd', 'E', '["A"]', 'prod', 2, $2::timestamptz + interval '1 minute', 'superseded'),
			($1 || '-v3', $1, 'd', 'E', '["A"]', 'prod', 3, $3, 'active')`, id, old, recent)
		exec(`INSERT INTO cloud_meta.api_keys (id, tenant_id, subject, key_hash, revoked_at) VALUES ($1 || '-revoked', $1, 'k', $1 || '-h1', $2)`, id, old)
		exec(`INSERT INTO cloud_meta.api_keys (id, tenant_id, subject, key_hash, created_at) VALUES ($1 || '-live', $1, 'k', $1 || '-h2', $2)`, id, old)
		// Voice and browser holds made before the cutoff: one settled, one
		// still open, whose held credits a running session still needs.
		exec(`INSERT INTO cloud_meta.voice_holds (id, tenant_id, taf, agent_id, subject, session_id, key_hash, period_start, period_end,
			made_at, max_seconds, included_seconds, held_credits, settled_at)
			VALUES ($1 || '-voice-settled', $1, 't', 'a', 's', $1 || '-vs1', decode(md5($1 || 'v1'), 'hex'), $2, $2, $2, 60, 0, 1, $2),
			       ($1 || '-voice-open', $1, 't', 'a', 's', $1 || '-vs2', decode(md5($1 || 'v2'), 'hex'), $2, $2, $2, 60, 0, 1, NULL)`, id, old)
		exec(`INSERT INTO cloud_meta.browser_holds (id, tenant_id, session_id, key_hash, period_start, period_end, made_at,
			bound_seconds, held_credits, settled_at)
			VALUES ($1 || '-browser-settled', $1, $1 || '-bs1', decode(md5($1 || 'b1'), 'hex'), $2, $2, $2, 60, 1, $2),
			       ($1 || '-browser-open', $1, $1 || '-bs2', decode(md5($1 || 'b2'), 'hex'), $2, $2, $2, 60, 1, NULL)`, id, old)
		// Runs ended before the cutoff: one still owed (counted, not
		// settled), one settled, one free.
		exec(`INSERT INTO cloud_meta.billable_runs (tenant_id, run_id, agent_id, started_at, ended_at, cost_micro_usd, counted, settled_at)
			VALUES ($1, 'run-owed', 'agent-a', $2, $2, 1, TRUE, NULL), ($1, 'run-settled', 'agent-a', $2, $2, 1, TRUE, $2),
			       ($1, 'run-free', 'agent-a', $2, $2, 1, FALSE, NULL)`, id, old)
		for trace, at := range map[string]time.Time{"tr-old": old, "tr-new": recent, "tr-reported": old} {
			exec(`INSERT INTO cloud_meta.receipts (tenant_id, trace_id, schema_version, entity_id, entity_type, action_name, issued_at, causal_chain_hash, body, created_at)
				VALUES ($1, $2, '1', 'e', 'Order', 'REFUND', $3, 'h', '{}', $3)`, id, trace, at)
		}
		// An old payment its owner reported: its receipt stays.
		exec(`INSERT INTO cloud_meta.payment_reports (tenant_id, trace_id, proposal_id, agent_id, reported_at)
			VALUES ($1, 'tr-reported', 'p-reported', 'agent-a', $2)`, id, old)
		// In the account's schema: op-old is done; op-mixed has a recent
		// decision; op-waiting has an approval still pending.
		for _, row := range []struct {
			entity string
			at     time.Time
		}{{"op-old", old}, {"op-mixed", old}, {"op-waiting", old}} {
			exec(`INSERT INTO `+schema+`.kiff_events (id, type, entity_id, entity_type, source, actor_id, occurred_at, inserted_at)
				VALUES ($1 || '-evt', 'TOOL_CALL_REQUESTED', $1, 'ToolCall', 'gateway', 'agent-a', $2, $2)`, row.entity, row.at)
			exec(`INSERT INTO `+schema+`.kiff_audit (id, kind, entity_id, entity_type, created_at, inserted_at)
				VALUES ($1 || '-aud', 'proposal_decision', $1, 'ToolCall', $2, $2)`, row.entity, row.at)
		}
		exec(`INSERT INTO `+schema+`.kiff_decisions (id, entity_id, entity_type, kind, actor_id, created_at, inserted_at)
			VALUES ('op-mixed-dec', 'op-mixed', 'ToolCall', 'allow', 'agent-a', $1, $1)`, recent)
		exec(`INSERT INTO `+schema+`.kiff_approvals (id, entity_id, entity_type, action_name, requested_by, status, created_at, inserted_at)
			VALUES ('op-waiting-apr', 'op-waiting', 'ToolCall', 'refund', 'agent-a', 'pending', $1, $1)`, old)
	}

	// Only an account the operators label "eval" has its idle Cards retired.
	exec(`UPDATE cloud_meta.tenants SET metadata = COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb) || '{"ops_label":"eval"}' WHERE id = $1`, a.ID)

	if _, err := prov.Prune(ctx, a.ID, time.Hour, now, false); err == nil {
		t.Fatal("pruned with a cutoff younger than a day")
	}
	dry, err := prov.Prune(ctx, a.ID, 48*time.Hour, now, true)
	if err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM cloud_meta.receipts WHERE tenant_id = $1`, a.ID); n != 3 || dry.Total() == 0 {
		t.Fatalf("a dry run: %d receipts left, counted %v", n, dry)
	}
	got, err := prov.Prune(ctx, a.ID, 48*time.Hour, now, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total() != dry.Total() {
		t.Errorf("pruned %v, the dry run counted %v", got, dry)
	}

	schemaA, schemaB := tenant.SchemaNameFor(a.ID), tenant.SchemaNameFor(b.ID)
	for _, c := range []struct {
		name string
		q    string
		want int
	}{
		{"the ended Card", `SELECT count(*) FROM cloud_meta.mandates WHERE id = $1 || '-ended'`, 0},
		{"the ended Card's draw", `SELECT count(*) FROM cloud_meta.mandate_draws WHERE mandate_id = $1 || '-ended'`, 0},
		{"the live Card", `SELECT count(*) FROM cloud_meta.mandates WHERE id = $1 || '-live'`, 1},
		{"the live Card's old draw", `SELECT count(*) FROM cloud_meta.mandate_draws WHERE mandate_id = $1 || '-live'`, 1},
		{"the idle old Card, retired", `SELECT count(*) FROM cloud_meta.mandates WHERE id = $1 || '-idle' AND archived_at IS NOT NULL`, 1},
		{"the old Card that drew recently, still live", `SELECT count(*) FROM cloud_meta.mandates WHERE id = $1 || '-busy' AND archived_at IS NULL`, 1},
		{"the live Card issued recently, still live", `SELECT count(*) FROM cloud_meta.mandates WHERE id = $1 || '-live' AND archived_at IS NULL`, 1},
		{"the version replaced before the cutoff", `SELECT count(*) FROM cloud_meta.tenant_controls WHERE id = $1 || '-v1'`, 0},
		{"the version replaced after it, and the active one", `SELECT count(*) FROM cloud_meta.tenant_controls WHERE id IN ($1 || '-v2', $1 || '-v3')`, 2},
		{"the revoked key", `SELECT count(*) FROM cloud_meta.api_keys WHERE id = $1 || '-revoked'`, 0},
		{"the live key", `SELECT count(*) FROM cloud_meta.api_keys WHERE id = $1 || '-live'`, 1},
		{"the old receipt", `SELECT count(*) FROM cloud_meta.receipts WHERE tenant_id = $1 AND trace_id = 'tr-old'`, 0},
		{"the new receipt", `SELECT count(*) FROM cloud_meta.receipts WHERE tenant_id = $1 AND trace_id = 'tr-new'`, 1},
		{"the old receipt of a reported payment", `SELECT count(*) FROM cloud_meta.receipts WHERE tenant_id = $1 AND trace_id = 'tr-reported'`, 1},
		{"its report", `SELECT count(*) FROM cloud_meta.payment_reports WHERE tenant_id = $1`, 1},
		{"the owner", `SELECT count(*) FROM cloud_meta.subject_tenants WHERE tenant_id = $1`, 1},
		{"an old voice hold still open", `SELECT count(*) FROM cloud_meta.voice_holds WHERE id = $1 || '-voice-open'`, 1},
		{"an old settled voice hold", `SELECT count(*) FROM cloud_meta.voice_holds WHERE id = $1 || '-voice-settled'`, 0},
		{"an old browser hold still open", `SELECT count(*) FROM cloud_meta.browser_holds WHERE id = $1 || '-browser-open'`, 1},
		{"an old settled browser hold", `SELECT count(*) FROM cloud_meta.browser_holds WHERE id = $1 || '-browser-settled'`, 0},
		{"a run still owed", `SELECT count(*) FROM cloud_meta.billable_runs WHERE tenant_id = $1 AND run_id = 'run-owed'`, 1},
		{"the settled and free runs", `SELECT count(*) FROM cloud_meta.billable_runs WHERE tenant_id = $1 AND run_id <> 'run-owed'`, 0},
		{"the done operation", `SELECT count(*) FROM ` + schemaA + `.kiff_events WHERE entity_id = 'op-old' AND $1 <> ''`, 0},
		{"the done operation's Record", `SELECT count(*) FROM ` + schemaA + `.kiff_audit WHERE entity_id = 'op-old' AND $1 <> ''`, 0},
		{"an operation with recent activity", `SELECT count(*) FROM ` + schemaA + `.kiff_events WHERE entity_id = 'op-mixed' AND $1 <> ''`, 1},
		{"an operation waiting for an answer", `SELECT count(*) FROM ` + schemaA + `.kiff_audit WHERE entity_id = 'op-waiting' AND $1 <> ''`, 1},
	} {
		if n := count(c.q, a.ID); n != c.want {
			t.Errorf("%s: %d row(s), want %d", c.name, n, c.want)
		}
	}
	// The other account is untouched.
	if n := count(`SELECT count(*) FROM cloud_meta.receipts WHERE tenant_id = $1`, b.ID); n != 3 {
		t.Errorf("the other account lost receipts: %d left", n)
	}
	if n := count(`SELECT count(*) FROM ` + schemaB + `.kiff_events`); n != 3 {
		t.Errorf("the other account lost events: %d left", n)
	}
	if n := count(`SELECT count(*) FROM cloud_meta.mandates WHERE tenant_id = $1 AND archived_at IS NULL`, b.ID); n != 4 {
		t.Errorf("the other account lost or retired Cards: %d left live", n)
	}
	if n := count(`SELECT count(*) FROM cloud_meta.tenant_controls WHERE tenant_id = $1`, b.ID); n != 3 {
		t.Errorf("the other account lost control versions: %d left", n)
	}
	// A listed account without the label is pruned, but keeps its idle Card.
	if _, err := prov.Prune(ctx, b.ID, 48*time.Hour, now, false); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM cloud_meta.mandates WHERE id = $1 || '-idle' AND archived_at IS NULL`, b.ID); n != 1 {
		t.Errorf("an account not labelled eval had its idle Card retired: %d live", n)
	}
	if n := count(`SELECT count(*) FROM cloud_meta.mandates WHERE id = $1 || '-ended'`, b.ID); n != 0 {
		t.Errorf("an account not labelled eval kept its ended Card: %d", n)
	}
	if n := count(`SELECT count(*) FROM cloud_meta.tenant_controls WHERE id = $1 || '-v1'`, b.ID); n != 0 {
		t.Errorf("an account not labelled eval kept a replaced version: %d", n)
	}
	if st, err := store.Get(ctx, a.ID); err != nil || st.Status != tenant.StatusActive {
		t.Errorf("the account after a prune: %+v %v", st, err)
	}
}
