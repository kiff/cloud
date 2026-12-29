package purchase

import (
	"context"
	"strings"
	"time"

	"errors"
	"github.com/jackc/pgx/v5"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a Card that names its shops pays at those by itself, and anywhere else asks
// Category: money
// Attack: a shop bought from before, one that only ends in the shop's letters, or one whose site isn't said, on a Card that names another
// Refused: the purchase waits for its owner
func TestACardThatNamesItsShopsPaysOnlyThere(t *testing.T) {
	for name, c := range map[string]struct {
		shops []string
		site  string
		goes  bool
	}{
		"no shop named": {nil, "stationer.example", true}, "its shop": {[]string{"stationer.example"}, "Stationer.example", true}, "its shop's checkout": {[]string{"stationer.example"}, "checkout.stationer.example", true},
		"the second of two": {[]string{"paper.example", "stationer.example"}, "stationer.example", true}, "another shop": {[]string{"stationer.example"}, "ink.example", false},
		"its letters alone": {[]string{"stationer.example"}, "mystationer.example", false}, "no site said": {[]string{"stationer.example"}, "", false},
	} {
		err := atAShopOf(Case{Merchant: Merchant{Site: c.site}}, LimitsFrom(mandate.PurchaseRule{Shops: c.shops}))
		if (err == nil) != c.goes || err != nil && !errors.Is(err, ErrOutsideLimits) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// clean is a record in which nothing stands against a purchase and nothing was bought: every read of it says no.
type clean struct{ reads int }

func (q *clean) QueryRow(context.Context, string, ...any) pgx.Row { q.reads++; return q }

func (q *clean) Scan(to ...any) error {
	for _, v := range to {
		if b, ok := v.(*bool); ok {
			*b = false
		}
	}
	return nil
}

// Invariant: whether a Card decides a purchase by itself rests on its shops too
// Category: money
// Attack: a case at a shop that the Card doesn't name, inside each of its figures
// Refused: it waits for its owner, for the shop, and before anything is read of what was bought there
func TestAPayIsHeldToTheCardsShopsWhereItsDecided(t *testing.T) {
	s := &Store{}
	decided := func(site string, shops ...string) (error, int) {
		q := &clean{}
		return s.withinLimits(context.Background(), q, Case{Merchant: Merchant{Site: site}, Price: Price{Max: 100}}, Limits{AloneUpTo: 3000, Shops: shops}, time.Now()), q.reads
	}
	err, reads := decided("ink.example", "stationer.example")
	if !errors.Is(err, ErrOutsideLimits) || !strings.Contains(err.Error(), "isn't on the Card") {
		t.Errorf("at another shop: %v", err)
	}
	for name, shops := range map[string][]string{"its shop": {"stationer.example"}, "no shop named": nil} {
		if err, more := decided("stationer.example", shops...); err != nil && strings.Contains(err.Error(), "isn't on the Card") || more <= reads {
			t.Errorf("%s: %v, after %d reads", name, err, more)
		}
	}
}
