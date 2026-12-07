package alert_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/alert"
)

// session_ended goes only to a target that lists it: a target that takes
// every outcome by listing none, or lists others, never gets it.
func TestSessionEndedGoesOnlyToATargetThatListsIt(t *testing.T) {
	every := alert.Target{Enabled: true}
	others := alert.Target{Enabled: true, Outcomes: []string{"owner_required", alert.HoldAnswered}}
	phone := alert.Target{Enabled: true, Outcomes: []string{"owner_required", alert.SessionEnded}}
	if every.Matches("", alert.SessionEnded) || others.Matches("", alert.SessionEnded) {
		t.Fatal("a target that doesn't list session_ended gets it")
	}
	if !phone.Matches("", alert.SessionEnded) {
		t.Fatal("a target that lists session_ended doesn't get it")
	}
}

// A target a phone registered before session_ended existed gets it at start,
// with the list KIFF's start uses.
func TestPostgresStore_OlderPhoneTargetsGetSessionEnded(t *testing.T) {
	pool := requirePostgres(t)
	resetCloudMeta(t, pool)
	if err := alert.ApplySchema(context.Background(), pool); err != nil {
		t.Fatalf("ApplySchema: %v", err)
	}
	tt := provisionTenantRow(t, pool)
	store := alert.NewPostgresStore(pool)
	c := context.Background()
	older := alert.Target{ID: "phone", TenantID: tt.ID, URL: "https://app/v1/kiff/alerts", Enabled: true, CreatedAt: time.Now().UTC(),
		Outcomes: []string{"owner_required", alert.HoldAnswered, alert.HandoffAnswered}}
	if err := store.CreateTarget(c, older); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddPhoneOutcomes(c, []string{"https://app/v1/kiff/alerts"}, alert.PhoneOutcomesAdded); err != nil {
		t.Fatal(err)
	}
	got, _ := store.ListTargets(c, tt.ID)
	if len(got) != 1 || !got[0].Matches("", alert.SessionEnded) {
		t.Fatalf("the older target doesn't take session_ended: %+v", got)
	}
}
