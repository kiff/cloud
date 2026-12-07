package alert_test

import (
	"context"
	"errors"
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

// unreadableTargets is a target store that can't be read.
type unreadableTargets struct{ *alert.MemoryStore }

func (unreadableTargets) ListTargets(context.Context, string) ([]alert.Target, error) {
	return nil, errors.New("database unavailable")
}

// refusingRetries is a retry queue that refuses every retry.
type refusingRetries struct{ *alert.MemoryRetryStore }

func (refusingRetries) ScheduleRetry(context.Context, alert.Retry) error {
	return errors.New("database unavailable")
}

// Deliver says when an event reached neither a target that takes it nor the
// retry queue, so a caller that marks what it sent can send it again.
func TestDeliverSaysWhenAnEventWasntHandedOn(t *testing.T) {
	t.Parallel()
	ev := alert.Event{TenantID: "T", EntityID: "sess_1", EntityType: "session", Outcome: alert.SessionEnded,
		EventID: "session-ended:sess_1", Session: &alert.Session{ID: "sess_1", Subject: "ana"}}
	targets := alert.NewMemoryStore()
	_ = targets.CreateTarget(context.Background(), alert.Target{ID: "t-phone", TenantID: "T", URL: "https://h/phone",
		Outcomes: []string{alert.SessionEnded}, Enabled: true})
	down := &flakySink{fail: -1, err: errors.New("connection refused")}

	if err := alert.NewDispatcher(unreadableTargets{targets}, &flakySink{}).Deliver(ev); err == nil {
		t.Error("targets that can't be read: delivered")
	}
	if err := alert.NewDispatcher(targets, down).Deliver(ev); err == nil {
		t.Error("a failed send with no retry queue: delivered")
	}
	retries := alert.NewMemoryRetryStore(targets)
	if err := alert.NewDispatcher(targets, down, alert.WithRetries(retries)).Deliver(ev); err != nil {
		t.Errorf("a failed send queued to be sent again: %v", err)
	}
	if err := alert.NewDispatcher(targets, down, alert.WithRetries(refusingRetries{retries})).Deliver(ev); err == nil {
		t.Error("a failed send the retry queue refused: delivered")
	}
	if err := alert.NewDispatcher(targets, &flakySink{}).Deliver(ev); err != nil {
		t.Errorf("a send that went through: %v", err)
	}
	if err := alert.NewDispatcher(alert.NewMemoryStore(), down).Deliver(ev); err != nil {
		t.Errorf("an account with no target that takes it: %v", err)
	}
}
