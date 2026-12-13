package meter

import (
	"time"

	"github.com/kiff/cloud/api/internal/tenant"
)

// A voice call's minutes. Each Solo plan includes some every period, used
// first; past them a call uses credits for each minute it's open, counted
// by the second and rounded up once per call. Company has none included:
// a call uses credits from its first second.
const (
	// VoiceCreditsPerMinute are the credits a minute of a call uses past
	// the included ones.
	VoiceCreditsPerMinute = 20
	// VoiceSoloSeconds, VoiceSoloPlusSeconds and VoiceSoloMaxSeconds are
	// each Solo tier's included seconds a period. They don't carry over.
	VoiceSoloSeconds     = 10 * 60
	VoiceSoloPlusSeconds = 30 * 60
	VoiceSoloMaxSeconds  = 120 * 60
	// VoiceCallSeconds is the longest a call lasts.
	VoiceCallSeconds = 10 * 60
	// VoiceMinSeconds: a call that couldn't last a minute isn't started
	// (unless less was asked for).
	VoiceMinSeconds = 60
	// VoiceClockGrace is how far a reported count may run past the wall
	// clock since the call opened: a check's own delay.
	VoiceClockGrace = 5 * time.Second
	// VoiceCheckGrace is what a call still open after its last check adds
	// when the sweep settles it: the relay ends a call whose check isn't
	// answered for twice that.
	VoiceCheckGrace = 15 * time.Second
	// VoiceUncheckedSeconds is what an opened call that never had a check
	// settles at, at most (the relay ends such a call by then).
	VoiceUncheckedSeconds = 30
	// VoiceStale is how long an unsettled hold goes without a check (or,
	// before any, since it was made or opened) before the sweep settles it.
	VoiceStale = 90 * time.Second
	// VoiceHoldKept is how long a settled hold, the call's seconds, is
	// kept; VoicePeriodKept how long a period's count of included seconds
	// is, from the period's start.
	VoiceHoldKept   = 30 * 24 * time.Hour
	VoicePeriodKept = 62 * 24 * time.Hour
)

// Why a call doesn't start: the codes a refused hold carries.
const (
	WhyVoiceCredits = "voice_credits"
	WhyVoiceNoPlan  = "no_plan"
	// WhyCompanyLimit is WhyVoiceCredits on a Company account whose calls go
	// past its credits: the monthly spend limit is reached.
	WhyCompanyLimit = "company_limit"
)

// VoiceIncludedSeconds are the included seconds a period on kind's plan,
// at Solo's tier.
func VoiceIncludedSeconds(kind BalanceKind, tier tenant.SoloTier) int64 {
	if kind != BalanceSolo {
		return 0
	}
	switch tenant.CanonicalTier(tier) {
	case tenant.TierPlus:
		return VoiceSoloPlusSeconds
	case tenant.TierMax:
		return VoiceSoloMaxSeconds
	}
	return VoiceSoloSeconds
}

// VoiceCredits are what paid seconds of a call use, rounded up once: a
// call that paid for any second uses at least one credit.
func VoiceCredits(paidSeconds int64) int64 {
	if paidSeconds <= 0 {
		return 0
	}
	return (paidSeconds*VoiceCreditsPerMinute + 59) / 60
}

// voiceSecondsFor are the paid seconds credits buy, rounded down, so
// VoiceCredits of them never passes credits.
func voiceSecondsFor(credits int64) int64 {
	if credits <= 0 {
		return 0
	}
	return credits * 60 / VoiceCreditsPerMinute
}

// VoiceCapIn is what a call's cap is worked out from.
type VoiceCapIn struct {
	Kind BalanceKind
	Tier tenant.SoloTier
	// Want is the longest the call may last by tafs's own rules (the day's
	// minutes left); 0 reads as VoiceCallSeconds.
	Want int64
	// IncludedUsed are the period's included seconds already used or held
	// by open calls.
	IncludedUsed int64
	// CreditsLeft are the credits the account may still use, open holds'
	// already taken off; nil where nothing bounds them.
	CreditsLeft *int64
}

// VoiceCap is a call's hold: the most it may last, of it the included
// seconds, and the credits held for the rest.
type VoiceCap struct {
	MaxSeconds, IncludedSeconds, HeldCredits int64
	// IncludedLeft are the period's included seconds left before this call.
	IncludedLeft int64
	// Why is set when the call doesn't start: WhyVoiceCredits or
	// WhyVoiceNoPlan.
	Why string
}

// VoiceExtendSeconds is the most one extend of an open call's hold adds:
// a few minutes at a time, so a long call never holds more than it may use
// soon, and the settle covers every extend at once.
const VoiceExtendSeconds = 5 * 60

// VoiceExtendMargin is the most a hold may still cover of its call when an
// extend is taken: a new extend comes only as the hold runs low, so the hold
// never runs far ahead of the call.
const VoiceExtendMargin = 2 * 60

