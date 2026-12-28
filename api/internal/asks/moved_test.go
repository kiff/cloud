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

// Invariant: an ask that goes on to another phone waits for no miss of the one it repeats, and a pause holds it; that phone's yes is
// kept, a paired computer or not, unless the phone is new
// Category: approval
// Attack: a phone added by somebody with the password is picked once, and is asked from then on
func TestAnAskThatGoesOn(t *testing.T) {
	for name, open := range stores(t) {
		t.Run(name, func(t *testing.T) { asksThatGoOn(t, open()) })
	}
}

func asksThatGoOn(t *testing.T, s Store) {
	const tenant = "t1"
	ctx, now := context.Background(), time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	ask := func(computer, phone, from string, once bool) Ask {
		since := now.Add(-time.Hour)
		return Ask{ID: NewID(), Tenant: tenant, Subject: "u_ana", Computer: computer, ComputerName: "PC", Phone: phone, Service: ServiceKIFF, Method: "POST",
			Host: "api.kiff.test", Path: "/v1/me/" + computer, BodySHA256: BodySHA256(nil), CreatedAt: now, ExpiresAt: now.Add(Lifetime), UnpairedSince: &since,
			From: from, Once: once, Rests: time.Hour}
	}
	run := func(a Ask) error { return s.Open(ctx, a, now) }
	first := ask("dev_web", "dev_old", "", false)
	if err := run(first); err != nil {
		t.Fatal(err)
	}
	now = now.Add(Lifetime + time.Second)
	var wait *WaitError
	if err := run(ask("dev_web", "dev_old", "", false)); !errors.As(err, &wait) {
		t.Fatalf("the same again: %v; want a wait", err)
	}
	on := ask("dev_web", "dev_hand", first.ID, true)
	if err := run(on); err != nil {
		t.Fatalf("on to another phone: %v", err)
	}
	if got, err := s.Get(ctx, on.ID, now); err != nil || got.From != first.ID || !got.Once {
		t.Fatalf("as kept: %+v %v", got, err)
	}
	yes := func(a Ask) {
		t.Helper()
		if _, ok, err := s.Close(ctx, a.ID, a.Phone, a.Method, a.Path, a.BodySHA256, now); err != nil || !ok {
			t.Fatalf("a yes: %v %v", ok, err)
		}
		now = now.Add(time.Second)
	}
	for _, c := range []struct{ said, want bool }{{false, false}, {true, true}, {false, true}} {
		if err := s.SetTold(ctx, on.ID, "t2", !c.want); err != nil {
			t.Fatal(err)
		}
		if err := s.SetTold(ctx, on.ID, tenant, c.said); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Get(ctx, on.ID, now); err != nil || got.Told == nil || *got.Told != c.want {
			t.Fatalf("a phone told %v: %v %v, want %v", c.said, got.Told, err, c.want)
		}
	}
	yes(on)
	if p, _, err := s.AnsweredBy(ctx, tenant, "dev_web"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a new phone's yes is kept: %q %v", p, err)
	}
	again := ask("dev_web", "dev_hand", first.ID, false)
	if err := run(again); err != nil {
		t.Fatal(err)
	}
	yes(again)
	if p, _, err := s.AnsweredBy(ctx, tenant, "dev_web"); err != nil || p != "dev_hand" {
		t.Fatalf("an older phone's yes: %q %v", p, err)
	}
	last := again.ID
	for i := range Misses {
		a := ask("dev_web", "dev_old", last, false)
		if err := run(a); err != nil {
			t.Fatalf("ask %d: %v", i, err)
		}
		last, now = a.ID, now.Add(Lifetime+time.Second)
	}
	if err := run(ask("dev_web", "dev_hand", last, false)); !errors.Is(err, ErrPaused) {
		t.Fatalf("after three misses: %v; want a pause", err)
	}
}
