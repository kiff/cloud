package meter_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/meter"
)

// The owner's rate (1 credit a browser minute, counted by the second, rounded up once per run with its AI credits)
// and the owner's yes on free runs (browser time counts on every run, except a run that failed on our side).

// halfCredit is an AI cost that is exactly half a credit: 1350 millionths of a dollar.
const halfCredit = 1350

// runHold makes a session's hold in run, as KIFF's route does when planque names the call's run.
func (r *browserRig) runHold(run, session string, made time.Time, bound int64) (meter.BrowserHold, []byte) {
	r.t.Helper()
	tx, err := r.pool.Begin(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(r.ctx) }()
	if err := r.p.LockVoice(r.ctx, tx, r.tenant); err != nil {
		r.t.Fatal(err)
	}
	c := meter.CapBrowser(meter.BrowserCapIn{Kind: meter.BalanceSolo, Bound: bound})
	r.n++
	_, hash, err := meter.NewBrowserKey()
	if err != nil {
		r.t.Fatal(err)
	}
	h := meter.BrowserHold{ID: fmt.Sprintf("bh_%s_%d", r.tenant, r.n), Tenant: r.tenant, Session: session, Run: run,
		PeriodStart: r.from, PeriodEnd: r.to, Made: made, Seconds: c.Seconds, HeldCredits: c.HeldCredits}
	if err := r.p.InsertBrowserHold(r.ctx, tx, h, hash); err != nil {
		r.t.Fatal(err)
	}
	if err := tx.Commit(r.ctx); err != nil {
		r.t.Fatal(err)
	}
	return h, hash
}

// calls makes n holds in run, each settled at secs seconds, one after the other from at.
func (r *browserRig) calls(run string, n int, secs int64, at time.Time) time.Time {
	r.t.Helper()
	for i := range n {
		h, hash := r.runHold(run, fmt.Sprintf("%s-s%d-%d", run, r.n, i), at, 600)
		if _, err := r.p.SettleBrowserHold(r.ctx, h.ID, hash, secs, at.Add(time.Duration(secs)*time.Second)); err != nil {
			r.t.Fatal(err)
		}
		at = at.Add(time.Duration(secs+1) * time.Second)
	}
	return at
}

// report keeps run's report, as the runtime sends it at the run's end.
func (r *browserRig) report(rep meter.RunReport) {
	r.t.Helper()
	rep.Tenant = r.tenant
	if rep.Agent == "" {
		rep.Agent = "agent-1"
	}
	if rep.Started.IsZero() {
		rep.Started = r.from.Add(time.Hour)
	}
	if rep.Ended.IsZero() {
		rep.Ended = r.from.Add(2 * time.Hour)
	}
	if rep.Status == "" {
		rep.Status = "COMPLETED"
	}
	if _, _, err := r.p.KeepRun(r.ctx, rep, r.from, r.to); err != nil {
		r.t.Fatal(err)
	}
}

// Invariant: N short browser calls in one run cost ceil(their seconds together / 60), with the run's AI in the same
// rounding: never a credit per call.
// Category: money
// Attack: a run that browses in 20 five-second calls is charged 20 credits, one per call, for 100 seconds
// Refused: nothing; the run is charged once, ceil(AI + seconds / 60)
func TestARunsBrowserSecondsAreRoundedOnceWithItsAICredits(t *testing.T) {
	for _, tc := range []struct {
		name string
		cost int64
		want int64
	}{
		{"no AI cost: 100 s is 2 credits", 0, 2},
		{"half a credit of AI and 100 s: ceil(0.5 + 1.67) is 3, not 1 + 20", halfCredit, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newBrowserRig(t)
			r.calls("run-a", 20, 5, r.from.Add(time.Hour))
			r.report(meter.RunReport{Run: "run-a", CostMicroUSD: tc.cost})
			if got := r.totals().Credits; got != tc.want {
				t.Fatalf("credits %d, want %d", got, tc.want)
			}
		})
	}
	// Half a credit of AI and 30 s round together to 1, where each alone would be 1.
	r := newBrowserRig(t)
	r.calls("run-b", 1, 30, r.from.Add(time.Hour))
	r.report(meter.RunReport{Run: "run-b", CostMicroUSD: halfCredit})
	if got := r.totals().Credits; got != 1 {
		t.Fatalf("0.5 + 0.5: credits %d, want 1", got)
	}
	// Another run is rounded on its own.
	r.calls("run-c", 1, 1, r.from.Add(3*time.Hour))
	r.report(meter.RunReport{Run: "run-c"})
	if got := r.totals().Credits; got != 2 {
		t.Fatalf("two runs: credits %d, want 2", got)
	}
}

// Invariant: a hold that settles after its run's report adds only what the run's one rounding grew by.
// Category: money
// Attack: a hand-over's session closes after the run ended, and its seconds are rounded on their own
// Refused: nothing; the run's total stays ceil(AI + all its seconds / 60)
func TestAHoldSettledAfterItsRunsReportAddsOnlyWhatTheRunGrew(t *testing.T) {
	r := newBrowserRig(t)
	r.report(meter.RunReport{Run: "run-late", CostMicroUSD: halfCredit})
	if got := r.totals().Credits; got != 1 {
		t.Fatalf("AI alone: credits %d, want 1", got)
	}
	at := r.calls("run-late", 1, 30, r.from.Add(3*time.Hour))
	if got := r.totals().Credits; got != 1 {
		t.Fatalf("0.5 + 0.5: credits %d, want 1", got)
	}
	r.calls("run-late", 1, 30, at)
	if got := r.totals().Credits; got != 2 {
		t.Fatalf("0.5 + 1: credits %d, want 2", got)
	}
}

