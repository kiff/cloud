package meter

import "time"

// A hosted browser session's minutes (planque's browser scale-out design,
// section 8): no plan includes any. A session uses credits for each minute
// from its lease to its close, counted by the second: a run's sessions are
// rounded up once with the run's AI credits (RunCredits), and a session in
// no run once on its own. When planque takes a session's leases it holds the session's
// longest lease against the account, the whole of it or nothing; the close
// settles the hold to what the session used.
const (
	// BrowserCreditsPerMinute are the credits a minute of a session uses:
	// the owner's rate.
	BrowserCreditsPerMinute = 1
	// BrowserMaxSeconds is the longest lease planque gives a session (a
	// sign-in view, or a send handed to the person): no hold is for more.
	BrowserMaxSeconds = 10 * 60
	// BrowserClockGrace is how far a close's count may run past the wall
	// clock since the hold was made: the close's own delay.
	BrowserClockGrace = 5 * time.Second
	// BrowserSweepGrace is how long past its bound an unsettled hold waits
	// for its close before the sweep settles it to its bound.
	BrowserSweepGrace = 60 * time.Second
	// BrowserHoldKept is how long a settled hold is kept.
	BrowserHoldKept = 30 * 24 * time.Hour
)

// Why a session doesn't start: the codes a refused hold or check carries.
const (
	// WhyBrowserCredits: the account's credits don't pay for the session's
	// bound (with those already waiting, for a check).
	WhyBrowserCredits = "browser_credits"
	// WhyBrowserBound: the bound asked for is none, or past BrowserMaxSeconds.
	WhyBrowserBound = "browser_bound"
)

// BrowserCredits are what seconds of a session use, rounded up once: a
// session that ran any second uses at least one credit.
func BrowserCredits(seconds int64) int64 {
	if seconds <= 0 {
		return 0
	}
	return (seconds*BrowserCreditsPerMinute + 59) / 60
}

// RunCredits are what a run uses: its counted AI cost (millionths of a US
// dollar, 0 when its AI is free) and its browser seconds, rounded up once
// together, the owner's rate: never a credit per session or per call.
func RunCredits(costMicroUSD, browserSeconds int64) int64 {
	den := int64(1_000_000 * usdPerEURHundredths)
	num := max(costMicroUSD, 0)*100*100*CreditMultiplier + max(browserSeconds, 0)*BrowserCreditsPerMinute*(den/60)
	return (num + den - 1) / den
}

// BrowserCapIn is what a session's hold is worked out from.
type BrowserCapIn struct {
	Kind BalanceKind
	// Bound is the session's longest lease, in seconds, as planque sets it
	// by kind.
	Bound int64
	// CreditsLeft are the credits the account may still use, open holds'
	// (voice's and the browser's) already taken off; nil where nothing
	// bounds them.
	CreditsLeft *int64
}

// BrowserCap is a session's hold: its bound and the credits held for it,
// or why none is made.
type BrowserCap struct {
	Seconds, HeldCredits int64
	Why                  string
}

// CapBrowser works out a session's hold: its whole bound, held in credits,
// or nothing. A session never starts on credits for part of its lease.
func CapBrowser(in BrowserCapIn) BrowserCap {
	if in.Kind == BalanceNone || in.Kind == "" {
		return BrowserCap{Why: WhyNoPlan}
	}
	if in.Bound <= 0 || in.Bound > BrowserMaxSeconds {
		return BrowserCap{Why: WhyBrowserBound}
	}
	need := BrowserCredits(in.Bound)
	if in.CreditsLeft != nil && *in.CreditsLeft < need {
		return BrowserCap{Why: WhyBrowserCredits}
	}
	return BrowserCap{Seconds: in.Bound, HeldCredits: need}
}

// CheckBrowser says whether a session may join the line: the credits left
// (running sessions' holds already taken off, so none is counted twice) pay
// for its bound and for each of the account's sessions already waiting,
// each rounded as its own session. bounds are this session's and the
// waiting ones'. Nothing is held.
func CheckBrowser(kind BalanceKind, bounds []int64, left *int64) bool {
	if kind == BalanceNone || kind == "" || len(bounds) == 0 {
		return false
	}
	var need int64
	for _, b := range bounds {
		if b <= 0 || b > BrowserMaxSeconds {
			return false
		}
		need += BrowserCredits(b)
	}
	return left == nil || *left >= need
}

// BrowserCreditsLeft are the credits a session may hold from b: what's left
// of the balance on Solo; on Company, the credits before the spend limit, as
// a run's are, less what runs used and open holds hold. Nil where nothing
// bounds it.
func BrowserCreditsLeft(b Balance) *int64 {
	return VoiceCreditsLeft(b, true)
}

// BrowserHold is one hosted browser session's hold.
type BrowserHold struct {
	ID, Tenant string
	// Session is planque's session the hold is for.
	Session string
	// Run is the run the session's call was made in, as KIFF signed it
	// into the call's permit, or "" for a session in no run (a sign-in
	// view). A run's sessions are charged together, rounded once with its
	// AI credits (RunCredits); a session in no run is rounded on its own.
	Run string
	// PeriodStart and PeriodEnd are the period it was made in: its credits
	// count there, whenever it settles.
	PeriodStart, PeriodEnd time.Time
	// Made is when it was made, at the session's lease.
	Made time.Time
	// Seconds is the session's bound, HeldCredits what's held for it.
	Seconds, HeldCredits int64
	// Settled is when it was settled (nil: open); Used and Credits what the
	// session used.
	Settled       *time.Time
	Used, Credits int64
}

// Ends is when the hold's bound runs out: its lease's end.
func (h BrowserHold) Ends() time.Time {
	return h.Made.Add(time.Duration(h.Seconds) * time.Second)
}

// Counted is what a close's count of seconds stands as at now: within the
// bound, and never past the wall clock since the hold was made, plus the
// close's grace; below 0 reads as 0.
func (h BrowserHold) Counted(seconds int64, now time.Time) int64 {
	clock := max(int64(now.Sub(h.Made)/time.Second)+int64(BrowserClockGrace/time.Second), 0)
	return max(min(seconds, h.Seconds, clock), 0)
}

// Abandoned says the hold is still open past its end and the sweep's grace:
// no close came, so the sweep settles it to its whole bound.
func (h BrowserHold) Abandoned(now time.Time) bool {
	return h.Settled == nil && now.After(h.Ends().Add(BrowserSweepGrace))
}

// BrowserUse is what a settled session used.
type BrowserUse struct {
	Seconds, Credits int64
}

// UseOf is what seconds (already counted) use on h: never more credits than
// were held.
func (h BrowserHold) UseOf(seconds int64) BrowserUse {
	s := max(seconds, 0)
	return BrowserUse{Seconds: s, Credits: min(BrowserCredits(s), h.HeldCredits)}
}
