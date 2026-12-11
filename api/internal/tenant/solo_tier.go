package tenant

import "time"

// SoloTier is how many credits a Solo plan includes each period: Solo
// itself, Solo Plus or Solo Max. The plan stays PlanSolo whatever the tier,
// so every rule that reads the plan holds for the three alike; only the
// credits differ (meter.SoloIncluded).
type SoloTier string

const (
	// TierSolo is Solo itself, and every value that isn't one of the
	// others: a typo never gives more credits.
	TierSolo SoloTier = "solo"
	TierPlus SoloTier = "plus"
	TierMax  SoloTier = "max"
)

// Tenant metadata for the tier, written by the store processors with the
// plan, from the product of the subscription that bills the account: never
// by an app or a person.
const (
	// MetadataKeySoloTier is the tier billed now: absent (or "solo") for
	// Solo, "plus" or "max".
	MetadataKeySoloTier = "solo_tier"
	// MetadataKeySoloTierHistory are the tiers before the changes, oldest
	// first, each with when the period that replaced it started: a list of
	// {"tier", "until"} (RFC 3339). A period that ended by an entry's until,
	// and after the one before, was billed at its tier: its runs, settled
	// after a change (or two in one period), are settled at it.
	MetadataKeySoloTierHistory = "solo_tier_history"
	// MetadataKeySoloTierNext is a change of tier the store has scheduled for the renewal: {"tier", "at", "source"}
	// ("at" RFC 3339, "source" the BillingSource of the store that scheduled it), from the store's own record of the
	// renewal (a downgrade chosen in the period). Absent with none.
	MetadataKeySoloTierNext = "solo_tier_next"
)

// SoloTierNext is the tier t moves to at its renewal, and when, as the store scheduled it: false with none, once
// that renewal is past (its own transaction then says the tier), or once another source bills t (a reset, then a
// plan on kiff.dev): only the store that scheduled a change renews the account into it.
func SoloTierNext(t Tenant, now time.Time) (SoloTier, time.Time, bool) {
	m, ok := t.Metadata[MetadataKeySoloTierNext].(map[string]any)
	if !ok {
		return "", time.Time{}, false
	}
	tier, _ := m["tier"].(string)
	source, _ := m["source"].(string)
	at, ok := metaTime(m, "at")
	if !ok || tier == "" || !at.After(now) || source == "" || BillingSource(source) != BillingSourceOf(t) {
		return "", time.Time{}, false
	}
	return CanonicalTier(SoloTier(tier)), at, true
}

// SoloTierHistoryKept is how many changes the history keeps: the periods
// still settled after a change are the current one and the one before.
const SoloTierHistoryKept = 12

// CanonicalTier is t as a tier: plus or max, else Solo.
func CanonicalTier(t SoloTier) SoloTier {
	switch t {
	case TierPlus, TierMax:
		return t
	}
	return TierSolo
}

// SoloTierOf is the tier t is billed at now.
func SoloTierOf(t Tenant) SoloTier {
	s, _ := t.Metadata[MetadataKeySoloTier].(string)
	return CanonicalTier(SoloTier(s))
}

// SoloTierChange is one entry of the history: the tier billed for the
// periods that ended by Until.
type SoloTierChange struct {
	Tier  SoloTier
	Until time.Time
}

// SoloTierHistory is t's history, oldest first; entries that don't read are
// left out.
func SoloTierHistory(t Tenant) []SoloTierChange {
	var out []SoloTierChange
	add := func(m map[string]any) {
		tier, _ := m["tier"].(string)
		until, ok := metaTime(m, "until")
		if ok {
			out = append(out, SoloTierChange{Tier: CanonicalTier(SoloTier(tier)), Until: until})
		}
	}
	switch h := t.Metadata[MetadataKeySoloTierHistory].(type) {
	case []any:
		for _, e := range h {
			if m, ok := e.(map[string]any); ok {
				add(m)
			}
		}
	case []map[string]any:
		for _, m := range h {
			add(m)
		}
	}
	return out
}

// WithSoloTierChange is t's history with a change from was, whose last
// period ended when the new tier's started (since), appended: as it's
// written, the last SoloTierHistoryKept.
func WithSoloTierChange(t Tenant, was SoloTier, since time.Time) []any {
	h := SoloTierHistory(t)
	h = append(h, SoloTierChange{Tier: CanonicalTier(was), Until: since})
	if len(h) > SoloTierHistoryKept {
		h = h[len(h)-SoloTierHistoryKept:]
	}
	out := make([]any, 0, len(h))
	for _, c := range h {
		out = append(out, map[string]any{"tier": string(c.Tier), "until": c.Until.UTC().Format(time.RFC3339)})
	}
	return out
}

// SoloTierIn is the tier t was billed at in the period that ends at to: the
// first change whose until the period ended by, else the tier now.
func SoloTierIn(t Tenant, to time.Time) SoloTier {
	for _, c := range SoloTierHistory(t) {
		if !to.After(c.Until) {
			return c.Tier
		}
	}
	return SoloTierOf(t)
}
