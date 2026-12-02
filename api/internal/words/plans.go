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
	// store is "apple" or "google". It tells the owner to change the plan in
	// the tafs app on that store, so it's said only once an app there can.
	BilledBy func(store string) string
	// ManagedBy says which store bills the plan while no app on that store
	// can change a tier yet: managed or cancelled in the store's own
	// subscriptions, never a change the store's page can't make.
	ManagedBy func(store string) string
}

// complete says every line is there.
func (w PlanWords) complete() bool {
	return w.Line != nil && w.NoRollover != "" && w.Upgrade != "" && w.Downgrade != nil && w.BilledBy != nil && w.ManagedBy != nil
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
	// Only what holds in both stores: the App Store starts a new period at an upgrade, Google Play keeps the billing date.
	Upgrade: "Your new monthly credits start now.",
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
	best, bestQ := planWordsEN, 0.0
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
		if v, ok := variantOf(tag); ok {
			if more, ok := PlanWordsMore[string(v)]; ok && more.complete() {
				best, bestQ = more, q
				continue
			}
		}
		primary, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
		if l, ok := known(primary); ok {
			if w, ok := PlanWordsIn[l]; ok && w.complete() {
				best, bestQ = w, q
			} else {
				// A language KIFF has, its plan lines not written yet: English, and no lesser match beats it.
				best, bestQ = planWordsEN, q
			}
		} else if more, ok := PlanWordsMore[primary]; ok && more.complete() {
			best, bestQ = more, q
		}
	}
	return best
}
