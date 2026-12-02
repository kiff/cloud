package handlers

import (
	"context"
	"time"

	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

// storeViewPlan is one of Solo's tiers as the apps' plan pickers draw it
// (store.plans): its credits, its store products, and, relative to the tier
// that bills the account now, what buying it would be. No prices: the stores
// show them.
type storeViewPlan struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Line    string `json:"line"`
	Credits int64  `json:"credits"`
	// AppleProduct and GoogleProduct are absent where that store doesn't
	// sell the tier: an app drops a row it can't buy.
	AppleProduct  string `json:"apple_product,omitempty"`
	GoogleProduct string `json:"google_product,omitempty"`
	// Current is the tier that bills the account now; none is with no plan.
	Current bool `json:"current"`
	// Change is "upgrade" or "downgrade" from the current tier; absent on
	// the current row, with no plan (a first purchase), and while the store
	// that bills the plan has no app that can change it (tier_changes_*).
	// ChangeNote says what happens, in KIFF's words.
	Change     string `json:"change,omitempty"`
	ChangeNote string `json:"change_note,omitempty"`
	// GoogleReplacement is the Play replacement mode the Android app passes
	// as given: charge_full_price for an upgrade (a full new paid period
	// now, the old plan's value as extra time, as an App Store upgrade;
	// never a proration, which charges only part of the period whose full
	// credits the new tier gives), deferred for a downgrade (at the next
	// renewal). Absent wherever Change is.
	GoogleReplacement string `json:"google_replacement,omitempty"`
}

// storeViewPlanWords are the lines drawn with the list: under it, and, when
// a store bills the plan, which one, for an app on the other store to show
// instead of a Buy.
type storeViewPlanWords struct {
	NoRollover      string `json:"no_rollover"`
	BilledElsewhere string `json:"billed_elsewhere,omitempty"`
}

// tierRank orders the tiers: Solo, Plus, Max.
func tierRank(t tenant.SoloTier) int {
	switch tenant.CanonicalTier(t) {
	case tenant.TierPlus:
		return 1
	case tenant.TierMax:
		return 2
	}
	return 0
}

// WithTiers sells Solo's heavier tiers while on says the solo_tiers switch is
// on: store.plans lists them. Nil, or off: Solo alone.
func (h *MeterUsageHandler) WithTiers(on func(ctx context.Context) bool) *MeterUsageHandler {
	h.tiersOn = on
	return h
}

// WithTierChanges says, by store ("apple", "google"), whether an app on that
// store can change a tier (the tier_changes_apple and tier_changes_google
// switches). Nil, or off: a plan that store bills is told to be managed in
// the store's own subscriptions, and its rows carry no change note.
func (h *MeterUsageHandler) WithTierChanges(on func(ctx context.Context, store string) bool) *MeterUsageHandler {
	h.tierChanges = on
	return h
}

// changesIn says an app on store can change a tier now.
func (h *MeterUsageHandler) changesIn(ctx context.Context, store string) bool {
	return store != "" && h.tierChanges != nil && h.tierChanges(ctx, store)
}

// addPlans lists Solo's tiers in resp.Store, in the language of lang (an
// Accept-Language header), for t at now.
func (h *MeterUsageHandler) addPlans(ctx context.Context, lang string, t tenant.Tenant, now time.Time, resp *usageResponse) {
	if resp.Store == nil {
		return
	}
	w := words.PlanWordsFor(lang)
	solo := tenant.PlanFor(t).Canonical == tenant.PlanSolo
	cur := tenant.SoloTierOf(t)
	_, renews := tenant.Period(t, now)
	// The renewal date in the account's own zone: near midnight UTC, the date its owner reads would otherwise be the day before
	// or after.
	if loc, err := time.LoadLocation(tenant.TimeZoneFor(t)); err == nil {
		renews = renews.In(loc)
	}
	rows := []storeViewPlan{{ID: string(tenant.TierSolo), Name: "Solo", Credits: meter.SoloIncluded(tenant.TierSolo),
		AppleProduct: h.catalog.Solo.AppleProduct, GoogleProduct: h.catalog.Solo.GoogleProduct}}
	on := h.tiersOn != nil && h.tiersOn(ctx)
	// The store that bills the plan, and whether an app on it can change a tier: until one can, no row offers a change
	// or says what one would do (no app could make it), and the plan is managed in the store's own subscriptions.
	billing := ""
	switch tenant.BillingSourceOf(t) {
	case tenant.BillingApple:
		billing = "apple"
	case tenant.BillingGoogle:
		billing = "google"
	}
	notes := billing == "" || h.changesIn(ctx, billing)
	for _, tr := range h.catalog.Tiers {
		id := tenant.CanonicalTier(tenant.SoloTier(tr.ID))
		// While the tiers aren't sold, only the tier an account already has is listed: its own row, marked current.
		if on || (solo && id == cur) {
			rows = append(rows, storeViewPlan{ID: string(id), Name: tr.Name, Credits: meter.SoloIncluded(id),
				AppleProduct: tr.AppleProduct, GoogleProduct: tr.GoogleProduct})
		}
	}
	for i := range rows {
		r := &rows[i]
		r.Line = w.Line(r.Credits)
		if !h.google {
			r.GoogleProduct = ""
		}
		if !solo {
			continue
		}
		switch d := tierRank(tenant.SoloTier(r.ID)) - tierRank(cur); {
		case d == 0:
			r.Current = true
		case d > 0:
			r.Change, r.ChangeNote, r.GoogleReplacement = "upgrade", w.Upgrade, "charge_full_price"
		default:
			r.Change, r.ChangeNote, r.GoogleReplacement = "downgrade", w.Downgrade(r.Name, renews), "deferred"
		}
		if !notes {
			// The switch alone decides whether an app offers a change: off, a row carries none to offer.
			r.Change, r.ChangeNote, r.GoogleReplacement = "", "", ""
		}
	}
	resp.Store.Plans = rows
	resp.Store.PlansWords = &storeViewPlanWords{NoRollover: w.NoRollover}
	if billing != "" {
		if h.changesIn(ctx, billing) {
			resp.Store.PlansWords.BilledElsewhere = w.BilledBy(billing)
		} else {
			resp.Store.PlansWords.BilledElsewhere = w.ManagedBy(billing)
		}
	}
}
