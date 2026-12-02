package switches

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A switch is on until an operator turns it off; a reader reads again every
// ReadEvery, and a read that fails turns every switch off at once: off is
// the safe side, never "last known on".
// Category: authority
// Attack: the switches' table unreadable while purchases are switched off, hoping the last "on" still stands
func TestAReaderFailsOffAndReadsAgainOnItsCadence(t *testing.T) {
	now := time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC)
	m := &MemoryStore{}
	r := &Reader{Store: m, Now: func() time.Time { return now }}
	ctx := context.Background()
	for _, n := range Known {
		if r.On(ctx, n) == StartsOff[n] {
			t.Fatalf("%s reads on=%v before any change", n, r.On(ctx, n))
		}
	}
	if r.On(ctx, "no_such") {
		t.Fatal("an unknown switch reads on")
	}
	if err := m.Set(ctx, Switch{Name: Purchases, On: false, Reason: "test", ChangedBy: "ops-1", ChangedAt: now}); err != nil {
		t.Fatal(err)
	}
	if !r.On(ctx, Purchases) {
		t.Fatal("read again before ReadEvery")
	}
	now = now.Add(ReadEvery)
	if r.On(ctx, Purchases) || !r.On(ctx, DoorSends) {
		t.Fatal("purchases off and door sends on, read again after ReadEvery")
	}
	m.Fail = errors.New("down")
	now = now.Add(ReadEvery)
	for _, n := range Known {
		if r.On(ctx, n) {
			t.Fatalf("%s reads on with the switches unread", n)
		}
	}
	m.Fail = nil
	now = now.Add(ReadEvery)
	if !r.On(ctx, DoorSends) || r.On(ctx, Purchases) {
		t.Fatal("read back after the failure")
	}
	if err := m.Set(ctx, Switch{Name: "no_such", On: false}); !errors.Is(err, ErrUnknown) {
		t.Fatalf("an unknown switch set: %v", err)
	}
}

// A feature switch starts off: Solo Plus and Solo Max aren't sold or granted
// until an operator turns them on, and they read off again whenever the
// switches can't be read.
// Category: authority
// Attack: a deploy that ships the tiers live before the owner's yes, or a switches outage that leaves them on
func TestAFeatureSwitchStartsOffUntilTurnedOn(t *testing.T) {
	now := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	m := &MemoryStore{}
	r := &Reader{Store: m, Now: func() time.Time { return now }}
	ctx := context.Background()
	if !StartsOff[SoloTiers] || r.On(ctx, SoloTiers) {
		t.Fatal("solo_tiers reads on before any change")
	}
	all, err := m.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range all {
		if s.Name == SoloTiers && s.On {
			t.Fatal("solo_tiers listed on before any change")
		}
	}
	if err := m.Set(ctx, Switch{Name: SoloTiers, On: true, Reason: "owner's yes", ChangedBy: "ops-1", ChangedAt: now}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(ReadEvery)
	if !r.On(ctx, SoloTiers) {
		t.Fatal("turned on, read again")
	}
	m.Fail = errors.New("down")
	now = now.Add(ReadEvery)
	if r.On(ctx, SoloTiers) {
		t.Fatal("solo_tiers reads on with the switches unread")
	}
}
