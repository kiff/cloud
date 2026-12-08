package handlers_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
)

// sessionAlerts records the alerts it was given. While down is set, it
// sends nothing and says so.
type sessionAlerts struct {
	mu     sync.Mutex
	down   bool
	events []alert.Event
}

func (n *sessionAlerts) Deliver(ev alert.Event) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.down {
		return errors.New("targets unavailable")
	}
	n.events = append(n.events, ev)
	return nil
}

// unmarkable tells its sessions' ends but can't mark them told.
type unmarkable struct {
	*auth.MemoryDeveloperSessionStore
}

func (unmarkable) MarkEndsTold(context.Context, []string, time.Time) error {
	return errors.New("database unavailable")
}

// A pass tells each ended session a device signed in, once, as the app
// backend reads it: the account, session_ended, the session's id and person,
// and an event id that stays the same if the pass has to send it again.
func TestTellSessionEndsSendsEachEndOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)
	store := auth.NewMemoryDeveloperSessionStore()
	for i, s := range []auth.DeveloperSession{
		{ID: "sess_phone", Tenant: "t1", Subject: "ana", DevicePublicKey: []byte{1}},
		{ID: "sess_live", Tenant: "t1", Subject: "ana", DevicePublicKey: []byte{1}},
	} {
		s.TokenHash = [32]byte{byte(i + 1)}
		s.CreatedAt, s.ExpiresAt = now.Add(-time.Hour), now.Add(time.Hour)
		if err := store.Insert(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	signedOut := now.Add(-10 * time.Second)
	if err := store.Revoke(ctx, "sess_phone", signedOut); err != nil {
		t.Fatal(err)
	}

	if n := handlers.TellSessionEnds(ctx, store, nil, now, logger); n != 0 {
		t.Fatalf("with no alerts to send, %d were marked told", n)
	}

	// A pass that can't mark what it sent sends it again next time, the same.
	again := &sessionAlerts{}
	broken := unmarkable{store}
	handlers.TellSessionEnds(ctx, broken, again, now, logger)
	handlers.TellSessionEnds(ctx, broken, again, now, logger)
	if len(again.events) != 2 || again.events[0].EventID != again.events[1].EventID {
		t.Fatalf("unmarked, the end is sent again with the same event id: %+v", again.events)
	}

	// An alert that wasn't sent isn't marked told: the next pass sends it.
	alerts := &sessionAlerts{down: true}
	if n := handlers.TellSessionEnds(ctx, store, alerts, now, logger); n != 0 {
		t.Fatalf("with its alert not sent, %d were marked told", n)
	}
	alerts.down = false
	if n := handlers.TellSessionEnds(ctx, store, alerts, now, logger); n != 1 {
		t.Fatalf("told %d, want 1", n)
	}
	want := alert.Event{TenantID: "t1", EntityID: "sess_phone", EntityType: "session", Outcome: alert.SessionEnded,
		DecidedAt: signedOut, EventID: "session-ended:sess_phone", Session: &alert.Session{ID: "sess_phone", Subject: "ana"}}
	got := alerts.events[0]
	if got.TenantID != want.TenantID || got.EntityID != want.EntityID || got.EntityType != want.EntityType || got.Outcome != want.Outcome ||
		!got.DecidedAt.Equal(want.DecidedAt) || got.EventID != want.EventID || got.Session == nil || *got.Session != *want.Session {
		t.Fatalf("event %+v, want %+v", got, want)
	}
	if n := handlers.TellSessionEnds(ctx, store, alerts, now.Add(time.Minute), logger); n != 0 {
		t.Fatalf("a told end is told again: %+v", alerts.events)
	}
	// The live session is told once it ends, by its expiry.
	if n := handlers.TellSessionEnds(ctx, store, alerts, now.Add(2*time.Hour), logger); n != 1 || alerts.events[1].Session.ID != "sess_live" {
		t.Fatalf("the expired session: %+v", alerts.events)
	}
}