// Invariant: a run that failed on our side uses no credits for its browser time; a run whose AI is free for any other
// reason (a trial, Coach within its fair use) still uses its browser time's.
// Category: money
// Attack: a customer charged for browser minutes of a run that our runtime broke, or a trial browsing for free
// Refused: the failed run's browser seconds are free; the trial's and Coach's are counted
func TestABrowsingRunIsFreeOnlyWhenItFailedOnOurSide(t *testing.T) {
	for _, tc := range []struct {
		name string
		rep  meter.RunReport
		want int64
	}{
		{"failed on our side", meter.RunReport{Failed: true, CostMicroUSD: 1_000_000, Status: "ERROR"}, 0},
		{"a trial", meter.RunReport{Trigger: "trial", CostMicroUSD: 1_000_000}, 2},
		{"Coach within its fair use", meter.RunReport{Setup: true, CostMicroUSD: 1_000_000}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newBrowserRig(t)
			r.calls("run-f", 20, 5, r.from.Add(time.Hour))
			tc.rep.Run = "run-f"
			r.report(tc.rep)
			tot := r.totals()
			if tot.Credits != tc.want || tot.Held != 0 {
				t.Fatalf("credits %d held %d, want %d held 0", tot.Credits, tot.Held, tc.want)
			}
		})
	}
}

// Invariant: a run's browser seconds wait for its report, held meanwhile. A run whose period ends with no report is
// charged nothing for its browser time: KIFF can't tell it didn't fail on our side, and a run that failed on our side is
// free (d-2026-12-15-owner-browser-free-run). Its hold is released. A report that comes later charges it as any run's.
// Category: money
// Attack: a run that failed on our side never reports, and the sweep charges its browser time the owner ruled free
// Refused: nothing is charged without a report; a late report charges once, a failed one nothing
func TestARunsBrowserSecondsWithNoReportAreHeldThenFreeUntilItsReport(t *testing.T) {
	r := newBrowserRig(t)
	r.calls("run-lost", 20, 5, r.from.Add(time.Hour))
	if tot := r.totals(); tot.Credits != 0 || tot.Held != 2 {
		t.Fatalf("before the report: credits %d held %d, want 0 and 2", tot.Credits, tot.Held)
	}
	if n, err := r.p.SweepRunBrowser(r.ctx, r.to.Add(-time.Minute)); err != nil || n != 0 {
		t.Fatalf("within the period: swept %d %v", n, err)
	}
	for range 2 {
		if _, err := r.p.SweepRunBrowser(r.ctx, r.to.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if tot := r.totals(); tot.Credits != 0 || tot.Held != 0 {
		t.Fatalf("after the period, no report: credits %d held %d, want 0 and 0", tot.Credits, tot.Held)
	}
	// The report, late: the run's AI and browser time are rounded once together, as any run's.
	r.report(meter.RunReport{Run: "run-lost", CostMicroUSD: halfCredit})
	if got := r.totals().Credits; got != 3 {
		t.Fatalf("late report: credits %d, want 3", got)
	}
	// A late report that says the run failed on our side charges its browser time nothing.
	f := newBrowserRig(t)
	f.calls("run-failed", 20, 5, f.from.Add(time.Hour))
	if _, err := f.p.SweepRunBrowser(f.ctx, f.to.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	f.report(meter.RunReport{Run: "run-failed", CostMicroUSD: halfCredit, Failed: true, Status: "ERROR"})
	if got := f.totals().Credits; got != 0 {
		t.Fatalf("a late failed report: credits %d, want 0", got)
	}
}

// Invariant: a session in no run (a sign-in view) is rounded on its own, as before.
// Category: money
// Attack: a session with no run is never charged
// Refused: nothing; ceil(its seconds / 60)
func TestASessionInNoRunIsRoundedOnItsOwn(t *testing.T) {
	r := newBrowserRig(t)
	for i := range 2 {
		h, hash := r.runHold("", fmt.Sprintf("signin-%d", i), r.from.Add(time.Hour), 600)
		if _, err := r.p.SettleBrowserHold(r.ctx, h.ID, hash, 5, r.from.Add(time.Hour+5*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.totals().Credits; got != 2 {
		t.Fatalf("credits %d, want 2", got)
	}
}

// Invariant: a run's browser seconds are counted only within the account whose holds they are: another account's run
// of the same id neither takes them nor rounds with them.
// Category: money
// Attack: KIFF-Run is the agent's own word, so account B names account A's run id, or the other way round, to fold its
// seconds into a run it doesn't own
// Refused: each account's seconds stay its own: A's are held, then released with no report; B is charged only its own run
func TestARunsBrowserSecondsStayInTheirAccount(t *testing.T) {
	a, b := newBrowserRig(t), newBrowserRig(t)
	a.calls("run-x", 20, 5, a.from.Add(time.Hour))
	b.report(meter.RunReport{Run: "run-x", CostMicroUSD: halfCredit})
	if tot := b.totals(); tot.Credits != 1 || tot.Held != 0 {
		t.Fatalf("B: credits %d held %d, want 1 and 0", tot.Credits, tot.Held)
	}
	if tot := a.totals(); tot.Credits != 0 || tot.Held != 2 {
		t.Fatalf("A: credits %d held %d, want 0 and 2", tot.Credits, tot.Held)
	}
	b.calls("run-x", 1, 30, b.from.Add(3*time.Hour))
	if tot := b.totals(); tot.Credits != 1 {
		t.Fatalf("B, 0.5 + 0.5: credits %d, want 1", tot.Credits)
	}
	if tot := a.totals(); tot.Credits != 0 || tot.Held != 2 {
		t.Fatalf("A after B's hold: credits %d held %d, want 0 and 2", tot.Credits, tot.Held)
	}
}
