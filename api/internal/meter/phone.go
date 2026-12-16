package meter

import "time"

// A phone line's month (the phone door's design, §0b condition 7, the
// owner's rule): on the owner's approval of a claim, KIFF holds the line's
// month in credits ({L}) from the balance before it sends the claim. A
// balance that can't pay {L} claims nothing. The hold becomes the charge
// only when the claim succeeds; a claim refused or failed releases it.
const (
	// PhoneHoldBound is how long a hold waits for its claim's answer: past
	// it, the sweep releases it, never charging a line nobody confirmed.
	PhoneHoldBound = 10 * time.Minute
	// PhoneHoldKept is how long a settled hold is kept.
	PhoneHoldKept = 30 * 24 * time.Hour
	// WhyPhoneCredits: the account's credits, open holds taken off, don't
	// pay for the line's month.
	WhyPhoneCredits = "phone_credits"
	// WhyPhoneLine: the line's month is no credits at all, which no line is.
	WhyPhoneLine = "phone_line"
)

// PhoneCap is a line's hold, or why none is made: Short is how many
// credits the balance lacks, for "Add credits to get this line".
type PhoneCap struct {
	HeldCredits int64
	Why         string
	Short       int64
}

// CapPhone works out a line's hold: its whole month, credits, held from
// left (the credits the account may still use, open holds taken off; nil
// where nothing bounds them), or nothing.
func CapPhone(kind BalanceKind, credits int64, left *int64) PhoneCap {
	if kind == BalanceNone || kind == "" {
		return PhoneCap{Why: WhyNoPlan}
	}
	if credits <= 0 {
		return PhoneCap{Why: WhyPhoneLine}
	}
	if left != nil && *left < credits {
		return PhoneCap{Why: WhyPhoneCredits, Short: credits - max(*left, 0)}
	}
	return PhoneCap{HeldCredits: credits}
}

// PhoneCreditsLeft are the credits a line may hold from b, as a hosted
// browser session's are.
func PhoneCreditsLeft(b Balance) *int64 { return VoiceCreditsLeft(b, true) }

// PhoneHold is one claim's hold.
type PhoneHold struct {
	ID, Tenant string
	// Approval is the owner's approval the claim runs on: one hold each.
	// Operation is the claim's operation (its proposal id), whose outcome
	// at the relay settles the hold.
	Approval, Operation string
	// PeriodStart and PeriodEnd are the period it was made in: its credits
	// count there, whenever it settles.
	PeriodStart, PeriodEnd time.Time
	Made                   time.Time
	HeldCredits            int64
	// Settled is when it was settled (nil: open); Charged whether the claim
	// succeeded, so its credits were used.
	Settled *time.Time
	Charged bool
}

// PhoneRunID is the run a charged hold's credits are kept as.
func PhoneRunID(holdID string) string { return "phone:" + holdID }
