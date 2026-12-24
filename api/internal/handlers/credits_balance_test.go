package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/offering"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/switches"
	"github.com/kiff/cloud/api/internal/tenant"
)

func (r *creditsRig) balance(who auth.Identity, path string) balanceView {
	r.t.Helper()
	rr := serve(r.mux, who, http.MethodGet, path, "", nil)
	if rr.Code != http.StatusOK {
		r.t.Fatalf("GET %s: %d %s", path, rr.Code, rr.Body.String())
	}
	var out struct {
		Balance *balanceView `json:"balance"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || out.Balance == nil {
		r.t.Fatalf("no balance: %v %s", err, rr.Body.String())
	}
	return *out.Balance
}

func (r *creditsRig) member() auth.Identity {
	return auth.Identity{Subject: "bob", Tenant: r.id, MemberRole: membership.RoleEditor, Roles: membership.IdentityRoles(membership.RoleEditor)}
}

func meterOf(v balanceView) int {
	if v.MeterPct == nil {
		return -1
	}
	return *v.MeterPct
}

// The credits read carries the balance now, whichever period it reads:
// Solo's included credits and packs, with what may be bought; Company's
// included credits and spend limit, with the raise for whoever manages
// billing; no limit on an agreement or internal; and no plan waits.
func TestTheBalanceInTheCreditsRead(t *testing.T) {
	month := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	t.Run("solo", func(t *testing.T) {
		r := newCreditsRig(t)
		r.ledger.totals = meter.RunTotals{Credits: meter.SoloIncludedCredits + 30, Over: 10, Free: map[string]int{}}
		if _, _, err := r.packs.RecordCredits(context.Background(), packs.CreditGrant{TenantID: r.id, Pack: "c-small", Credits: 100,
			Source: packs.SourceApple, SourceTxn: "t1", At: month.AddDate(0, -1, 0)}); err != nil {
			t.Fatal(err)
		}
		r.packs.DrawCredits(r.id, 20, month.AddDate(0, 0, 3))
		// The included credits and 20 drawn, of the included credits and
		// the pack's 100: past 80%. The 10 past them weren't charged.
		v := r.balance(r.admin(), "/v1/me/usage/credits?period=previous")
		if v.Kind != meter.BalanceSolo || v.State != meter.StateWarning || v.Included != meter.SoloIncludedCredits || v.PacksLeft != 80 || v.Over != 10 ||
			*v.Left != 80 || meterOf(v) != (meter.SoloIncludedCredits+20)*100/(meter.SoloIncludedCredits+100) || v.BilledBy != "apple" {
			t.Fatalf("solo: %+v", v)
		}
		if !v.Period.Start.Equal(month) {
			t.Fatalf("the balance is now, whatever period is read: %+v", v.Period)
		}
		// Packs of credits are offered to whoever manages billing, and the
		// raise is Company's.
		if !v.CanBuy.Packs || v.CanBuy.Solo || v.CanRaise {
			t.Fatalf("an admin on Solo: %+v %v", v.CanBuy, v.CanRaise)
		}
		if v := r.balance(r.member(), "/v1/me/usage/credits"); v.CanBuy.Packs || v.CanRaise {
			t.Fatalf("a member on Solo: %+v %v", v.CanBuy, v.CanRaise)
		}
		// On the web too, whoever bills Solo: the packs kiff.dev sells (a
		// Stripe price), by id; no plan, since the App Store bills it.
		if w := v.CanBuy.Web; w.Solo || w.Tiers || strings.Join(w.Packs, ",") != "c-web" {
			t.Fatalf("an admin on Solo, on the web: %+v", w)
		}
		if w := r.balance(r.member(), "/v1/me/usage/credits").CanBuy.Web; w.Solo || len(w.Packs) != 0 {
			t.Fatalf("a member on Solo, on the web: %+v", w)
		}
		// All of it used: the tafs wait.
		r.ledger.totals.Credits, r.ledger.totals.Over = meter.SoloIncludedCredits+100, 0
		if v := r.balance(r.admin(), "/v1/me/usage/credits"); v.State != meter.StateWaiting || v.Why != meter.WhyUsedUp {
			t.Fatalf("used up: %+v", v)
		}
	})
	t.Run("company", func(t *testing.T) {
		r := newCreditsRigOn(t, map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeySeats: float64(4), tenant.MetadataKeyBillingSource: "stripe"})
		included := int64(4 * meter.CompanyCreditsPerSeat)
		r.ledger.totals = meter.RunTotals{Credits: included + meter.SpendLimitStepCents*80/100/meter.CentsPerCredit, Free: map[string]int{}}
		v := r.balance(r.admin(), "/v1/me/usage/credits")
		if v.Kind != meter.BalanceCompany || v.State != meter.StateWarning || v.Included != included || v.LimitCents != meter.SpendLimitStepCents ||
			meterOf(v) != 80 || !v.CanRaise || v.RaiseToCents != 2*meter.SpendLimitStepCents || !buysNothing(v.CanBuy) || v.Seats != 4 {
			t.Fatalf("company at 80%%: %+v", v)
		}
		if v := r.balance(r.member(), "/v1/me/usage/credits"); v.CanRaise || v.RaiseToCents != 0 {
			t.Fatalf("a member may not raise it: %+v", v)
		}
		// At the ceiling, no raise is offered from the app.
		if err := r.tenants.SetMetadata(context.Background(), r.id, tenant.MetadataKeySpendLimitCents, float64(maxLimitCents)); err != nil {
			t.Fatal(err)
		}
		if v := r.balance(r.admin(), "/v1/me/usage/credits"); !v.CanRaise || v.RaiseToCents != 0 || v.LimitCents != maxLimitCents {
			t.Fatalf("at the ceiling: %+v", v)
		}
	})
	for name, plan := range map[string]string{"agreement": "company", "internal": "internal"} {
		t.Run(name, func(t *testing.T) {
			r := newCreditsRigOn(t, map[string]any{tenant.MetadataKeyPlan: plan})
			r.ledger.totals = meter.RunTotals{Credits: 1_000_000, Free: map[string]int{}}
			if v := r.balance(r.admin(), "/v1/me/usage/credits"); v.Kind != meter.BalanceUnbounded || v.State != meter.StateOK || v.MeterPct != nil || v.Left != nil {
				t.Fatalf("%s: %+v", name, v)
			}
		})
	}
	t.Run("no plan", func(t *testing.T) {
		r := newCreditsRigOn(t, map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-11-20T00:00:00Z"})
		v := r.balance(r.admin(), "/v1/me/usage/credits")
		if v.Kind != meter.BalanceNone || v.State != meter.StateWaiting || v.Why != meter.WhyNoPlan || !v.CanBuy.Solo || v.CanBuy.Packs {
			t.Fatalf("no plan: %+v", v)
		}
		if v := r.balance(r.member(), "/v1/me/usage/credits"); v.CanBuy.Solo {
			t.Fatalf("a member is offered Solo: %+v", v)
		}
		// kiff.dev sells Solo to an account no store bills, and no pack
		// before Solo runs; the tiers only while they're sold.
		if w := v.CanBuy.Web; !w.Solo || w.Tiers || w.Packs == nil || len(w.Packs) != 0 {
			t.Fatalf("no plan, on the web: %+v", w)
		}
	})
}

func (r *creditsRig) allowance(who auth.Identity) (int, map[string]any) {
	r.t.Helper()
	return r.allowanceFor(who, "?run=run-1")
}

// allowanceFor asks with the query the runtime sends: "" before it named runs.
func (r *creditsRig) allowanceFor(who auth.Identity, query string) (int, map[string]any) {
	r.t.Helper()
	rr := serve(r.mux, who, http.MethodGet, "/v1/me/credits/allowance"+query, "", nil)
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return rr.Code, out
}

// A taf's runtime asks before each run with the taf's key: allowed while the
// balance lasts, refused with why once it waits. Setup's key gets Coach's
// rules: within its fair use it doesn't wait while a plan runs, and past it, or
// with no plan, it goes on at KIFF's cost, up to the day's ceiling. Only an agent's key asks, for a
// taf of the account or Setup.
func TestTheAllowance(t *testing.T) {
	r := newCreditsRig(t)
	if code, out := r.allowance(r.taf("agt-refunds")); code != http.StatusOK || out["allowed"] != true || out["why"] != nil {
		t.Fatalf("a taf, balance left: %d %v", code, out)
	}
	r.ledger.totals = meter.RunTotals{Credits: meter.SoloIncludedCredits, Free: map[string]int{}}
	if code, out := r.allowance(r.taf("agt-refunds")); code != http.StatusOK || out["allowed"] != false || out["why"] != meter.WhyUsedUp {
		t.Fatalf("a taf, used up: %d %v", code, out)
	}
	if _, out := r.allowance(r.setup()); out["allowed"] != true {
		t.Fatalf("Coach in its fair use, used up: %v", out)
	}
	r.ledger.setupSpent = meter.SetupAllowanceMicroUSD
	if len(r.ledger.held) != 0 {
		t.Fatalf("within its fair use, nothing of the ceiling is taken: %v", r.ledger.held)
	}
	r.ledger.hold = meter.MakingHold{MicroUSD: 6_000_000}
	if _, out := r.allowance(r.setup()); out["allowed"] != true || out["left_micro_usd"] != float64(6_000_000) {
		t.Fatalf("Coach past its fair use, used up, at KIFF's cost: %v", out)
	}
	r.ledger.hold = meter.MakingHold{}
	if _, out := r.allowance(r.setup()); out["allowed"] != false || out["why"] != meter.WhyMaking {
		t.Fatalf("Coach on a plan, at the ceiling: %v", out)
	}
	for name, who := range map[string]auth.Identity{
		"a person":            r.admin(),
		"another agent's key": r.taf("agt-billing-bot"),
		"a key with no agent": {Subject: "k", Tenant: r.id, APIKey: true},
	} {
		if code, _ := r.allowance(who); code != http.StatusForbidden {
			t.Errorf("%s: %d", name, code)
		}
	}

	none := newCreditsRigOn(t, map[string]any{})
	if _, out := none.allowance(none.taf("agt-refunds")); out["allowed"] != false || out["why"] != meter.WhyNoPlan {
		t.Fatalf("a taf, no plan: %v", out)
	}
	// Coach makes tafs with no plan, whatever its fair use says: each run's most
	// is set aside under its own name, and said to the runtime, which stops it there.
	none.ledger.setupSpent, none.ledger.hold = meter.SetupAllowanceMicroUSD*100, meter.MakingHold{MicroUSD: 400, Last: true}
	if _, out := none.allowance(none.setup()); out["allowed"] != true || out["why"] != nil || out["left_micro_usd"] != float64(400) || out["last"] != true || out["running"] != nil {
		t.Fatalf("Coach, no plan: %v", out)
	}
	if !slices.Equal(none.ledger.held, []string{"run-1"}) {
		t.Fatalf("set aside for %v, want the run asked for", none.ledger.held)
	}
	// At the ceiling it doesn't start, and it's never told to choose a plan.
	none.ledger.hold = meter.MakingHold{}
	if _, out := none.allowance(none.setup()); out["allowed"] != false || out["why"] != meter.WhyMaking || out["left_micro_usd"] != nil || out["running"] != nil {
		t.Fatalf("Coach, no plan, at the ceiling: %v", out)
	}
	none.ledger.hold = meter.MakingHold{Running: true}
	if _, out := none.allowance(none.setup()); out["allowed"] != false || out["running"] != true {
		t.Fatalf("Coach, while other runs hold the rest: %v", out)
	}
	// A run with no name can't be settled, and one whose room can't be read
	// doesn't start.
	for _, q := range []string{"", "?run=", "?run=a%20b"} {
		if code, out := none.allowanceFor(none.setup(), q); code != http.StatusBadRequest || out["allowed"] != nil {
			t.Fatalf("asked with %q: %d %v", q, code, out)
		}
	}
	none.ledger.hold, none.ledger.holdErr = meter.MakingHold{MicroUSD: 400}, errors.New("down")
	if code, out := none.allowance(none.setup()); code != http.StatusInternalServerError || out["allowed"] != nil {
		t.Fatalf("a ceiling that can't be read: %d %v", code, out)
	}
	none.ledger.holdErr = nil
	// With no plan, Coach's runs are free, whatever its fair use says.
	none.ledger.spent = meter.SetupAllowanceMicroUSD
	if rr := serve(none.mux, none.setup(), http.MethodPut, "/v1/me/runs/c-np/usage", aRun, nil); rr.Code != http.StatusNoContent {
		t.Fatalf("Coach's run: %d %s", rr.Code, rr.Body.String())
	}
	if e := none.ledger.kept["c-np"]; !e.NoPlan || e.Counted || e.Free != meter.FreeSetup {
		t.Fatalf("Coach's run with no plan: %+v", e)
	}
}

// A taf with no app whose key was minted with Setup's role (before 2 Dec) is a taf, not Coach: on no plan its run is
// refused, and its run is filed as the taf's, counted against credits, never as Setup's free run. Coach's own key on
// Setup's agent keeps Coach's rules.
func TestANoAppTafsKeyWithSetupsRoleIsATaf(t *testing.T) {
	noApp := func(r *creditsRig) auth.Identity {
		return auth.Identity{Subject: "k3", Tenant: r.id, APIKey: true, AgentID: "agt-refunds", Method: auth.MethodAPIKey, Roles: []string{auth.RoleSetupReader}}
	}
	none := newCreditsRigOn(t, map[string]any{})
	if _, out := none.allowance(noApp(none)); out["allowed"] != false || out["why"] != meter.WhyNoPlan {
		t.Fatalf("a no-app taf with Setup's role, no plan: %v", out)
	}
	none.ledger.hold = meter.MakingHold{MicroUSD: 400}
	if _, out := none.allowance(none.setup()); out["allowed"] != true {
		t.Fatalf("Coach on Setup's agent, no plan: %v", out)
	}
	solo := newCreditsRigOn(t, map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google"})
	if rr := serve(solo.mux, noApp(solo), http.MethodPut, "/v1/me/runs/r-noapp/usage", aRun, nil); rr.Code != http.StatusNoContent {
		t.Fatalf("the no-app taf's run: %d %s", rr.Code, rr.Body.String())
	}
	if e := solo.ledger.kept["r-noapp"]; e.Setup || e.Free == meter.FreeSetup {
		t.Fatalf("a no-app taf's run filed as Setup's: %+v", e)
	}
}

// The allowance says its decision in the log, every time: which key asked, how the balance read, the answer and
// why, and whether a store test grant had ended. A taf that ran on an account whose test Solo had ended could only be
// read back as "200" before (2 Dec), so the cause was guessed. No amounts are logged.
func TestTheAllowanceLogsItsDecision(t *testing.T) {
	var logged bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	ended := newCreditsRigOn(t, map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google",
		tenant.MetadataKeyStoreTestUntil: "2026-01-01T00:00:00Z"})
	if _, out := ended.allowance(ended.taf("agt-refunds")); out["allowed"] != false || out["why"] != meter.WhyNoPlan {
		t.Fatalf("a taf on an ended store test grant: %v", out)
	}
	var line map[string]any
	for _, l := range strings.Split(strings.TrimSpace(logged.String()), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil && m["msg"] == "credits: allowance" {
			line = m
		}
	}
	want := map[string]any{"setup": false, "kind": string(meter.BalanceNone), "state": meter.StateWaiting, "allowed": false,
		"why": meter.WhyNoPlan, "billed_by": "", "store_test_ended": true}
	for k, v := range want {
		if line[k] != v {
			t.Fatalf("logged %s = %v, want %v (%v)", k, line[k], v, line)
		}
	}
	if line["tenant"] != ended.id || line["agent"] != "agt-refunds" {
		t.Fatalf("logged account and agent: %v", line)
	}
	for _, k := range []string{"used", "credits", "left", "cost"} {
		if _, ok := line[k]; ok {
			t.Fatalf("logged an amount (%s): %v", k, line)
		}
	}
}

// Someone who manages billing raises Company's spend limit one step, from
// the limit they saw: a stale one is refused, and so is a raise past what
// the phone may take it to. It answers every open request for a raise, and
// tells each person who asked.
func TestRaisingTheSpendLimit(t *testing.T) {
	r := newCreditsRigOn(t, map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeySeats: float64(2)})
	ctx := context.Background()
	for _, who := range []string{"bob", "carol"} {
		if _, err := r.packs.Ask(ctx, packs.Request{TenantID: r.id, AskedBy: who, Kind: packs.AskRaise, CreatedAt: r.now.Add(-time.Hour), ExpiresAt: r.now.AddDate(0, 0, 9)}); err != nil {
			t.Fatal(err)
		}
	}
	step := int64(meter.SpendLimitStepCents)
	raise := func(who auth.Identity, from int64) (int, map[string]any) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"raise": true, "from_cents": from})
		rr := serve(r.mux, who, http.MethodPut, "/v1/me/usage/limit", string(body), nil)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	if code, out := raise(r.admin(), step); code != http.StatusOK || num(out["limit_cents"]) != int(2*step) {
		t.Fatalf("a raise: %d %v", code, out)
	}
	if v := r.balance(r.admin(), "/v1/me/usage/credits"); v.LimitCents != 2*step || v.RaiseToCents != 3*step {
		t.Fatalf("the limit stays: %+v", v)
	}
	// A second tap from the same screen raises nothing more.
	if code, out := raise(r.admin(), step); code != http.StatusConflict || out["error"] != "limit_changed" || num(out["limit_cents"]) != int(2*step) {
		t.Fatalf("a stale raise: %d %v", code, out)
	}
	// Both requests are answered, and both people told.
	open, _ := r.packs.List(ctx, r.id, "", true, r.now.AddDate(0, 0, -1), r.now)
	if len(open) != 0 {
		t.Fatalf("still open: %+v", open)
	}
	var told []string
	for _, ev := range r.alerts.events {
		if ev.Outcome == alert.PackRequestAnswered && ev.Request != nil && ev.Request.Status == packs.RequestApproved && ev.Request.Kind == packs.AskRaise {
			told = append(told, ev.Request.AskedBy)
		}
	}
	if len(told) != 2 {
		t.Fatalf("told %v", told)
	}
	for name, c := range map[string]struct {
		who  auth.Identity
		body string
		want int
	}{
		"a member":       {r.member(), `{"raise": true, "from_cents": 10000}`, http.StatusForbidden},
		"an agent's key": {r.taf("agt-refunds"), `{"raise": true, "from_cents": 10000}`, http.StatusForbidden},
		"no raise":       {r.admin(), `{"from_cents": 10000}`, http.StatusBadRequest},
		"no limit named": {r.admin(), `{"raise": true}`, http.StatusBadRequest},
	} {
		if rr := serve(r.mux, c.who, http.MethodPut, "/v1/me/usage/limit", c.body, nil); rr.Code != c.want {
			t.Errorf("%s: %d %s", name, rr.Code, rr.Body.String())
		}
	}
	// Up to the ceiling, and no further.
	for from := 2 * step; from < maxLimitCents; from += step {
		if code, out := raise(r.admin(), from); code != http.StatusOK {
			t.Fatalf("from %d: %d %v", from, code, out)
		}
	}
	if code, out := raise(r.admin(), maxLimitCents); code != http.StatusConflict || out["error"] != "limit_ceiling" {
		t.Fatalf("past the ceiling: %d %v", code, out)
	}
	// Solo has no spend limit.
	solo := newCreditsRig(t)
	if rr := serve(solo.mux, solo.admin(), http.MethodPut, "/v1/me/usage/limit", `{"raise": true, "from_cents": 5000}`, nil); rr.Code != http.StatusConflict ||
		!strings.Contains(rr.Body.String(), "no_spend_limit") {
		t.Fatalf("on Solo: %d %s", rr.Code, rr.Body.String())
	}
}

// The allowance answer also says the plan ("ai"), allowed or not: the agents
// runtime sizes the account's share of the AI provider's day by it.
func TestTheAllowanceSaysThePlan(t *testing.T) {
	ai := func(out map[string]any) map[string]any {
		t.Helper()
		a, _ := out["ai"].(map[string]any)
		if a == nil {
			t.Fatalf("no ai: %v", out)
		}
		return a
	}
	usd := func(n int64) float64 { return float64(n) }

	solo := newCreditsRig(t)
	if _, _, err := solo.packs.RecordCredits(context.Background(), packs.CreditGrant{TenantID: solo.id, Pack: "c-small", Credits: 5_000,
		Source: packs.SourceApple, SourceTxn: "t-ai", At: solo.now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, out := solo.allowance(solo.taf("agt-refunds")); out["allowed"] != true || ai(out)["kind"] != "solo" ||
		ai(out)["period_micro_usd"] != usd(5_500*meter.MicroUSDPerCredit+meter.SetupAllowanceMicroUSD) {
		t.Fatalf("Solo with a pack: %v", out)
	}
	// Refused, it still says it.
	solo.ledger.totals = meter.RunTotals{Credits: 5_500, Free: map[string]int{}}
	if _, out := solo.allowance(solo.taf("agt-refunds")); out["allowed"] != false || ai(out)["kind"] != "solo" {
		t.Fatalf("Solo used up: %v", out)
	}

	team := newCreditsRigOn(t, map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeySeats: float64(3),
		tenant.MetadataKeySpendLimitCents: float64(55_000), tenant.MetadataKeyBillingSource: "stripe"})
	if _, out := team.allowance(team.setup()); ai(out)["kind"] != "company" ||
		ai(out)["period_micro_usd"] != usd((1_500+55_000)*meter.MicroUSDPerCredit+meter.SetupAllowanceMicroUSD) {
		t.Fatalf("Team at a raised limit: %v", out)
	}
	for kind, meta := range map[string]map[string]any{
		"unbounded": {tenant.MetadataKeyPlan: "internal"},
		"none":      {},
	} {
		r := newCreditsRigOn(t, meta)
		if _, out := r.allowance(r.setup()); ai(out)["kind"] != kind || ai(out)["period_micro_usd"] != nil {
			t.Fatalf("%s: %v", kind, out)
		}
	}
}

// buysNothing says b offers nothing, in a store or on the web.
func buysNothing(b buyView) bool {
	return !b.Solo && !b.Packs && !b.Once && !b.Tiers && !b.Web.Solo && !b.Web.Tiers && len(b.Web.Packs) == 0
}

// Invariant: can_buy.web offers only what kiff.dev's checkout sells now:
// an item whose sold.<item>.web switch is off isn't offered, as the checkout
// refuses it, and a switches table that can't be read offers nothing.
func TestTheWebOffersOnlyWhatIsSoldThere(t *testing.T) {
	web := func(r *creditsRig) webBuy { return r.balance(r.admin(), "/v1/me/usage/credits").CanBuy.Web }
	off := func(r *creditsRig, item string) { r.unsold[offering.SwitchName(item, offering.Web)] = true }
	trial := map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-11-20T00:00:00Z"}

	none := newCreditsRigOn(t, trial)
	none.tiersOn = true
	if w := web(none); !w.Solo || !w.Tiers {
		t.Fatalf("Solo and its tiers on sale: %+v", w)
	}
	off(none, offering.Solo)
	if w := web(none); w.Solo || !w.Tiers {
		t.Fatalf("Solo switched off on the web: %+v", w)
	}
	for _, tier := range []string{offering.SoloPlus, offering.SoloMax} {
		r := newCreditsRigOn(t, trial)
		r.tiersOn = true
		off(r, tier)
		if w := web(r); w.Tiers || !w.Solo {
			t.Fatalf("%s switched off on the web: %+v", tier, w)
		}
	}

	solo := newCreditsRig(t)
	if w := web(solo); strings.Join(w.Packs, ",") != "c-web" {
		t.Fatalf("the pack on sale: %+v", w)
	}
	off(solo, "c-web")
	if w := web(solo); w.Packs == nil || len(w.Packs) != 0 {
		t.Fatalf("the pack switched off on the web: %+v", w)
	}

	// The switches can't be read: nothing on the web, whatever the plan.
	for _, r := range []*creditsRig{newCreditsRigOn(t, trial), newCreditsRig(t)} {
		r.tiersOn = true
		r.switches = &switches.Reader{Store: switches.Failing{Err: errors.New("down")}}
		if w := web(r); w.Solo || w.Tiers || len(w.Packs) != 0 {
			t.Fatalf("switches unreadable: %+v", w)
		}
	}
}
