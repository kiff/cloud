package purchase

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Invariant: what an ended Card bought counts on the one that comes after it, in its totals and its counts, and is what the person was told
// Category: money
// Attack: €86.20 of a €100 week is bought, the budget goes and comes back, and the same again goes by itself
// Refused: it asks, as on the Card that ended; a Card that names no other counts its own alone, and what it buys then counts once
func TestWhatAnEndedCardBoughtCountsOnTheNext(t *testing.T) {
	ctx := context.Background()
	for name, limits := range map[string]Limits{
		"the week":            {AloneUpTo: 10000, PerWeek: 10000},
		"the month":           {AloneUpTo: 10000, PerMonth: 10000},
		"the day":             {AloneUpTo: 10000, PerDay: 10000},
		"the purchases a day": {AloneUpTo: 10000, PerWeek: 100000, PerDayCount: 1},
		"purchases an hour":   {AloneUpTo: 10000, PerWeek: 100000, PerHourCount: 1},
	} {
		t.Run(name, func(t *testing.T) {
			s, now := testStore(t)
			on := func(id, card string) Case {
				c := newCase(t, id)
				c.Card = CardRef{ID: card, Version: 1}
				return c
			}
			decide := func(c Case, l Limits) error {
				return s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), Decision{By: ByCardLimits, Card: c.Card, Limits: l})
			}
			first := on("pc_first", "card_ended")
			if err := decide(first, limits); err != nil {
				t.Fatalf("inside its budget: %v", err)
			}
			had, err := s.SpentBy(ctx, first.Tenant, []string{"card_next", "card_ended"}, first.Currency, limits)
			if err != nil || had != (Spent{Day: 8620, Week: 8620, Month: 8620, InHour: 1, InDay: 1}) {
				t.Fatalf("what it's told to begin with: %+v %v", had, err)
			}
			for what, ids := range map[string][]string{"no Card": {"card_next"}, "none": {}} {
				if had, err := s.SpentBy(ctx, first.Tenant, ids, first.Currency, limits); err != nil || had != (Spent{}) {
					t.Errorf("%s: %+v %v", what, had, err)
				}
			}
			if had, _ := s.SpentBy(ctx, first.Tenant, []string{"card_ended"}, "USD", limits); had.Week != 0 {
				t.Errorf("euros counted as dollars: %+v", had)
			}
			after := limits.After([]string{"card_ended"})
			if err := decide(on("pc_again", "card_next"), after); !errors.Is(err, ErrOutsideLimits) {
				t.Errorf("past what's left of it: %v, want its owner asked", err)
			}
			// A Card that refuses past its totals: its owner's own yes is held against the same.
			ceiling, asked := after, on("pc_owners", "card_next")
			ceiling.AloneUpTo = 0
			if err := s.Decide(ctx, asked.Tenant, asked.CaseID, 1, open(t, s, asked), Decision{By: ByOwner, Signature: "exc_1", ApproverRole: "owner", Card: asked.Card, Limits: ceiling}); !errors.Is(err, ErrOverCard) {
				t.Errorf("its owner's yes past it: %v, want it refused", err)
			}
			if err := decide(on("pc_apart", "card_other"), limits); err != nil {
				t.Errorf("a Card of its own: %v", err)
			}
			*now = now.Add(31 * 24 * time.Hour)
			if err := decide(on("pc_later", "card_next"), after); err != nil {
				t.Errorf("once that time is over: %v", err)
			}
		})
	}
}

