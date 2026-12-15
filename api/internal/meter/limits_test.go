package meter_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
)

// A call that would count past what the plan allows is refused before
// it's sent; reads, calls outside the gateway, Company's paid actions and a
// taf's calls never are (its runs use credits, checked before each starts).
// On Solo, which is tafs only, the account's own agents' counted calls are
// refused. An account with no plan, or whose plan ended, has every call
// that can act stopped; its reads go on (TestNoPlanStillStops).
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
	}{
		"a taf past its tasks goes on":      {"trial", "taf", "refund", ""},
		"a read is never stopped":           {"trial", "taf", "list", ""},
		"a call outside the gateway":        {"trial", "taf", "not_a_gateway_tool", ""},
		"the trial's 500th action":          {"trial", "bot", "refund", meter.ReasonPlanLimitReached},
		"Company's paid actions never stop": {"company", "bot", "refund", ""},
		"Solo's own agent is refused":       {"solo", "bot", "refund", meter.ReasonPlanOwnAgentsCompany},
		"Solo's own agent may read":         {"solo", "bot", "list", ""},
		"Solo past its tasks goes on":       {"solo", "taf", "refund", ""},
		"an old ceiling counts nothing":     {"solo-old", "taf", "refund", ""},
		"an ended trial still reads":        {"trial-ended", "taf", "list", ""},
		"an ended trial stops a write":      {"trial-ended", "bot", "refund", meter.ReasonPlanTrialEnded},
		"an ended trial stops anything":     {"trial-ended", "bot", "anything", meter.ReasonPlanTrialEnded},
		"internal never stops":              {"internal", "taf", "refund", ""},
		"a trial never started":             {"no-trial", "taf", "refund", meter.ReasonPlanNotStarted},
		"a trial never started still reads": {"no-trial", "taf", "list", ""},
		"an unknown account":                {"nobody", "taf", "refund", ""},
	} {
		account := ids[c.account]
		if account == "" {
			account = tenant.NewID()
		}
		reason, msg, err := l.Refusal(ctx, account, c.agent, c.tool)
		if err != nil || reason != c.want || (reason != "" && !strings.Contains(msg, "Nothing was sent")) {
			t.Errorf("%s: %q %q %v; want %q", name, reason, msg, err, c.want)
		}
	}
}

// Stopping needs no plan: on an account with no plan, or whose plan ended,
// a run is stopped and a schedule paused through the platform's own control
// server, since each only lessens what runs (and with no plan no run starts:
// the agents' allowance answers no_plan). Only run_stop and taf_pause, only
// on a control-marked tool on one of the platform's own control hosts: the
// control mark alone is anyone's verify-mode server, and its taf_pause can
// do anything. Every other call that can act stays stopped, the control
// server's other writes too (a task for a taf adds work), and so does a
// call to a tool KIFF doesn't know.
func TestNoPlanStillStops(t *testing.T) {
	ctx := context.Background()
	pool := fixture(t)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	const platform, own = "https://control.tafs.example/mcp", "https://mine.example/mcp"
	tenants := tenant.NewMemoryStore()
	ids := map[string]string{}
	for name, c := range map[string]struct {
		meta map[string]any
		host string
	}{
		"ended":       {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-12-01T00:00:00Z"}, platform},
		"not-started": {map[string]any{}, platform},
		"own-control": {map[string]any{}, own},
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
			($1, 'run_stop', false, $2, true), ($1, 'taf_pause', false, $2, true), ($1, 'taf_task', false, $2, true),
			($1, 'tafs_state', true, $2, true), ($1, 'refund', false, 'https://pay.example/mcp', false),
			($1, 'stop_payment', false, $2, false)`, id, c.host); err != nil {
			t.Fatal(err)
		}
	}
	l := meter.NewLimits(tenants, meter.NewPostgres(pool)).WithClock(func() time.Time { return now }).
		WithControlHosts([]string{"https://control.tafs.example", ""})
	for name, c := range map[string]struct {
		account, agent, tool, want string
	}{
		"Coach stops a run":                         {"ended", "setup", "run_stop", ""},
		"Coach pauses a schedule":                   {"ended", "setup", "taf_pause", ""},
		"Coach reads the tafs":                      {"ended", "setup", "tafs_state", ""},
		"a run stopped with no plan yet":            {"not-started", "setup", "run_stop", ""},
		"a schedule paused with no plan yet":        {"not-started", "bot", "taf_pause", ""},
		"a task for a taf adds work":                {"ended", "setup", "taf_task", meter.ReasonPlanTrialEnded},
		"a connected app's write":                   {"ended", "bot", "refund", meter.ReasonPlanTrialEnded},
		"no control mark on the platform's host":    {"ended", "bot", "stop_payment", meter.ReasonPlanTrialEnded},
		"a tool KIFF doesn't know":                  {"ended", "bot", "run_stop_all", meter.ReasonPlanTrialEnded},
		"a person's own control server's pause":     {"own-control", "setup", "taf_pause", meter.ReasonPlanNotStarted},
		"a person's own control server's stop":      {"own-control", "setup", "run_stop", meter.ReasonPlanNotStarted},
		"a person's own control server still reads": {"own-control", "setup", "tafs_state", ""},
	} {
		reason, msg, err := l.Refusal(ctx, ids[c.account], c.agent, c.tool)
		if err != nil || reason != c.want || (reason != "" && !strings.Contains(msg, "Nothing was sent")) {
			t.Errorf("%s: %q %q %v; want %q", name, reason, msg, err, c.want)
		}
	}

	// With no control host set, none is the platform's: a stop with no plan
	// stays stopped, as before.
	none := meter.NewLimits(tenants, meter.NewPostgres(pool)).WithClock(func() time.Time { return now })
	if reason, _, err := none.Refusal(ctx, ids["ended"], "setup", "taf_pause"); err != nil || reason != meter.ReasonPlanTrialEnded {
		t.Errorf("no control host: %q %v; want %q", reason, err, meter.ReasonPlanTrialEnded)
	}
}
