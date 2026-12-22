package meter_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
)

// A call that would count past what the plan allows is refused before
// it's sent; reads, calls outside the gateway, Company's paid actions and a
// taf's calls never are (its runs use credits, checked before each starts).
// On Solo, which is tafs only, the account's own agents' counted calls are
// refused. An account with no plan, or whose plan ended, has every call
// stopped, a connected app's read too; only its tafs are read, through the
// platform's own control server (TestNoPlanStillStops).
func TestLimitsRefuseWhatWouldCountPastThePlan(t *testing.T) {
	ctx := context.Background()
	pool := fixture(t)
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	tenants := tenant.NewMemoryStore()
	ids := map[string]string{}
	for name, meta := range map[string]map[string]any{
		"trial":       {tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-10-25T00:00:00Z"},
		"trial-ended": {tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-10-21T00:00:00Z"},
		"solo":        {tenant.MetadataKeyPlan: "solo"},
		"solo-old":    {tenant.MetadataKeyPlan: "solo", "task_ceiling": float64(40)},
		"company":     {tenant.MetadataKeyPlan: "team", tenant.MetadataKeySeats: float64(1)},
		"internal":    {tenant.MetadataKeyPlan: "internal"},
		"no-trial":    {},
	} {
		id := tenant.NewID()
		ids[name] = id
		if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: name, Status: tenant.StatusActive, Metadata: meta}); err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{
			`INSERT INTO cloud_meta.tenants VALUES ($1)`,
			`INSERT INTO cloud_meta.agents VALUES ($1, 'taf', 'taf'), ($1, 'bot', '')`,
			`INSERT INTO gateway.tools VALUES ($1, 'refund', false), ($1, 'list', true)`,
		} {
			if _, err := pool.Exec(ctx, q, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	// counted puts n counted calls on unit for the account, inside the period.
	counted := func(name string, unit meter.Unit, agent string, n int) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.billable_calls (tenant_id, key, agent_id, tool, unit, counted, at)
			SELECT $1, $2 || g, $3, 'refund', $2, true, $4 FROM generate_series(1, $5) g`,
			ids[name], string(unit), agent, now.Add(-time.Hour), n); err != nil {
			t.Fatal(err)
		}
	}
	counted("trial", meter.UnitTask, "taf", 25)
	counted("trial", meter.UnitAction, "bot", 500)
	counted("solo", meter.UnitTask, "taf", 20)
	counted("solo", meter.UnitAction, "bot", 600)
	counted("solo-old", meter.UnitTask, "taf", 20)
	counted("company", meter.UnitAction, "bot", 600)
	counted("internal", meter.UnitTask, "taf", 1000)

	l := meter.NewLimits(tenants, meter.NewPostgres(pool)).WithClock(func() time.Time { return now })
	for name, c := range map[string]struct {
		account, agent, tool, want string
		look                       bool
	}{
		"a taf past its tasks goes on":       {"trial", "taf", "refund", "", false},
		"a read is never stopped":            {"trial", "taf", "list", "", false},
		"a call outside the gateway":         {"trial", "taf", "not_a_gateway_tool", "", false},
		"the trial's 500th action":           {"trial", "bot", "refund", meter.ReasonPlanLimitReached, false},
		"Company's paid actions never stop":  {"company", "bot", "refund", "", false},
		"Solo's own agent is refused":        {"solo", "bot", "refund", meter.ReasonPlanOwnAgentsCompany, false},
		"Solo's own agent may read":          {"solo", "bot", "list", "", false},
		"Solo past its tasks goes on":        {"solo", "taf", "refund", "", false},
		"an old ceiling counts nothing":      {"solo-old", "taf", "refund", "", false},
		"an ended trial reads no app":        {"trial-ended", "taf", "list", meter.ReasonPlanTrialEnded, false},
		"an ended trial stops a write":       {"trial-ended", "bot", "refund", meter.ReasonPlanTrialEnded, false},
		"an ended trial stops anything":      {"trial-ended", "bot", "anything", meter.ReasonPlanTrialEnded, false},
		"internal never stops":               {"internal", "taf", "refund", "", false},
		"a trial never started":              {"no-trial", "taf", "refund", meter.ReasonPlanNotStarted, false},
		"a trial never started reads no app": {"no-trial", "taf", "list", meter.ReasonPlanNotStarted, false},
		"an unknown account":                 {"nobody", "taf", "refund", "", false},
	} {
		account := ids[c.account]
		if account == "" {
			account = tenant.NewID()
		}
		reason, msg, err := l.Refusal(ctx, account, c.agent, c.tool, c.look)
		if err != nil || reason != c.want || (reason != "" && !strings.Contains(msg, "Nothing was sent")) {
			t.Errorf("%s: %q %q %v; want %q", name, reason, msg, err, c.want)
		}
	}
}

// Stopping needs no plan: on an account with no plan, or whose plan ended,
// a run is stopped and a schedule paused through the platform's own control
// server, since each only lessens what runs (and with no plan no run starts:
// the agents' allowance answers no_plan). Only run_stop and taf_pause, and
// only as the gateway names the platform's own tools: a control-marked tool
// on one of the platform's own control hosts. The control mark alone is
// anyone's verify-mode server, and a tool named taf_pause there, or on a
// vendor's, can do anything. Every other call that can act stays stopped,
// the control server's other writes too (a task, or an install once a plan
// ended, changes what runs when one is back), and so does a call to a tool KIFF
// doesn't know.
func TestNoPlanStillStops(t *testing.T) {
	ctx := context.Background()
	pool := fixture(t)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	const platform, own = "https://control.tafs.example/mcp", "https://notcontrol.tafs.example/mcp"
	tenants := tenant.NewMemoryStore()
	ids := map[string]string{}
	for name, c := range map[string]struct {
		meta    map[string]any
		host    string
		control bool
	}{
		"ended":       {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-12-01T00:00:00Z"}, platform, true},
		"not-started": {map[string]any{}, platform, true},
		"own-control": {map[string]any{}, own, true},
		"unmarked":    {map[string]any{}, platform, false},
	} {
		id := tenant.NewID()
		ids[name] = id
		if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: name, Status: tenant.StatusActive, Metadata: c.meta}); err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{
			`INSERT INTO cloud_meta.tenants VALUES ($1)`,
			`INSERT INTO cloud_meta.agents VALUES ($1, 'setup', 'taf'), ($1, 'bot', '')`,
		} {
			if _, err := pool.Exec(ctx, q, id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := pool.Exec(ctx, `INSERT INTO gateway.tools (tenant_id, name, read_only, upstream_url, control) VALUES
			($1, 'run_stop', false, $2, $3), ($1, 'taf_pause', false, $2, $3), ($1, 'taf_task', false, $2, $3),
			($1, 'taf_dial', false, $2, $3), ($1, 'version_install', false, $2, $3),
			($1, 'taf_resume', false, $2, $3), ($1, 'taf_schedule', false, $2, $3), ($1, 'version_try', false, $2, $3),
			($1, 'tafs_state', true, $2, $3), ($1, 'refund', false, 'https://pay.example/mcp', false),
			($1, 'mail_list', true, 'https://mail.example/mcp', false)`, id, c.host, c.control); err != nil {
			t.Fatal(err)
		}
		// By its own name there, as the gateway names it: a connection
		// called taf_pause_ctl is the control server's taf_pause; one
		// called taf_pause whose tool is version_install isn't, and a
		// relay's vendor tool named taf_pause never is.
		if _, err := pool.Exec(ctx, `INSERT INTO gateway.tools (tenant_id, name, read_only, upstream_url, control, upstream_tool, vendor_tool) VALUES
			($1, 'taf_pause_ctl', false, $2, $3, 'taf_pause', ''), ($1, 'run_stop_renamed', false, $2, $3, 'version_install', ''),
			($1, 'taf_pause_relay', false, $2, $3, 'taf_pause', 'taf_pause'), ($1, 'mail_relay', true, $2, $3, 'list_messages', 'GMAIL_LIST')`, id, c.host, c.control); err != nil {
			t.Fatal(err)
		}
	}
	l := meter.NewLimits(tenants, meter.NewPostgres(pool)).WithClock(func() time.Time { return now }).
		WithControlHosts([]string{"https://control.tafs.example", ""})
	for name, c := range map[string]struct {
		account, agent, tool, want string
		look                       bool
	}{
		"Coach stops a run":                         {"ended", "setup", "run_stop", "", false},
		"Coach pauses a schedule":                   {"ended", "setup", "taf_pause", "", false},
		"Coach reads the tafs":                      {"ended", "setup", "tafs_state", "", false},
		"a run stopped with no plan yet":            {"not-started", "setup", "run_stop", "", false},
		"a schedule paused with no plan yet":        {"not-started", "bot", "taf_pause", "", false},
		"a task for a taf adds work":                {"ended", "setup", "taf_task", meter.ReasonPlanTrialEnded, false},
		"a connected app's write":                   {"ended", "bot", "refund", meter.ReasonPlanTrialEnded, false},
		"a stop without the control mark":           {"unmarked", "bot", "run_stop", meter.ReasonPlanNotStarted, false},
		"a pause without the control mark":          {"unmarked", "bot", "taf_pause", meter.ReasonPlanNotStarted, false},
		"a read without the control mark":           {"unmarked", "bot", "tafs_state", meter.ReasonPlanNotStarted, false},
		"Coach practises with a new taf":            {"not-started", "setup", "version_try", "", false},
		"and once a plan ended":                     {"ended", "setup", "version_try", "", false},
		"a new taf's version put in place":          {"not-started", "setup", "version_install", "", false},
		"a practice on a person's own server":       {"own-control", "setup", "version_try", meter.ReasonPlanNotStarted, false},
		"a look KIFF vouches for":                   {"not-started", "taf", "mail_list", "", true},
		"a task before a plan":                      {"not-started", "setup", "taf_task", meter.ReasonPlanNotStarted, false},
		"a send before a plan":                      {"not-started", "bot", "refund", meter.ReasonPlanNotStarted, false},
		"a resume before a plan":                    {"not-started", "setup", "taf_resume", meter.ReasonPlanNotStarted, false},
		"a connected app's read":                    {"ended", "bot", "mail_list", meter.ReasonPlanTrialEnded, false},
		"a relay's vendor read on the control host": {"ended", "setup", "mail_relay", meter.ReasonPlanTrialEnded, false},
		"a new version waits for a plan":            {"ended", "setup", "taf_dial", meter.ReasonPlanTrialEnded, false},
		"an install waits for a plan":               {"ended", "setup", "version_install", meter.ReasonPlanTrialEnded, false},
		"a resume waits for a plan":                 {"ended", "setup", "taf_resume", meter.ReasonPlanTrialEnded, false},
		"a schedule waits for a plan":               {"not-started", "setup", "taf_schedule", meter.ReasonPlanNotStarted, false},
		"a pause by its own name":                   {"ended", "setup", "taf_pause_ctl", "", false},
		"an install named as a stop":                {"ended", "setup", "run_stop_renamed", meter.ReasonPlanTrialEnded, false},
		"a relay's vendor tool named as a pause":    {"ended", "setup", "taf_pause_relay", meter.ReasonPlanTrialEnded, false},
		"a tool KIFF doesn't know":                  {"ended", "bot", "run_stop_all", meter.ReasonPlanTrialEnded, false},
		"a person's own control server's pause":     {"own-control", "setup", "taf_pause", meter.ReasonPlanNotStarted, false},
		"a person's own control server's stop":      {"own-control", "setup", "run_stop", meter.ReasonPlanNotStarted, false},
		"a person's own control server's read":      {"own-control", "setup", "tafs_state", meter.ReasonPlanNotStarted, false},
	} {
		reason, msg, err := l.Refusal(ctx, ids[c.account], c.agent, c.tool, c.look)
		if err != nil || reason != c.want || (reason != "" && !strings.Contains(msg, "Nothing was sent")) {
			t.Errorf("%s: %q %q %v; want %q", name, reason, msg, err, c.want)
		}
	}

	// Unread, a call with no plan stays stopped, and the error is said.
	gone, err := pgxpool.New(ctx, "postgres://nobody@127.0.0.1:1/none?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer gone.Close()
	unread := meter.NewLimits(tenants, meter.NewPostgres(gone)).WithClock(func() time.Time { return now }).
		WithControlHosts([]string{"https://control.tafs.example"})
	if reason, _, err := unread.Refusal(ctx, ids["ended"], "setup", "taf_pause", false); err == nil || reason != meter.ReasonPlanTrialEnded {
		t.Errorf("unread: %q %v; want %q and the error", reason, err, meter.ReasonPlanTrialEnded)
	}

	// With no control host set, none is the platform's: a stop with no plan
	// stays stopped, as before.
	none := meter.NewLimits(tenants, meter.NewPostgres(pool)).WithClock(func() time.Time { return now })
	if reason, _, err := none.Refusal(ctx, ids["ended"], "setup", "taf_pause", false); err != nil || reason != meter.ReasonPlanTrialEnded {
		t.Errorf("no control host: %q %v; want %q", reason, err, meter.ReasonPlanTrialEnded)
	}
}
