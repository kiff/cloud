package purchase

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/kiff/cloud/api/internal/mandate"
)

// ErrCardGone: the Card that decided a purchase doesn't decide it any more, so it isn't paid.
var ErrCardGone = errors.New("purchase: its Card doesn't buy this by itself now")

// CardStands says whether the Card that decided a purchase still does: asked before its lease, before each of its permits and
// when the bank asks, since between the decision and the money its owner may have changed the Card, ended it or paused its
// buying. What an owner approved themselves isn't asked here: that yes is theirs, for that one purchase.
type CardStands struct {
	// Pays says for which accounts KIFF pays what a Card decides. Nil: none.
	Pays func(tenant string) bool
	// Card is the Card of that id while it's in force, and its revision. It's found by its id, and not by the tool that pays:
	// a relay serves that one by another name than the account's own, which the Card grants.
	Card func(ctx context.Context, tenant, id string) (m mandate.Mandate, revision int, ok bool, err error)
	// Paused is the store's.
	Paused func(ctx context.Context, tenant, cardID string) (Paused, error)
}

// Check is nil while r's Card stands as it was when it decided r. Anything it can't read is ErrCardGone too: nothing is paid on
// a Card nobody could read.
func (c *CardStands) Check(ctx context.Context, r Row) error {
	gone := func(why string) error { return fmt.Errorf("%w: %s", ErrCardGone, why) }
	k := r.Case
	if c == nil || c.Pays == nil || !c.Pays(k.Tenant) {
		return gone("KIFF doesn't pay what a Card decides on this account")
	}
	alone := func(g mandate.Grant) bool {
		return g.Purchase != nil && g.Purchase.Currency == k.Currency && g.Purchase.DecidesAlone()
	}
	switch card, revision, ok, err := c.Card(ctx, k.Tenant, k.Card.ID); {
	case err != nil:
		return gone("the Card couldn't be read")
	case !ok || card.ID != k.Card.ID || revision != k.Card.Version:
		return gone("the Card changed or ended since")
	case !card.HeldBy(k.Agent):
		return gone("the Card is another agent's now")
	case !slices.ContainsFunc(card.Grants, alone):
		return gone("the Card asks for each purchase")
	}
	switch p, err := c.Paused(ctx, k.Tenant, k.Card.ID); {
	case err != nil:
		return gone("whether its buying is paused couldn't be read")
	case p != (Paused{}):
		return gone("its buying is paused")
	}
	return nil
}
