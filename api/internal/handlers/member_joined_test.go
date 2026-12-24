package handlers_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/membership"
)

// unmarkableJoins tells who joined but can't mark them told.
type unmarkableJoins struct{ *membership.MemoryStore }

func (unmarkableJoins) MarkJoinsTold(context.Context, []membership.Join) error {
	return errors.New("database unavailable")
}

// A pass tells each person who joined, once, as the app backend reads it, and
// one whose alert couldn't be sent stays to be told, their joining done.
func TestTellMemberJoinsSendsEachJoinOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	store := membership.NewMemoryStore().WithClock(func() time.Time { return now })
	svc := membership.NewService(store)
	ana := membership.Actor{Subject: "u_ana"}
	if _, err := svc.EnsureFounder(ctx, "t1", ana.Subject); err != nil {
		t.Fatal(err)
	}
	_, tok, err := svc.CreateInvite(ctx, "t1", ana, membership.InviteRequest{Email: "bo@example.com", Role: membership.RoleEditor})
	if err != nil {
		t.Fatal(err)
	}
	bo, err := svc.AcceptInvite(ctx, tok, membership.Actor{Subject: "u_bo"})
	if err != nil {
		t.Fatal(err)
	}

	if n := handlers.TellMemberJoins(ctx, store, nil, logger); n != 0 {
		t.Fatalf("with no alerts to send, %d were marked told", n)
	}
	// A pass that can't mark what it sent sends it again next time, the same.
	again := &sessionAlerts{}
	handlers.TellMemberJoins(ctx, unmarkableJoins{store}, again, logger)
	handlers.TellMemberJoins(ctx, unmarkableJoins{store}, again, logger)
	if len(again.events) != 2 || again.events[0].EventID != again.events[1].EventID {
		t.Fatalf("unmarked, the join is sent again with the same event id: %+v", again.events)
	}
	// An alert that wasn't sent isn't marked told: the next pass sends it.
	alerts := &sessionAlerts{down: true}
	if n := handlers.TellMemberJoins(ctx, store, alerts, logger); n != 0 {
		t.Fatalf("with its alert not sent, %d were marked told", n)
	}
	alerts.down = false
	if n := handlers.TellMemberJoins(ctx, store, alerts, logger); n != 1 {
		t.Fatalf("told %d, want 1", n)
	}
	got := alerts.events[0]
	if got.TenantID != "t1" || got.EntityID != "u_bo" || got.EntityType != "member" || got.Outcome != alert.MemberJoined ||
		!got.DecidedAt.Equal(now) || got.Member == nil || got.Member.Subject != "u_bo" {
		t.Fatalf("event %+v", got)
	}
	if n := handlers.TellMemberJoins(ctx, store, alerts, logger); n != 0 {
		t.Fatalf("a told join is told again: %+v", alerts.events)
	}
	// Let back in, they've come in again: another event, with its own id.
	now = now.Add(time.Hour)
	if _, err := svc.Suspend(ctx, "t1", ana, bo.Subject); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reactivate(ctx, "t1", ana, bo.Subject); err != nil {
		t.Fatal(err)
	}
	if n := handlers.TellMemberJoins(ctx, store, alerts, logger); n != 1 || alerts.events[1].EventID == got.EventID {
		t.Fatalf("let back in: %+v", alerts.events)
	}
}
