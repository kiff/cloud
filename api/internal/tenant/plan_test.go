package tenant_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/tenant"
)

func withMeta(meta map[string]any) tenant.Tenant {
	return tenant.Tenant{ID: tenant.NewID(), Slug: "x", Status: tenant.StatusActive, Metadata: meta}
}

// The plan table: what each plan includes, whether it caps, and whether
// it's billed.
func TestPlanFor_ThePlans(t *testing.T) {
	t.Parallel()
	for plan, want := range map[string]tenant.PlanLimits{
		"trial":    {Canonical: tenant.PlanTrial, IncludedTasks: 25, IncludedActions: 500, Capped: true, Seats: 1, MonthlyProposalLimit: 5_000, HardCap: true, AnchorChain: tenant.ChainSepolia},
		"solo":     {Canonical: tenant.PlanSolo, IncludedTasks: 20, Billed: true, Seats: 1, AnchorChain: tenant.ChainSepolia},
		"team":     {Canonical: tenant.PlanTeam, IncludedTasks: 20, IncludedActions: 500, Billed: true, Seats: 1, AnchorChain: tenant.ChainSepolia},
		"company":  {Canonical: tenant.PlanCompany, AnchorChain: tenant.ChainSepolia},
		"internal": {Canonical: tenant.PlanInternal, AnchorChain: tenant.ChainSepolia},
	} {
		got := tenant.PlanFor(withMeta(map[string]any{tenant.MetadataKeyPlan: plan}))
		want.Plan = tenant.Plan(plan)
		if got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", plan, got, want)
		}
	}
}

// Team (Company) pools 500 actions a seat, and has at least one seat.
func TestPlanFor_TeamPoolsPerSeat(t *testing.T) {
	t.Parallel()
	for seats, want := range map[any][3]int{float64(5): {5, 100, 2_500}, float64(1): {1, 20, 500}, float64(0): {1, 20, 500}, nil: {1, 20, 500}, "3": {1, 20, 500}} {
		meta := map[string]any{tenant.MetadataKeyPlan: "team"}
		if seats != nil {
			meta[tenant.MetadataKeySeats] = seats
		}
		l := tenant.PlanFor(withMeta(meta))
		if got := [3]int{l.Seats, l.IncludedTasks, l.IncludedActions}; got != want {
			t.Errorf("seats %v: %v, want %v", seats, got, want)
		}
	}
	// Seats are read for Team only.
	if l := tenant.PlanFor(withMeta(map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeySeats: float64(5)})); l.Seats != 1 || l.IncludedTasks != 20 {
		t.Errorf("solo with seats: %+v", l)
	}
}

// There is no free tier: a missing, unknown, mistyped or legacy plan is
// the trial, so nothing escalates by accident.
func TestPlanFor_EverythingElseIsTheTrial(t *testing.T) {
	t.Parallel()
	for name, meta := range map[string]map[string]any{
		"none":       nil,
		"no plan":    {},
		"unknown":    {tenant.MetadataKeyPlan: "enterprise_unlimited"},
		"not a text": {tenant.MetadataKeyPlan: 42},
		"developer":  {tenant.MetadataKeyPlan: "developer"},
		"growth":     {tenant.MetadataKeyPlan: "growth"},
		"scale":      {tenant.MetadataKeyPlan: "scale"},
		"enterprise": {tenant.MetadataKeyPlan: "enterprise"},
		"free_dev":   {tenant.MetadataKeyPlan: "free_dev"},
		"builder":    {tenant.MetadataKeyPlan: "builder"},
	} {
		l := tenant.PlanFor(withMeta(meta))
		if l.Canonical != tenant.PlanTrial || !l.Capped || l.Billed || l.Paid() || l.IncludedTasks != 25 {
			t.Errorf("%s: %+v", name, l)
		}
	}
}

