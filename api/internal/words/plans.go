package words

import (
	"strconv"
	"strings"
	"time"
)

// PlanWords are the lines the apps' plan pickers draw under Solo's tiers
// (GET /v1/me/usage, store.plans): KIFF's, so no app writes its own.
type PlanWords struct {
	// Line is a tier's row: "3,000 credits a month".
	Line func(credits int64) string
	// NoRollover is drawn under the list.
	NoRollover string
	// Upgrade is said on a row that would be an upgrade.
	Upgrade string
	// Downgrade is said on a row that would be a downgrade: the tier's name
	// and the renewal it starts at.
	Downgrade func(name string, at time.Time) string
	// BilledBy says which store bills the plan, for an app on the other one:
	// store is "apple" or "google".
	BilledBy func(store string) string
	// ManagedBy says which store bills the plan and that it's managed and
	// cancelled there, for when that store's app can't change it yet: it
	// promises no change of tier. store is "apple" or "google".
	ManagedBy func(store string) string
	// The web checkout's refusals (POST /v1/me/billing/checkout), in the
	// reader's language: SoloInApp is no longer sent (Solo is sold on the web
	// since one offering everywhere), kept until its lines are removed;
	// NotOnSale while Solo Plus and Solo Max aren't on sale; CancelFirst for
	// an account whose plan Stripe already bills; StoreFirst for one a store
	// bills ("apple" or "google").
	SoloInApp, NotOnSale, CancelFirst string
	StoreFirst                        func(store string) string
}

// complete says every line is there.
func (w PlanWords) complete() bool {
	return w.Line != nil && w.NoRollover != "" && w.Upgrade != "" && w.Downgrade != nil && w.BilledBy != nil && w.ManagedBy != nil &&
		w.SoloInApp != "" && w.NotOnSale != "" && w.CancelFirst != "" && w.StoreFirst != nil
}

// PlanWordsIn are the plan words in KIFF's eight languages, and PlanWordsMore
// in the app languages beyond them, by tag (as ReceiptStepsMore). A language
// with none, or with some line missing, reads English's.
var (
	PlanWordsIn   = map[Lang]PlanWords{EN: planWordsEN}
	PlanWordsMore = map[string]PlanWords{}
)

var planWordsEN = PlanWords{
	Line:       func(credits int64) string { return groupedEN(credits) + " credits a month" },
	NoRollover: "Unused monthly credits end with the month. Packs never expire.",
	// Only what holds in both stores: an upgrade starts a new period on the App Store, and on Google Play
	// too, since the offering asks Play for charge_full_price; what was left of the old plan's credits
	// ends with its period, and packs are kept apart from it.
	Upgrade: "Your new monthly credits start now, in place of what's left of your current ones. Packs stay.",
	Downgrade: func(name string, at time.Time) string {
		return "You'll move to " + name + " at your next renewal, on " + at.Format("2 January 2006") + ". Until then you keep your current credits."
	},
	BilledBy: func(store string) string {
		if store == "google" {
			return "Your plan is billed by Google Play. Change it in the tafs app on Android."
		}
		return "Your plan is billed by the App Store. Change it in the tafs app on your iPhone or iPad."
	},
	ManagedBy: func(store string) string {
		if store == "google" {
			return "Your plan is billed by Google Play. Manage or cancel it in your Google Play subscriptions."
		}
		return "Your plan is billed by the App Store. Manage or cancel it in your Apple subscriptions."
	},
	SoloInApp:   "Solo is sold in the tafs app, through the App Store or Google Play.",
	NotOnSale:   "Solo Plus and Solo Max aren't on sale yet.",
	CancelFirst: "Cancel your current plan in the billing portal. Once it ends, choose the new plan here.",
	StoreFirst: func(store string) string {
		if store == "google" {
			return "Google Play bills this account's plan. Change it there, or cancel it in Google Play first to choose a plan here."
		}
		return "Apple bills this account's plan. Change it there, or cancel it with Apple first to choose a plan here."
	},
}

// groupedEN writes n with a comma every three digits: 3000 is "3,000".
func groupedEN(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// PlanWordsFor are the plan words for an Accept-Language header, chosen as
// ReceiptStepsFor chooses; English for a language that has none yet.
func PlanWordsFor(header string) PlanWords {
	return planWordsOf(planTagFor(header, func(tag string) bool { return planWordsOf(tag).complete() }))
}

// planWordsOf are the plan words for a tag planTagFor chose; English for any other.
func planWordsOf(tag string) PlanWords {
	if w, ok := PlanWordsIn[Lang(tag)]; ok && w.complete() {
		return w
	}
	if w, ok := PlanWordsMore[tag]; ok && w.complete() {
		return w
	}
	return planWordsEN
}

// planTagFor is the tag of the language an Accept-Language header reads the
// plan lines in, as ReceiptStepsFor chooses: the tag with the highest q that
// has its lines (has), a regional variant first ("pt-BR"); "en" when none
// has. A language KIFF has whose lines aren't written yet reads English, and
// no lesser match beats it.
func planTagFor(header string, has func(tag string) bool) string {
	best, bestQ := string(EN), 0.0
	for i, part := range strings.Split(header, ",") {
		if i >= 20 {
			break
		}
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			f, err := strconv.ParseFloat(v, 64)
			if err != nil || f > 1 {
				continue
			}
			q = f
		}
		if q <= bestQ {
			continue
		}
		if v, ok := variantOf(tag); ok && has(string(v)) {
			best, bestQ = string(v), q
			continue
		}
		primary, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
		if l, ok := known(primary); ok {
			best, bestQ = string(EN), q
			if has(string(l)) {
				best = string(l)
			}
		} else if has(primary) {
			best, bestQ = primary, q
		}
	}
	return best
}
