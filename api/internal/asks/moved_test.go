package asks

import (
	"context"
	"errors"
	"strings"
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
	second := ask("dev_web", "dev_old", "", false) // another request: the first went on already
	second.Body, second.BodySHA256 = []byte(`{"a":1}`), BodySHA256([]byte(`{"a":1}`))
	if err := run(second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(Lifetime + time.Second)
	again := ask("dev_web", "dev_hand", second.ID, false)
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

// Invariant: an ask goes on once, whoever asks at once with it, and whatever came of it on the next phone
// Category: approval
// Attack: the second phone says no, and the computer goes back to the first ask and sends it to a third; or two requests race for one ask
// Refused: ErrWentOn by the store itself, under the lock that holds a computer to one open ask
func TestAnAskGoesOnOnce(t *testing.T) {
	for name, open := range stores(t) {
		t.Run(name, func(t *testing.T) { asksGoOnOnce(t, open()) })
	}
}

func asksGoOnOnce(t *testing.T, s Store) {
	const tenant = "t1"
	ctx, now := context.Background(), time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	ends := map[string]func(Ask) error{
		"a no": func(a Ask) error { _, err := s.Decline(ctx, a.ID, tenant, a.Phone, now); return err },
		"a yes": func(a Ask) error {
			_, _, err := s.Close(ctx, a.ID, a.Phone, a.Method, a.Path, a.BodySHA256, now)
			return err
		},
		"no word":  func(Ask) error { now = now.Add(Lifetime); return nil },
		"a cancel": func(a Ask) error { _, err := s.Cancel(ctx, a.ID, tenant, a.Computer, now); return err },
	}
	for name, end := range ends {
		computer := "dev_" + strings.ReplaceAll(name, " ", "_")
		ask := func(phone, from string) Ask {
			return Ask{ID: NewID(), Tenant: tenant, Subject: "u_ana", Computer: computer, ComputerName: "PC", Phone: phone, Moved: from != "", Service: ServiceKIFF, Method: "POST",
				Host: "api.kiff.test", Path: "/v1/me/agent-drafts/drf_1/confirm", Body: []byte("{}"), BodySHA256: BodySHA256([]byte("{}")), CreatedAt: now, ExpiresAt: now.Add(Lifetime), From: from}
		}
		first := ask("dev_one", "")
		if err := s.Open(ctx, first, now); err != nil {
			t.Fatal(err)
		}
		now = now.Add(Lifetime)
		if went, err := s.WentOn(ctx, first.ID, tenant, computer); err != nil || went {
			t.Fatalf("%s: before it goes on: %v %v", name, went, err)
		}
		next := ask("dev_two", first.ID)
		if err := s.Open(ctx, next, now); err != nil {
			t.Fatal(err)
		}
		if err := end(next); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Get(ctx, next.ID, now); err != nil {
			t.Fatal(err)
		}
		went, err := s.WentOn(ctx, first.ID, tenant, computer)
		if err != nil || !went {
			t.Errorf("after %s it went on: %v %v", name, went, err)
		}
		if other, err := s.WentOn(ctx, first.ID, "t2", computer); err != nil || other {
			t.Errorf("read on another account: %v %v", other, err)
		}
		if err := s.Open(ctx, ask("dev_three", first.ID), now); !errors.Is(err, ErrWentOn) {
			t.Errorf("after %s, on to a third phone: %v", name, err)
		}
	}
}
