package tenant

import (
	"testing"
	"time"
)

// A store test grant ends by itself: past its until, the account reads as having no plan and no billing source.
func TestAStoreTestGrantEndsByItself(t *testing.T) {
	meta := func(until time.Time) Tenant {
		return Tenant{Metadata: map[string]any{MetadataKeyPlan: "solo", MetadataKeyBillingSource: "apple", MetadataKeyStoreTestUntil: until.Format(time.RFC3339)}}
	}
	live := meta(time.Now().Add(time.Hour))
	if PlanFor(live).Canonical != PlanSolo || BillingSourceOf(live) != BillingApple {
		t.Fatalf("a live grant: %s %s", PlanFor(live).Canonical, BillingSourceOf(live))
	}
	over := meta(time.Now().Add(-time.Minute))
	if PlanFor(over).Canonical != PlanTrial || BillingSourceOf(over) != BillingNone || !StoreTestEnded(over, time.Now()) {
		t.Fatalf("an ended grant: %s %s", PlanFor(over).Canonical, BillingSourceOf(over))
	}
	// A plan another write set since (Stripe's Solo, a contract) isn't governed by the old marker.
	for name, m := range map[string]map[string]any{
		"Solo on kiff.dev": {MetadataKeyPlan: "solo", MetadataKeyBillingSource: "stripe"},
		"Company":          {MetadataKeyPlan: "company"},
	} {
		m[MetadataKeyStoreTestUntil] = time.Now().Add(-time.Minute).Format(time.RFC3339)
		later := Tenant{Metadata: m}
		if StoreTestEnded(later, time.Now()) || PlanFor(later).Canonical == PlanTrial {
			t.Errorf("%s after an ended grant: %s", name, PlanFor(later).Canonical)
		}
	}
	plain := Tenant{Metadata: map[string]any{MetadataKeyPlan: "solo", MetadataKeyBillingSource: "apple"}}
	if PlanFor(plain).Canonical != PlanSolo || StoreTestEnded(plain, time.Now()) {
		t.Fatal("a real Solo read as a test grant")
	}
}
