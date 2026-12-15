package meter_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/meter"
)

func ptr(n int64) *int64 { return &n }

// Invariant: a browser session's minutes use one credit each, counted by the second and rounded up once per session.
// Category: accounting
// Attack: none; a session of 61 seconds charged as one minute, or one of 0 seconds charged at all
// Refused: nothing; 0 seconds use 0 credits, 1 to 60 use 1, 61 use 2
func TestBrowserSecondsAreChargedByTheMinuteRoundedUpOnce(t *testing.T) {
	for secs, want := range map[int64]int64{0: 0, -5: 0, 1: 1, 60: 1, 61: 2, 300: 5, 600: 10} {
		if got := meter.BrowserCredits(secs); got != want {
			t.Errorf("%d seconds: %d credits, want %d", secs, got, want)
		}
	}
	if meter.BrowserCreditsPerMinute != 1 {
		t.Fatalf("the owner's rate is 1 credit a browser minute: %d", meter.BrowserCreditsPerMinute)
	}
}

// Invariant: a session's hold is its whole bound or nothing: it starts only when the account's credits pay for its longest lease.
// Category: accounting
// Attack: start a 10-minute session on credits for 3 minutes, hoping it runs on credit; or ask for a bound past the longest lease
// Refused: the hold is refused with no seconds and no credits held; a bound past 10 minutes, or none, is refused as invalid
func TestABrowserHoldIsItsWholeBoundOrNothing(t *testing.T) {
	c := meter.CapBrowser(meter.BrowserCapIn{Kind: meter.BalanceSolo, Bound: 300, CreditsLeft: ptr(5)})
	if c.Why != "" || c.Seconds != 300 || c.HeldCredits != 5 {
		t.Fatalf("5 credits for a 5-minute bound: %+v", c)
	}
	c = meter.CapBrowser(meter.BrowserCapIn{Kind: meter.BalanceSolo, Bound: 600, CreditsLeft: ptr(3)})
	if c.Why != meter.WhyBrowserCredits || c.Seconds != 0 || c.HeldCredits != 0 {
		t.Fatalf("3 credits for a 10-minute bound: %+v", c)
	}
	if c := meter.CapBrowser(meter.BrowserCapIn{Kind: meter.BalanceNone, Bound: 60}); c.Why != meter.WhyNoPlan {
		t.Fatalf("no plan: %+v", c)
	}
	if c := meter.CapBrowser(meter.BrowserCapIn{Kind: meter.BalanceUnbounded, Bound: 600}); c.Why != "" || c.HeldCredits != 10 {
		t.Fatalf("unbounded: %+v", c)
	}
	for _, bound := range []int64{0, -1, meter.BrowserMaxSeconds + 1} {
		if c := meter.CapBrowser(meter.BrowserCapIn{Kind: meter.BalanceSolo, Bound: bound, CreditsLeft: ptr(100)}); c.Why != meter.WhyBrowserBound {
			t.Errorf("bound %d: %+v", bound, c)
		}
	}
}

// Invariant: a session joins the line only when the credits left (running holds already out of them) pay for it and for every session of the account already waiting, each rounded as its own.
// Category: accounting
// Attack: an account with credits for one session asks for many at once, each checked alone against the same credits
// Refused: the check fails once the waiting sessions and this one together need more than is left
func TestABrowserCheckCountsTheSessionsAlreadyWaiting(t *testing.T) {
	left := ptr(10)
	if !meter.CheckBrowser(meter.BalanceSolo, []int64{300}, left) {
		t.Fatal("one 5-minute session on 10 credits")
	}
	if !meter.CheckBrowser(meter.BalanceSolo, []int64{300, 300}, left) {
		t.Fatal("this and one waiting, 10 credits for 10")
	}
	if meter.CheckBrowser(meter.BalanceSolo, []int64{300, 300, 60}, left) {
		t.Fatal("a third session past the credits passed the check")
	}
	// Each session is rounded on its own: two of 61 seconds need 4, not 3.
	if meter.CheckBrowser(meter.BalanceSolo, []int64{61, 61}, ptr(3)) {
		t.Fatal("rounded once across sessions, not per session")
	}
	if meter.CheckBrowser(meter.BalanceNone, []int64{60}, nil) {
		t.Fatal("no plan passed the check")
	}
	if !meter.CheckBrowser(meter.BalanceUnbounded, []int64{600, 600}, nil) {
		t.Fatal("unbounded")
	}
	if meter.CheckBrowser(meter.BalanceSolo, []int64{meter.BrowserMaxSeconds + 1}, ptr(100)) {
		t.Fatal("a bound past the longest lease passed the check")
	}
}

// Invariant: a settled session uses its seconds from lease to close, never past its bound or the wall clock since its hold, and never more credits than were held.
// Category: accounting
// Attack: a close that reports more seconds than the session could have run, or a negative count
// Refused: the count is held to the bound and to the clock since the hold was made, plus its grace; below 0 reads as 0
func TestABrowserSettleIsHeldToItsBoundAndTheClock(t *testing.T) {
	made := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	h := meter.BrowserHold{Made: made, Seconds: 300, HeldCredits: 5}
	if got := h.Counted(90, made.Add(95*time.Second)); got != 90 {
		t.Fatalf("90 seconds closed at 95: %d", got)
	}
	if got := h.Counted(600, made.Add(10*time.Minute)); got != 300 {
		t.Fatalf("past the bound: %d", got)
	}
	if got := h.Counted(200, made.Add(60*time.Second)); got != 60+int64(meter.BrowserClockGrace/time.Second) {
		t.Fatalf("past the clock: %d", got)
	}
	if got := h.Counted(-3, made.Add(time.Minute)); got != 0 {
		t.Fatalf("negative: %d", got)
	}
	if u := h.UseOf(61); u.Seconds != 61 || u.Credits != 2 {
		t.Fatalf("61 seconds: %+v", u)
	}
	if u := h.UseOf(300); u.Credits != 5 {
		t.Fatalf("the whole bound: %+v", u)
	}
}

// Invariant: a hold no close settles is settled to its whole bound once its lease has ended, never to zero and never kept open past it.
// Category: accounting
// Attack: planque stops mid-session so no close comes, and the session's time is never charged
// Refused: the sweep settles it at its full bound and its held credits, once its end plus the grace has passed; before that it isn't swept
func TestAnUnsettledBrowserHoldSettlesToItsBound(t *testing.T) {
	made := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	// The grace is a minute: planque's close may be that late, and no hold
	// stays open longer.
	if meter.BrowserSweepGrace != 60*time.Second {
		t.Fatalf("the sweep's grace is %v, want 60s", meter.BrowserSweepGrace)
	}
	h := meter.BrowserHold{Made: made, Seconds: 300, HeldCredits: 5}
	if h.Abandoned(made.Add(300 * time.Second)) {
		t.Fatal("swept at its end, before the grace")
	}
	if h.Abandoned(made.Add(330 * time.Second)) {
		t.Fatal("swept 30 seconds past its end, inside the grace")
	}
	if !h.Abandoned(made.Add(300*time.Second + meter.BrowserSweepGrace + time.Second)) {
		t.Fatal("not swept past its end and the grace")
	}
	if u := h.UseOf(h.Seconds); u.Seconds != 300 || u.Credits != 5 {
		t.Fatalf("swept: %+v", u)
	}
	settled := made.Add(time.Minute)
	h.Settled = &settled
	if h.Abandoned(made.Add(time.Hour)) {
		t.Fatal("a settled hold was swept")
	}
}
