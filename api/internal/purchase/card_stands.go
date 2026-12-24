package purchase

import (
	"context"
	"errors"
	"fmt"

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
	// Rule is the Card in force that lets agent buy with action in currency, and its revision.
	Rule func(ctx context.Context, tenant, agent, action, currency string) (mandate.Mandate, int, mandate.PurchaseRule, bool, error)
	// Page and Paused are the store's.
	Page   func(ctx context.Context, tenant, caseID string, version int) (PayPage, error)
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
	page, err := c.Page(ctx, k.Tenant, k.CaseID, k.Version)
	if err != nil {
		return gone("its page couldn't be read")
	}
	card, revision, rule, ok, err := c.Rule(ctx, k.Tenant, k.Agent, page.PayTool(), k.Currency)
	switch {
	case err != nil:
		return gone("the Card couldn't be read")
	case !ok || card.ID != k.Card.ID || revision != k.Card.Version:
		return gone("the Card changed or ended since")
	case !rule.DecidesAlone():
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