func TestCanonicalPlan(t *testing.T) {
	t.Parallel()
	for in, want := range map[tenant.Plan]tenant.Plan{
		"trial": tenant.PlanTrial, "solo": tenant.PlanSolo, "team": tenant.PlanTeam,
		"company": tenant.PlanCompany, "internal": tenant.PlanInternal,
		"  SOLO ": tenant.PlanSolo, "growth": tenant.PlanTrial, "": tenant.PlanTrial,
	} {
		if got := tenant.CanonicalPlan(in); got != want {
			t.Errorf("CanonicalPlan(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlanFor_DomainsUncapped(t *testing.T) {
	t.Parallel()
	for _, plan := range []string{"trial", "solo", "team", "company", "internal"} {
		if l := tenant.PlanFor(withMeta(map[string]any{tenant.MetadataKeyPlan: plan})); l.MaxDomains != 0 {
			t.Errorf("%s caps domains at %d", plan, l.MaxDomains)
		}
	}
}

// The tasks a period has: what the plan includes (per seat on Team) and
// the pack tasks; no limit on company and internal. An old owner-set
// ceiling counts for nothing.
func TestPeriodTasks(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		meta  map[string]any
		packs int
		want  int
	}{
		"solo, no packs":          {map[string]any{tenant.MetadataKeyPlan: "solo"}, 0, 20},
		"solo, with packs":        {map[string]any{tenant.MetadataKeyPlan: "solo"}, 70, 90},
		"solo, an old ceiling":    {map[string]any{tenant.MetadataKeyPlan: "solo", "task_ceiling": float64(60)}, 0, 20},
		"team of 3, with packs":   {map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeySeats: float64(3)}, 12, 72},
		"trial, with packs":       {map[string]any{tenant.MetadataKeyPlan: "trial"}, 30, 55},
		"internal":                {map[string]any{tenant.MetadataKeyPlan: "internal"}, 30, 0},
		"company":                 {map[string]any{tenant.MetadataKeyPlan: "company"}, 0, 0},
		"negative packs are none": {map[string]any{tenant.MetadataKeyPlan: "solo"}, -5, 20},
	} {
		if got := tenant.PeriodTasks(withMeta(c.meta), c.packs); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

// One billing source per account; Company is on its contract.
func TestBillingSourceOf(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		meta map[string]any
		want tenant.BillingSource
	}{
		"none":                                  {map[string]any{tenant.MetadataKeyPlan: "trial"}, tenant.BillingNone},
		"stripe":                                {map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeyBillingSource: "stripe"}, tenant.BillingStripe},
		"apple":                                 {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "Apple"}, tenant.BillingApple},
		"company":                               {map[string]any{tenant.MetadataKeyPlan: "company"}, tenant.BillingContract},
		"internal":                              {map[string]any{tenant.MetadataKeyPlan: "internal", tenant.MetadataKeyBillingSource: "stripe"}, tenant.BillingNone},
		"unknown is none":                       {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "paypal"}, tenant.BillingNone},
		"stripe, before the source was stamped": {map[string]any{tenant.MetadataKeyPlan: "solo", "stripe_subscription_id": "sub_1", "billing_status": "active"}, tenant.BillingStripe},
		"stripe, ended before it was stamped":   {map[string]any{tenant.MetadataKeyPlan: "trial", "stripe_subscription_id": "sub_1", "billing_status": "canceled"}, tenant.BillingNone},
		"not a string":                          {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: 3}, tenant.BillingNone},
	} {
		if got := tenant.BillingSourceOf(withMeta(c.meta)); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// The period: the trial (its 7 days, or from its stamped start), a paid
// plan's Stripe period while it covers now, else the calendar month.
func TestPeriod(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	day := func(d int, h int) time.Time { return time.Date(2026, 10, d, h, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		meta     map[string]any
		from, to time.Time
	}{
		"trial":            {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-10-25T09:00:00Z"}, day(18, 9), day(25, 9)},
		"trial, started":   {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialStartedAt: "2026-10-01T09:00:00Z", tenant.MetadataKeyTrialEndsAt: "2026-11-05T00:00:00Z"}, day(1, 9), time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)},
		"trial, bad start": {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialStartedAt: "2026-10-26T09:00:00Z", tenant.MetadataKeyTrialEndsAt: "2026-10-25T09:00:00Z"}, day(18, 9), day(25, 9)},
		"trial, no end":    {map[string]any{tenant.MetadataKeyPlan: "trial"}, day(1, 0), day(1, 0).AddDate(0, 1, 0)},
		// An ended trial (an ended plan stamps its end) is never the period
		// again: the months after its end roll, and now is in the first.
		"trial, ended":          {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-10-02T15:00:00Z"}, day(2, 15), time.Date(2026, 11, 2, 15, 0, 0, 0, time.UTC)},
		"trial, ended long ago": {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-07-31T15:00:00Z"}, time.Date(2026, 9, 30, 15, 0, 0, 0, time.UTC), time.Date(2026, 10, 31, 15, 0, 0, 0, time.UTC)},
		"trial, ends now":       {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-10-22T12:00:00Z"}, day(22, 12), time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)},
		"solo, Stripe's":        {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyPeriodStart: "2026-10-12T08:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-12T08:00:00Z"}, day(12, 8), day(12, 8).AddDate(0, 1, 0)},
		// The renewal's webhook is late: the period rolls forward from
		// Stripe's, not to the calendar month.
		"solo, Stripe's late":      {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyPeriodStart: "2026-09-12T08:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-10-12T08:00:00Z"}, day(12, 8), day(12, 8).AddDate(0, 1, 0)},
		"solo, Stripe's long late": {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyPeriodStart: "2026-07-12T08:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-08-12T08:00:00Z"}, day(12, 8), day(12, 8).AddDate(0, 1, 0)},
		// A 31st anchor stays the month's end, two months late.
		"solo, 31st late": {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyPeriodStart: "2026-07-31T08:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-08-31T08:00:00Z"}, time.Date(2026, 9, 30, 8, 0, 0, 0, time.UTC), time.Date(2026, 10, 31, 8, 0, 0, 0, time.UTC)},
		"solo, no period": {map[string]any{tenant.MetadataKeyPlan: "solo"}, day(1, 0), day(1, 0).AddDate(0, 1, 0)},
		"internal":        {map[string]any{tenant.MetadataKeyPlan: "internal"}, day(1, 0), day(1, 0).AddDate(0, 1, 0)},
	} {
		from, to := tenant.Period(withMeta(c.meta), now)
		if !from.Equal(c.from) || !to.Equal(c.to) {
			t.Errorf("%s: [%v, %v), want [%v, %v)", name, from, to, c.from, c.to)
		}
	}
	if from, to := tenant.PeriodFrom(withMeta(map[string]any{tenant.MetadataKeyPlan: "trial"}), day(3, 0)); !to.Equal(from.AddDate(0, 0, 7)) {
		t.Errorf("a trial period is 7 days: %v, %v", from, to)
	}
	// Asked by its start, a longer trial is the whole trial.
	long := withMeta(map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialStartedAt: "2026-10-01T09:00:00Z", tenant.MetadataKeyTrialEndsAt: "2026-11-05T00:00:00Z"})
	if from, to := tenant.PeriodFrom(long, day(1, 9)); !from.Equal(day(1, 9)) || !to.Equal(time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("a longer trial asked by its start: [%v, %v)", from, to)
	}
	// After the trial ended, a period asked by its start is a month, the
	// one Period rolls to, and the trial asked by its start is the trial.
	ended := withMeta(map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-08-31T15:00:00Z"})
	if from, to := tenant.PeriodFrom(ended, time.Date(2026, 9, 30, 15, 0, 0, 0, time.UTC)); !to.Equal(time.Date(2026, 10, 31, 15, 0, 0, 0, time.UTC)) {
		t.Errorf("a month after the trial asked by its start: [%v, %v)", from, to)
	}
	if from, to := tenant.PeriodFrom(ended, time.Date(2026, 8, 24, 15, 0, 0, 0, time.UTC)); !to.Equal(time.Date(2026, 8, 31, 15, 0, 0, 0, time.UTC)) {
		t.Errorf("the ended trial asked by its start: [%v, %v)", from, to)
	}
}

