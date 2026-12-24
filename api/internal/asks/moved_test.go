package asks

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Invariant: a paired computer's asks to a phone it moved to are counted by its own pause, and never with its person's unpaired
// computers; and that phone's yes is kept
// Category: approval
// Attack: a computer whose asks were declined begins at none on the next phone, or makes its person's other computers wait
func TestAMovedAskIsCountedByItsComputersOwnPause(t *testing.T) {
	for name, open := range stores(t) {
		t.Run(name, func(t *testing.T) { movedAsks(t, open()) })
	}
}

func movedAsks(t *testing.T, s Store) {
	const tenant = "t1"
	ctx, now := context.Background(), time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	ask := func(id, computer string, moved bool) Ask {
		a := Ask{ID: NewID() + id, Tenant: tenant, Subject: "u_ana", Computer: computer, ComputerName: "PC", Phone: "dev_two", Service: ServiceKIFF, Method: "POST",
			Host: "api.kiff.test", Path: "/v1/me/x", BodySHA256: BodySHA256(nil), CreatedAt: now, ExpiresAt: now.Add(Lifetime), Moved: moved}
		since := now.Add(-time.Hour)
		a.UnpairedSince = &since
		return a
	}
	first := ask("a", "dev_mac", true)
	if err := s.Open(ctx, first, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Open(ctx, ask("w", "dev_web", false), now); err != nil {
		t.Fatalf("another computer of theirs, nobody's paired, waits on it: %v", err)
	}
	if _, _, err := s.AnsweredBy(ctx, tenant, "dev_mac"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a phone that hasn't answered: %v", err)
	}
	if _, ok, err := s.Close(ctx, first.ID, "dev_two", first.Method, first.Path, first.BodySHA256, now); err != nil || !ok {
		t.Fatalf("a yes: %v %v", ok, err)
	}
	if p, at, err := s.AnsweredBy(ctx, tenant, "dev_mac"); err != nil || p != "dev_two" || !at.Equal(now) {
		t.Fatalf("after its yes: %q %v %v", p, at, err)
	}
	for i := range Misses {
		a := ask("m", "dev_mac", true)
		if err := s.Open(ctx, a, now); err != nil {
			t.Fatalf("ask %d: %v", i, err)
		}
		if _, err := s.Decline(ctx, a.ID, tenant, "dev_two", now); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
	}
	if err := s.Open(ctx, ask("n", "dev_mac", true), now); !errors.Is(err, ErrPaused) {
		t.Fatalf("after three misses: %v; want its own pause", err)
	}
	if held, err := s.Paused(ctx, tenant, UnpairedPause("u_ana"), now); err != nil || held {
		t.Errorf("its person's other computers are paused: %v %v", held, err)
	}
}
