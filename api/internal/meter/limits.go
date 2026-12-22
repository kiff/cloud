package meter

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kiff/cloud/api/internal/tenant"
)

// Why the meters refuse a call, as decide's reasons name them.
const (
	// ReasonPlanLimitReached: one of the account's own agents' calls
	// would count past the trial's actions.
	ReasonPlanLimitReached = "plan_limit_reached"
	// ReasonPlanTrialEnded: the account's plan ended and no plan followed
	// it.
	ReasonPlanTrialEnded = "plan_trial_ended"
	// ReasonPlanNotStarted: the account has no plan yet. There is no free
	// tier and no trial.
	ReasonPlanNotStarted = "plan_not_started"
	// ReasonPlanOwnAgentsCompany: a Solo account's own agent (not a taf)
	// made a call that would count. Solo is tafs only; KIFF actions for
	// one's own agents are on Company.
	ReasonPlanOwnAgentsCompany = "plan_own_agents_company"
)

// Limits refuses a call that would count past what the plan allows, before
// anything is sent. Only a call that can count is ever refused for a meter:
// a call to a connected tool that isn't read-only. Reads are free and never
// stop, and paid KIFF actions never stop. On Solo, which is tafs only, a
// call of the account's own agents that would count is refused. A taf's calls never stop for a
// meter: what its runs use is credits, which the balance checks before each
// run starts (GET /v1/me/credits/allowance). An account with no plan, or
// whose plan ended, has every call stopped, a connected app's read too,
// but for what a person may do before they pay (mayWithoutPlan): read their
// tafs, stop a run or pause a schedule, and practise with a taf that waits for
// their Start.
type Limits struct {
	tenants tenant.Store
	m       *Postgres
	now     func() time.Time
	// controlHosts are the platform's own control servers' URLs
	// (KIFF_CONTROL_HOSTS).
	controlHosts []string
}

// NewLimits checks calls against the plans in tenants and the counts in m.
func NewLimits(tenants tenant.Store, m *Postgres) *Limits {
	return &Limits{tenants: tenants, m: m, now: time.Now}
}

// WithClock sets the clock, for tests.
func (l *Limits) WithClock(now func() time.Time) *Limits {
	l.now = now
	return l
}

// WithControlHosts sets the platform's own control servers' URLs
// (KIFF_CONTROL_HOSTS, as the gateway has them; blank entries name none).
func (l *Limits) WithControlHosts(urls []string) *Limits {
	l.controlHosts = nil
	for _, u := range urls {
		if u = strings.TrimSpace(u); u != "" {
			l.controlHosts = append(l.controlHosts, u)
		}
	}
	return l
}

// beforeAPlan are the platform's own control tools a call may use with no plan,
// by their exact names (the gateway's controlWrites), and whether also once a
// plan ended, not only before the first. KIFF holds each for the owner as before:
// this only says the plan doesn't stop it. With mayWithoutPlan it's the whole
// list: anything not on it waits for a plan (a task, a resume, a schedule, any
// send).
var beforeAPlan = map[string]bool{
	// It only stops a run, and withdraws what it held.
	"run_stop": true,
	// It only pauses a schedule. Its resume starts nothing with no plan, since
	// the agents' allowance answers no_plan before any run.
	"taf_pause": true,
	// It starts a practice run, which the taf's own allowance lets through only
	// while the taf waits for its Start, inside the one free sum, and which
	// sends nothing.
	"version_try": true,
	// Its person says yes to each, and the taf still waits for their Start. Once
	// a plan ended the account may have tafs at work, and it would change what
	// they run when a plan is back, so then it waits.
	"version_install": false,
}