// The period an instant fell in, read after it: the current one, the one
// it rolls forward to, or the months before, stepped back from the current
// period's start and clamped, so a 31st anchor stays each month's end.
func TestPeriodAt(t *testing.T) {
	t.Parallel()
	at := func(m time.Month, d, h int) time.Time { return time.Date(2026, m, d, h, 0, 0, 0, time.UTC) }
	month := withMeta(map[string]any{tenant.MetadataKeyPlan: "internal"})
	solo31 := withMeta(map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyPeriodStart: "2026-03-31T08:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-04-30T08:00:00Z"})
	ended := withMeta(map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-11-02T15:00:00Z"})
	for name, c := range map[string]struct {
		t        tenant.Tenant
		at, now  time.Time
		from, to time.Time
	}{
		"in the current month":         {month, at(11, 7, 9), at(11, 7, 12), at(11, 1, 0), at(12, 1, 0)},
		"the month before, read after": {month, at(11, 30, 23), at(12, 1, 0), at(11, 1, 0), at(12, 1, 0)},
		"two months back":              {month, at(9, 15, 9), at(11, 7, 12), at(9, 1, 0), at(10, 1, 0)},
		"after now":                    {month, at(12, 2, 0), at(11, 7, 12), at(12, 1, 0), at(1, 1, 0).AddDate(1, 0, 0)},
		"Stripe's, in it":              {solo31, at(4, 10, 9), at(4, 20, 9), at(3, 31, 8), at(4, 30, 8)},
		"Stripe's, the one before":     {solo31, at(3, 30, 23), at(4, 1, 9), at(2, 28, 8), at(3, 31, 8)},
		"Stripe's, two before":         {solo31, at(2, 10, 9), at(4, 1, 9), at(1, 31, 8), at(2, 28, 8)},
		// After an ended trial: the month after it, the trial itself, and
		// the month before the trial, stepped back from its start.
		"ended trial, the month after": {ended, at(11, 5, 9), at(11, 20, 9), at(11, 2, 15), at(12, 2, 15)},
		"ended trial, the trial":       {ended, at(10, 30, 9), at(11, 20, 9), at(10, 26, 15), at(11, 2, 15)},
		"ended trial, before it":       {ended, at(10, 20, 9), at(11, 20, 9), at(9, 26, 15), at(10, 26, 15)},
		"running trial, in it":         {ended, at(10, 30, 9), at(11, 1, 9), at(10, 26, 15), at(11, 2, 15)},
	} {
		from, to := tenant.PeriodAt(c.t, c.at, c.now)
		if !from.Equal(c.from) || !to.Equal(c.to) {
			t.Errorf("%s: [%v, %v), want [%v, %v)", name, from, to, c.from, c.to)
		}
	}
	// Far back, it stops at the earliest it steps to.
	if from, _ := tenant.PeriodAt(month, at(1, 1, 0).AddDate(-10, 0, 0), at(11, 7, 12)); !from.Equal(at(11, 1, 0).AddDate(0, -36, 0)) {
		t.Errorf("ten years back: %v", from)
	}
}