// CoveredUntil is when the hold's seconds run out on the wall clock: its
// open, plus its seconds and the clock's grace. The zero time for a hold
// whose call never opened.
func (h VoiceHold) CoveredUntil() time.Time {
	if h.Opened == nil {
		return time.Time{}
	}
	return h.Opened.Add(time.Duration(h.MaxSeconds)*time.Second + VoiceClockGrace)
}

// CapVoice works out a call's cap: the included seconds left first, then
// what the credits pay for, up to Want and VoiceCallSeconds. A call that
// couldn't last VoiceMinSeconds (or Want, when less) doesn't start.
func CapVoice(in VoiceCapIn) VoiceCap {
	if in.Kind == BalanceNone || in.Kind == "" {
		return VoiceCap{Why: WhyVoiceNoPlan}
	}
	want := int64(VoiceCallSeconds)
	if in.Want > 0 && in.Want < want {
		want = in.Want
	}
	c := VoiceCap{IncludedLeft: max(VoiceIncludedSeconds(in.Kind, in.Tier)-max(in.IncludedUsed, 0), 0)}
	c.IncludedSeconds = min(c.IncludedLeft, want)
	paid := want - c.IncludedSeconds
	if in.CreditsLeft != nil {
		paid = min(paid, voiceSecondsFor(*in.CreditsLeft))
	}
	c.MaxSeconds = c.IncludedSeconds + paid
	if c.MaxSeconds < min(int64(VoiceMinSeconds), want) {
		return VoiceCap{IncludedLeft: c.IncludedLeft, Why: WhyVoiceCredits}
	}
	c.HeldCredits = VoiceCredits(paid)
	return c
}

// VoiceCreditsLeft are the credits a call's paid seconds may use from b:
// what's left of the balance; on Company with intoLimit set, also the
// credits before the spend limit (b.LimitCents, the default where none is
// set), less what runs used and open calls hold. It's the same line the
// runs' limit_reached is, rounded down and never below 0, so a limit
// lowered past what's used, or runs that went past it, leave nothing.
func VoiceCreditsLeft(b Balance, intoLimit bool) *int64 {
	if b.Kind != BalanceCompany || !intoLimit {
		return b.Left
	}
	left := max(b.Included+b.LimitCents/CentsPerCredit-(b.Used+b.Held), 0)
	return &left
}

// VoiceHold is one call's hold, made with its voice session.
type VoiceHold struct {
	ID, Tenant string
	// Taf is the call's taf in tafs, Agent its KIFF agent, Subject the
	// person, Session the call's voice session.
	Taf, Agent, Subject, Session string
	// PeriodStart and PeriodEnd are the period it opened in: its included
	// seconds and its credits count there, whenever it ends.
	PeriodStart, PeriodEnd time.Time
	// Made is when it was made, Opened when tafs cloud redeemed its call
	// (nil: never).
	Made   time.Time
	Opened *time.Time
	// MaxSeconds is the call's cap, IncludedSeconds the included part of
	// it, HeldCredits the credits held for the rest.
	MaxSeconds, IncludedSeconds, HeldCredits int64
	// LastSeconds is the last check's count, LastCheck when (nil: none).
	LastSeconds int64
	LastCheck   *time.Time
	// Settled is when it was settled (nil: open), Seconds and Credits what
	// the call used.
	Settled          *time.Time
	Seconds, Credits int64
}

// clockSeconds are the seconds since the call opened at now, plus grace:
// what no count may pass. 0 before it opened.
func (h VoiceHold) clockSeconds(now time.Time, grace time.Duration) int64 {
	if h.Opened == nil {
		return 0
	}
	return max(int64(now.Sub(*h.Opened)/time.Second)+int64(grace/time.Second), 0)
}

// Counted is what a reported count of seconds stands as at now: within the
// cap, and never past the wall clock since the call opened.
func (h VoiceHold) Counted(seconds int64, now time.Time) int64 {
	return max(min(seconds, h.MaxSeconds, h.clockSeconds(now, VoiceClockGrace)), 0)
}

// SweptSeconds is what an abandoned hold settles at, at now: 0 if its call
// never opened; else the last check plus VoiceCheckGrace, or
// VoiceUncheckedSeconds with no check, never past the wall clock since it
// opened or the cap.
func (h VoiceHold) SweptSeconds(now time.Time) int64 {
	if h.Opened == nil {
		return 0
	}
	s := int64(VoiceUncheckedSeconds)
	if h.LastCheck != nil {
		s = h.LastSeconds + int64(VoiceCheckGrace/time.Second)
	}
	return max(min(s, h.MaxSeconds, h.clockSeconds(now, 0)), 0)
}

// VoiceUse is how a settled call's seconds split: the included ones, those
// paid in credits, and the credits.
type VoiceUse struct {
	Seconds, Included, Paid, Credits int64
}

// UseOf is how seconds (already counted) split on h.
func (h VoiceHold) UseOf(seconds int64) VoiceUse {
	u := VoiceUse{Seconds: max(seconds, 0)}
	u.Included = min(u.Seconds, h.IncludedSeconds)
	u.Paid = u.Seconds - u.Included
	u.Credits = min(VoiceCredits(u.Paid), h.HeldCredits)
	return u
}