// Refusal is why tenantID's agent may not make this call now, with the
// message the agent reads; "" when it may. look says the call is one KIFF lets
// somebody see before they pay (handlers freeLook). A call is counted within a
// minute of ending, so a burst can pass a limit by the calls still in
// flight. On an error it allows, and returns the error to log: a meter
// that can't be read must not stop an otherwise valid decision. The one
// exception is an account with no plan: its call stays stopped when its
// tool can't be read, with the error.
func (l *Limits) Refusal(ctx context.Context, tenantID, agentID, tool string, look bool) (reason, message string, err error) {
	t, err := l.tenants.Get(ctx, tenantID)
	if err != nil {
		if errors.Is(err, tenant.ErrNotFound) {
			return "", "", nil
		}
		return "", "", err
	}
	plan := tenant.PlanFor(t)
	switch plan.Canonical {
	case tenant.PlanInternal, tenant.PlanCompany:
		return "", "", nil
	}
	now := l.now().UTC()
	if plan.Canonical == tenant.PlanTrial {
		switch tenant.TrialStatusAt(t, now) {
		case tenant.TrialNotStarted, tenant.TrialEnded:
			// Unread, the call stays stopped, as every call was before:
			// the error is returned to log beside the refusal.
			may, err := l.mayWithoutPlan(ctx, tenantID, tool, look, tenant.TrialStatusAt(t, now) == tenant.TrialEnded)
			if may && err == nil {
				return "", "", nil
			}
			if tenant.TrialStatusAt(t, now) == tenant.TrialNotStarted {
				return ReasonPlanNotStarted, "This account has no plan yet, so KIFF refuses its calls until one is chosen. Nothing was sent. Don't retry: stop and tell the owner.", err
			}
			return ReasonPlanTrialEnded, "This account's plan ended, so KIFF refuses its calls until a plan is chosen. Nothing was sent. Don't retry: stop and tell the owner.", err
		}
	}
	taf, counts, err := l.m.wouldCount(ctx, tenantID, agentID, tool)
	if err != nil || !counts || taf {
		return "", "", err
	}
	if plan.Canonical == tenant.PlanSolo {
		return ReasonPlanOwnAgentsCompany, "Your own agents are on the Company plan. Nothing was sent. Don't retry: tell the owner.", nil
	}
	from, _ := tenant.Period(t, now)
	switch {
	case plan.Capped && plan.IncludedActions > 0:
		n, err := l.m.Counted(ctx, tenantID, UnitAction, from)
		if err != nil || n < plan.IncludedActions {
			return "", "", err
		}
		return ReasonPlanLimitReached, fmt.Sprintf("This account's trial has used its %d KIFF actions. Nothing was sent. Don't retry: stop and tell the owner.", plan.IncludedActions), nil
	}
	return "", "", nil
}

// mayWithoutPlan says whether a call goes on with no plan: a read-only
// tool, or one of beforeAPlan, on the account's control server, as the gateway names the platform's own tools
// (controlNamed): a control-marked tool on one of the platform's own
// control hosts, by its own name there (the upstream tool's, not the
// connection's; a relay's vendor tool is never one). The control mark alone
// is any verify-mode server a person connects, and its taf_pause can do
// anything, so the host is checked as the gateway checks it. A tool KIFF
// doesn't know is stopped. So does a look KIFF vouches for (look): the read a
// practice run makes, and Coach's own at an app the person connected. ended says
// the account's plan ended, rather than never began.
func (l *Limits) mayWithoutPlan(ctx context.Context, tenantID, tool string, look, ended bool) (bool, error) {
	if look {
		return true, nil
	}
	var exists bool
	if err := l.m.pool.QueryRow(ctx, `SELECT to_regclass('gateway.tools') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return false, err
	}
	var readOnly, control bool
	var upstream, named string
	err := l.m.pool.QueryRow(ctx, `SELECT read_only, control, upstream_url,
		CASE WHEN vendor_tool <> '' THEN '' WHEN upstream_tool <> '' THEN upstream_tool ELSE name END
		FROM gateway.tools WHERE tenant_id = $1 AND name = $2`,
		tenantID, tool).Scan(&readOnly, &control, &upstream, &named)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("meter: may without plan: %w", err)
	}
	// The platform's own control server's own tools only: reading the
	// account's tafs is free with no plan, as PRICING.md says, but a
	// connected app's read (mail, payments, a CRM, any MCP client's) isn't.
	platform := control && named != "" && onHost(upstream, l.controlHosts)
	if readOnly {
		return platform, nil
	}
	onceEnded, listed := beforeAPlan[strings.ToLower(named)]
	return platform && listed && (onceEnded || !ended), nil
}

// onHost says whether raw's host is one of hosts' (URLs), as the gateway's
// onRelayHost does.
func onHost(raw string, hosts []string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	for _, h := range hosts {
		hu, err := url.Parse(h)
		if err == nil && hu.Host != "" && strings.EqualFold(hu.Host, u.Host) {
			return true
		}
	}
	return false
}

// wouldCount reads whether agentID is a taf's, and whether a call to tool
// can count: it's a connected gateway tool that isn't read-only. A call
// KIFF decides without the gateway is never known to be done, so it never
// counts.
func (p *Postgres) wouldCount(ctx context.Context, tenantID, agentID, tool string) (taf, counts bool, err error) {
	var exists bool
	if err := p.pool.QueryRow(ctx, `SELECT to_regclass('gateway.tools') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return false, false, err
	}
	var readOnly *bool
	err = p.pool.QueryRow(ctx, `
		SELECT COALESCE((SELECT kind FROM cloud_meta.agents WHERE tenant_id = $1 AND id = $2), '') = 'taf',
		       (SELECT read_only FROM gateway.tools WHERE tenant_id = $1 AND name = $3)`,
		tenantID, agentID, tool).Scan(&taf, &readOnly)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("meter: would count: %w", err)
	}
	return taf, readOnly != nil && !*readOnly, nil
}
