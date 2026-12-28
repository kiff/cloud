package asks

import (
	"context"
	"time"
)

// Telling is s, and calls ended with each ask that went on to another phone (From) as somebody ends it: a yes, a no, "This wasn't
// me", its computer's cancel, or the removal of either device. Its person's other phones were told of it, so they're told that it's over. One that runs out ends
// at the time they were given.
func Telling(s Store, ended func(Ask)) Store { return telling{s, ended} }

type telling struct {
	Store
	ended func(Ask)
}

func (t telling) say(a Ask, err error) (Ask, error) {
	if err == nil && a.From != "" {
		t.ended(a)
	}
	return a, err
}

func (t telling) Decline(ctx context.Context, id, tenant, phone string, now time.Time) (Ask, error) {
	return t.say(t.Store.Decline(ctx, id, tenant, phone, now))
}

func (t telling) Stale(ctx context.Context, id, tenant, phone string, now time.Time) (Ask, error) {
	return t.say(t.Store.Stale(ctx, id, tenant, phone, now))
}

func (t telling) Cancel(ctx context.Context, id, tenant, computer string, now time.Time) (Ask, error) {
	return t.say(t.Store.Cancel(ctx, id, tenant, computer, now))
}

func (t telling) EndFor(ctx context.Context, tenant, device string, now time.Time) ([]Ask, error) {
	ended, err := t.Store.EndFor(ctx, tenant, device, now)
	for _, a := range ended {
		_, _ = t.say(a, err)
	}
	return ended, err
}

func (t telling) Close(ctx context.Context, id, phone, method, path, bodySHA256 string, now time.Time) (Ask, bool, error) {
	a, done, err := t.Store.Close(ctx, id, phone, method, path, bodySHA256, now)
	if done {
		_, _ = t.say(a, err)
	}
	return a, done, err
}