// Invariant: what an ended Card bought counts on the next one where its day is another place's, in what's decided and in what its owner is told
// Category: money
// Attack: a Card in Tokyo buys on what is still yesterday in Los Angeles; its rules go to a Card with its day there, and the week and the month begin at nought
// Refused: it asks, both ways round, and to the last of the 7 days or the 30: each counts from the moment it was decided, whatever date its own Card gave it
func TestWhatAnEndedCardBoughtElsewhereCountsOnTheNext(t *testing.T) {
	const tokyo, angeles = "Asia/Tokyo", "America/Los_Angeles"
	ctx := context.Background()
	for name, w := range map[string]struct {
		limits Limits
		days   int
	}{"the week": {Limits{AloneUpTo: 10000, PerWeek: 10000}, 7}, "the month": {Limits{AloneUpTo: 10000, PerMonth: 10000}, 30}} {
		limits := w.limits
		for _, way := range []struct{ from, to string }{{tokyo, angeles}, {angeles, tokyo}} {
			t.Run(name+", from "+way.from, func(t *testing.T) {
				s, now := testStore(t)
				*now = time.Date(now.Year(), now.Month(), now.Day(), 20, 0, 0, 0, time.UTC) // the next day in Tokyo, and not in Los Angeles
				decide := func(id, card string, l Limits) error {
					c := newCase(t, id)
					c.Card = CardRef{ID: card, Version: 1}
					return s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), Decision{By: ByCardLimits, Card: c.Card, Limits: l})
				}
				if err := decide("pc_first", "card_ended", limits.In(way.from)); err != nil {
					t.Fatalf("inside its budget: %v", err)
				}
				next, c := limits.After([]string{"card_ended"}).In(way.to), newCase(t, "pc_any")
				if had, err := s.SpentBy(ctx, c.Tenant, []string{"card_ended"}, c.Currency, next); err != nil || had.Week != 8620 || had.Month != 8620 || had.Day != 8620 {
					t.Errorf("what it's told to begin with: %+v %v", had, err)
				}
				if err := decide("pc_again", "card_next", next); !errors.Is(err, ErrOutsideLimits) {
					t.Errorf("past what's left of it: %v, want its owner asked", err)
				}
				first := *now
				// The last of those days in both places, where the date its own Card gave it is a day too old for the other.
				*now = first.Add(time.Duration(w.days-1)*24*time.Hour + 10*time.Hour)
				if err := decide("pc_last", "card_next", next); !errors.Is(err, ErrOutsideLimits) {
					t.Errorf("on the last of its days: %v, want its owner asked", err)
				}
				*now = first.Add(time.Duration(w.days+1) * 24 * time.Hour)
				if had, err := s.SpentBy(ctx, c.Tenant, []string{"card_ended"}, c.Currency, next); err != nil || w.days == 7 && had.Week != 0 || w.days == 30 && had.Month != 0 {
					t.Errorf("once they're over: %+v %v", had, err)
				}
				if err := decide("pc_over", "card_next", next); err != nil {
					t.Errorf("once they're over: %v", err)
				}
			})
		}
	}
}

// Invariant: buying that a charge paused stays paused on the Card its terms go on by, until its owner has read that charge
// Category: money
// Attack: a charge past what was approved pauses a Card, its terms come back on another, and it buys by itself again
// Refused: it asks, and its owner's word on that charge ends it; a stop of their own ended as they signed the next Card
func TestAPauseByAChargeGoesOnWithTheTerms(t *testing.T) {
	ctx := context.Background()
	s, now := testStore(t)
	limits := Limits{AloneUpTo: 100000}
	c := newCase(t, "pc_next")
	c.Card = CardRef{ID: "card_next", Version: 1}
	alone := func(l Limits) error { return s.Alone(ctx, c, l) }
	pause := func(card, reason string) {
		t.Helper()
		if _, err := s.Pool.Exec(ctx, `INSERT INTO purchase.paused (tenant_id, card_id, reason, case_id, at) VALUES ($1, $2, $3, '', $4)`, c.Tenant, card, reason, *now); err != nil {
			t.Fatal(err)
		}
	}
	pause("card_ended", MoneyOverCapture)
	pause("card_stopped", StoppedByOwner)
	for name, l := range map[string]Limits{"it names none": limits, "its owner stopped the one before": limits.After([]string{"card_stopped"}), "a Card that isn't of its line": limits.After([]string{"card_other"})} {
		if err := alone(l); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	after := limits.After([]string{"card_ended", "card_stopped"})
	if err := alone(after); !errors.Is(err, ErrOutsideLimits) {
		t.Fatalf("a charge paused the one before: %v, want its owner asked", err)
	}
	if err := s.ResumeSeen(ctx, c.Tenant, "card_ended", nil); err != nil {
		t.Fatalf("its owner's word on it: %v", err)
	}
	if err := alone(after); err != nil {
		t.Errorf("once they've read it: %v", err)
	}
}
