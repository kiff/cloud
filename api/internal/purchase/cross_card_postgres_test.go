package purchase

import (
	"context"
	"errors"
	"testing"
)

// Invariant: a purchase counts only on the Card it was opened under, in its own currency: another Card's day, in another currency, never refuses it, and it never spends that Card's room
// Category: money
// Attack: an owner holds an EUR Card A and a USD Card B for one agent; A's day is used up, and a USD purchase under B is refused on A's counts, or is drawn on A's euros
// Refused: nothing here; a purchase over B's own limits is refused on B (ErrOverCard), and A's room stays as A's purchases left it
func TestAPurchaseUnderOneCardIsNeverCountedOnAnother(t *testing.T) {
	ctx := context.Background()
	// The contract's case is €86.20: a day of one purchase, or of 100.00,
	// holds one case and not two.
	for name, limits := range map[string]Limits{
		"the purchases a day": {PerDayCount: 1, Categories: []string{"5943"}},
		"the day's amount":    {PerDay: 10000, Categories: []string{"5943"}},
	} {
		// B in another currency, and B in A's own: either way B is another Card.
		for _, currencyB := range []string{"USD", "EUR"} {
			t.Run(name+", B in "+currencyB, func(t *testing.T) {
				s, _ := testStore(t)
				under := func(id, card, currency string) Case {
					c := newCase(t, id)
					c.Card = CardRef{ID: card, Version: 1}
					c.Currency = currency
					return c
				}
				decide := func(c Case) error {
					s.Ceiling.Currency = c.Currency // KIFF's own stop, in whichever it counts
					return s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), Decision{By: ByCardLimits, Card: c.Card, Limits: limits})
				}
				room := func(card, currency string) int64 {
					var used int64
					if err := s.Pool.QueryRow(ctx, `SELECT coalesce(sum(used), 0) FROM purchase.room WHERE card_id = $1 AND currency = $2`, card, currency).Scan(&used); err != nil {
						t.Fatal(err)
					}
					return used
				}
				// Card A's one purchase of the day, in euros; A is then full.
				if err := decide(under("pc_a_eur", "card_a", "EUR")); err != nil {
					t.Fatalf("A's first purchase: %v", err)
				}
				usedA := room("card_a", "EUR")
				if usedA == 0 {
					t.Fatal("A's purchase reserved no room")
				}
				if err := decide(under("pc_a_again", "card_a", "EUR")); !errors.Is(err, ErrOverCard) {
					t.Fatalf("A's second purchase: %v", err)
				}
				// B's purchase is B's alone: A's full day doesn't refuse it, and it
				// spends none of A's room.
				if err := decide(under("pc_b", "card_b", currencyB)); err != nil {
					t.Fatalf("B's purchase, with A's day used: %v", err)
				}
				if got := room("card_a", "EUR"); got != usedA {
					t.Fatalf("A's room after B's purchase: %d, was %d", got, usedA)
				}
				if room("card_b", currencyB) == 0 {
					t.Fatal("B's purchase reserved no room on B")
				}
				// And B counts its own: its next purchase is refused on B.
				if err := decide(under("pc_b_again", "card_b", currencyB)); !errors.Is(err, ErrOverCard) {
					t.Fatalf("B's second purchase: %v", err)
				}
			})
		}
	}
}

// Invariant: a Card's day's amount is counted in each currency on its own: one Card that buys one action in EUR and another in USD has an EUR day and a USD day, never one sum of both
// Category: money
// Attack: a Card buys books in EUR and software in USD; its EUR day is used up, and a USD purchase is refused on the euros, or a USD purchase spends the EUR room too
// Refused: nothing here; a USD purchase past the Card's USD day is refused on the USD room (ErrOverCard), and the EUR room stays as the EUR purchase left it
func TestACardsDayIsCountedInEachCurrencyOnItsOwn(t *testing.T) {
	ctx := context.Background()
	// The contract's case is €86.20: a day of 100.00 holds one case and not
	// two; a day of 200.00 holds two.
	for name, perDay := range map[string]int64{"the EUR day used up": 10000, "EUR room left": 20000} {
		t.Run(name, func(t *testing.T) {
			s, _ := testStore(t)
			limits := Limits{PerDay: perDay, Categories: []string{"5943"}}
			under := func(id, currency string) Case {
				c := newCase(t, id)
				c.Card = CardRef{ID: "card_a", Version: 1}
				c.Currency = currency
				return c
			}
			decide := func(c Case) error {
				s.Ceiling.Currency = c.Currency // KIFF's own stop, in whichever it counts
				return s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), Decision{By: ByCardLimits, Card: c.Card, Limits: limits})
			}
			room := func(currency string) int64 {
				var used int64
				if err := s.Pool.QueryRow(ctx, `SELECT coalesce(sum(used), 0) FROM purchase.room WHERE card_id = 'card_a' AND currency = $1`, currency).Scan(&used); err != nil {
					t.Fatal(err)
				}
				return used
			}
			first := under("pc_eur", "EUR")
			if err := decide(first); err != nil {
				t.Fatalf("the EUR purchase: %v", err)
			}
			if room("EUR") != first.Price.Max {
				t.Fatalf("the EUR room after the EUR purchase: %d", room("EUR"))
			}
			// The USD purchase is decided on the USD day alone: the euros used
			// don't refuse it, and it spends no euros.
			usd := under("pc_usd", "USD")
			if err := decide(usd); err != nil {
				t.Fatalf("the USD purchase, with %d EUR used: %v", first.Price.Max, err)
			}
			if got := room("EUR"); got != first.Price.Max {
				t.Fatalf("the EUR room after the USD purchase: %d, was %d", got, first.Price.Max)
			}
			if got := room("USD"); got != usd.Price.Max {
				t.Fatalf("the USD room after the USD purchase: %d, want %d", got, usd.Price.Max)
			}
			if perDay < 2*first.Price.Max {
				// Each day holds one: the next in either currency is past its own.
				if err := decide(under("pc_eur_again", "EUR")); !errors.Is(err, ErrOverCard) {
					t.Fatalf("a second EUR purchase past the EUR day: %v", err)
				}
				if err := decide(under("pc_usd_again", "USD")); !errors.Is(err, ErrOverCard) {
					t.Fatalf("a second USD purchase past the USD day: %v", err)
				}
			}
		})
	}
}