func TestPlanResolver(t *testing.T) {
	t.Parallel()
	store := tenant.NewMemoryStore()
	trial, solo := tenant.NewID(), tenant.NewID()
	for id, plan := range map[string]string{trial: "trial", solo: "solo"} {
		if err := store.Create(context.Background(), tenant.Tenant{ID: id, Slug: plan, Status: tenant.StatusActive,
			Metadata: map[string]any{tenant.MetadataKeyPlan: plan}}); err != nil {
			t.Fatal(err)
		}
	}
	r := tenant.NewPlanResolver(store)
	// The trial's checks are bounded, so free refusals can't run unbounded.
	if limit, hardCap, err := r.PlanProposalLimit(context.Background(), trial); err != nil || limit != 5_000 || !hardCap {
		t.Errorf("trial: %d %v %v", limit, hardCap, err)
	}
	// A paid plan's checks are not.
	if limit, _, err := r.PlanProposalLimit(context.Background(), solo); err != nil || limit != 0 {
		t.Errorf("solo: %d %v", limit, err)
	}
	// An unknown tenant, or no store: unlimited (auth rejected it already).
	if limit, _, err := r.PlanProposalLimit(context.Background(), tenant.NewID()); err != nil || limit != 0 {
		t.Errorf("unknown tenant: %d %v", limit, err)
	}
	var none *tenant.PlanResolver
	if limit, _, err := none.PlanProposalLimit(context.Background(), "any"); err != nil || limit != 0 {
		t.Errorf("nil resolver: %d %v", limit, err)
	}
}

// A trial account runs only between its start and its end; every other
// plan runs.
func TestTrialStatusAndRuns(t *testing.T) {
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		meta   map[string]any
		status tenant.TrialStatus
		runs   bool
	}{
		"not started": {map[string]any{tenant.MetadataKeyPlan: "trial"}, tenant.TrialNotStarted, false},
		"running":     {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-10-25T00:00:00Z"}, tenant.TrialRunning, true},
		"ended":       {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-10-22T12:00:00Z"}, tenant.TrialEnded, false},
		"solo":        {map[string]any{tenant.MetadataKeyPlan: "solo"}, tenant.TrialNotStarted, true},
		"internal":    {map[string]any{tenant.MetadataKeyPlan: "internal"}, tenant.TrialNotStarted, true},
	} {
		t.Run(name, func(t *testing.T) {
			tt := withMeta(c.meta)
			if got := tenant.TrialStatusAt(tt, now); got != c.status {
				t.Fatalf("status %v, want %v", got, c.status)
			}
			if got := tenant.Runs(tt, now); got != c.runs {
				t.Fatalf("runs %v, want %v", got, c.runs)
			}
		})
	}
}

// The voice setting reads as on only from an object whose "on" is true:
// absent, a bare true, a string or a broken value read as off.
func TestTheVoiceIntoLimitSettingIsOffOnDoubt(t *testing.T) {
	at := time.Date(2026, 12, 6, 13, 0, 0, 0, time.UTC)
	for name, v := range map[string]any{
		"absent": nil, "a bare true": true, "a string": "true", "on as a string": map[string]any{"on": "true"},
		"on as a number": map[string]any{"on": 1.0}, "no on": map[string]any{"by": "alice"}, "off": tenant.VoiceIntoLimitValue(false, "alice", at),
	} {
		tn := tenant.Tenant{Metadata: map[string]any{}}
		if v != nil {
			tn.Metadata[tenant.MetadataKeyVoiceIntoLimit] = v
		}
		if tenant.VoiceIntoLimitOf(tn).On {
			t.Errorf("%s reads as on", name)
		}
	}
	got := tenant.VoiceIntoLimitOf(tenant.Tenant{Metadata: map[string]any{tenant.MetadataKeyVoiceIntoLimit: tenant.VoiceIntoLimitValue(true, "alice", at)}})
	if got != (tenant.VoiceIntoLimit{On: true, By: "alice", At: at}) {
		t.Errorf("on: %+v", got)
	}
}
