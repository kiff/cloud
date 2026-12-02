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
	// MetadataKeySoloTierBefore and MetadataKeySoloTierSince are the tier
	// before the last change, and when the period of the new one starts
	// (RFC 3339): a period that ended by then keeps the tier it was billed
	// at, when its runs are settled after the change.
	MetadataKeySoloTierBefore = "solo_tier_before"
	MetadataKeySoloTierSince  = "solo_tier_since"
)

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

// SoloTierIn is the tier t was billed at in the period that ends at to: the
// tier before the last change for a period that ended by the time the new
// one started, else the tier now.
func SoloTierIn(t Tenant, to time.Time) SoloTier {
	if since, ok := metaTime(t.Metadata, MetadataKeySoloTierSince); ok && !to.After(since) {
		s, _ := t.Metadata[MetadataKeySoloTierBefore].(string)
		return CanonicalTier(SoloTier(s))
	}
	return SoloTierOf(t)
}
