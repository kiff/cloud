package words

import "strings"

// The keys of GET /v1/offering's lines in KIFF's catalog. A plan's who-line
// is OfferWho + its offering id ("plans.who_solo_plus"); the apps read the
// keys of who and badge as ids, for tests.
const (
	OfferPerMonth       = "plans.per_month"
	OfferPerMonthVAT    = "plans.per_month_vat"
	OfferBadgeNew       = "plans.badge_new"
	OfferBadgeBestValue = "plans.badge_best_value"
	OfferWho            = "plans.who_"
	OfferRenewsAppStore = "plans.renews_app_store"
	OfferRenewsGoogle   = "plans.renews_google_play"
	OfferRenewsWeb      = "plans.renews_web"
	OfferPackLine       = "plans.pack_line"
	OfferIncCredits     = "plans.included_credits"
	OfferIncCoach       = "plans.included_coach"
	OfferIncFree        = "plans.included_free"
	OfferIncPacks       = "plans.included_packs"
	OfferPacksTitle     = "plans.packs_title"
	OfferPacksSub       = "plans.packs_sub"
	OfferNone           = "plans.none"
	OfferNotSold        = "plans.not_sold"
	OfferPacksNeedSolo  = "plans.packs_need_solo"
)

// offeringKeys are every line a language's offering words have.
var offeringKeys = []string{OfferPerMonth, OfferPerMonthVAT, OfferBadgeNew, OfferBadgeBestValue,
	OfferWho + "solo", OfferWho + "solo_plus", OfferWho + "solo_max", OfferRenewsAppStore, OfferRenewsGoogle, OfferRenewsWeb,
	OfferPackLine, OfferIncCredits, OfferIncCoach, OfferIncFree, OfferIncPacks, OfferPacksTitle, OfferPacksSub,
	OfferNone, OfferNotSold, OfferPacksNeedSolo}

// offeringEN are the offering lines in English, word for word the apps'
// contracts for GET /v1/offering.
var offeringEN = map[string]string{
	OfferPerMonthVAT:       "a month, VAT included",
	OfferBadgeNew:          "New",
	OfferBadgeBestValue:    "Best value",
	OfferWho + "solo":      "For one person getting started: a few tafs that run now and then.",
	OfferWho + "solo_plus": "For one person whose tafs run every day.",
	OfferWho + "solo_max":  "For one person with many tafs that run all day.",
	OfferRenewsAppStore:    "Renews monthly until you cancel in your App Store subscriptions. Unused credits don't roll over; packs never expire.",
	OfferRenewsGoogle:      "Renews monthly until you cancel in your Google Play subscriptions. Unused credits don't roll over; packs never expire.",
	OfferRenewsWeb:         "Renews monthly until you cancel in kiff.dev's billing portal. Unused credits don't roll over; packs never expire.",
	OfferPerMonth:          "a month",
	OfferPackLine:          "{n} credits",
	OfferIncCredits:        "{n} credits a month for your tafs' runs",
	OfferIncCoach:          "Coach, to set up about 4 new jobs a month",
	OfferIncFree:           "A run that fails on our side, and a trial of a new version, use no credits",
	OfferIncPacks:          "Packs of credits on top, when a month runs out",
	OfferPacksTitle:        "Packs of credits",
	OfferPacksSub:          "For when a month runs out, on any Solo plan. Packs never expire.",
	OfferNone:              "Nothing can be bought here right now. Your plan and credits keep working.",
	OfferNotSold:           "This plan isn't sold here right now.",
	OfferPacksNeedSolo:     "Packs of credits go with a Solo plan. Choose one first.",
}

// OfferingWords are GET /v1/offering's lines in one language: the plan
// words (Plan), and the offering's own lines by catalog key.
type OfferingWords struct {
	// Tag is the language they're in, as PlanWordsFor chose it: "en",
	// "de", "pt-BR", "zh".
	Tag  string
	Plan PlanWords

	lines  map[string]string
	number func(int64) string
}

// Line is the line key names; "" for a key the catalog doesn't have.
func (o OfferingWords) Line(key string) string { return o.lines[key] }

// Count is the line key names with {n} as n credits, written as the
// language's plan lines write a number ("3,000", "3 000", "৩,০০০").
func (o OfferingWords) Count(key string, n int64) string {
	return strings.ReplaceAll(o.lines[key], "{n}", o.number(n))
}

// offeringOf are the offering words for tag, and whether it has all of them.
func offeringOf(tag string) (OfferingWords, bool) {
	if tag == string(EN) {
		return OfferingWords{Tag: tag, Plan: planWordsEN, lines: offeringEN, number: groupedEN}, true
	}
	lines := offeringLines[tag]
	for _, k := range offeringKeys {
		if lines[k] == "" {
			return OfferingWords{}, false
		}
	}
	plan := planWordsOf(tag)
	if !plan.complete() {
		return OfferingWords{}, false
	}
	o := OfferingWords{Tag: tag, Plan: plan, lines: lines}
	if p, ok := planLangsIn[Lang(tag)]; ok {
		o.number = p.number
	} else if p, ok := planLangsMore[tag]; ok {
		o.number = p.number
	} else {
		return OfferingWords{}, false
	}
	return o, true
}

// OfferingWordsFor are the offering words for an Accept-Language header (or
// a bare tag, as ?lang= sends it), chosen as PlanWordsFor chooses among the
// languages that have all of them; English for any other.
func OfferingWordsFor(header string) OfferingWords {
	o, _ := offeringOf(planTagFor(header, func(tag string) bool {
		_, ok := offeringOf(tag)
		return ok
	}))
	if o.lines == nil {
		o, _ = offeringOf(string(EN))
	}
	return o
}
