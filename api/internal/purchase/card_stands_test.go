package purchase

import (
	"context"
	"errors"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: what a Card decided is paid only while that Card stands as it was
// Category: money
// Attack: its owner lowers the figure, ends the Card or pauses its buying after the decision and before the money
// Refused: each, and whatever can't be read; and every account KIFF doesn't pay for
func TestACardThatDecidedStillStands(t *testing.T) {
	ctx := context.Background()
	row := Row{Case: Case{Tenant: "t1", Agent: "shop", CaseID: "pc_1", Version: 1, Currency: "EUR", Card: CardRef{ID: "buys", Version: 3}}}
	buys := func(mode, currency string, holder string) mandate.Mandate {
		return mandate.Mandate{ID: "buys", Subject: holder, Grants: []mandate.Grant{{Action: "list_orders"}, {Action: "pay_relay", Purchase: &mandate.PurchaseRule{Mode: mode, Currency: currency, AloneUpTo: 3000}}}}
	}
	stands := func() *CardStands {
		return &CardStands{Pays: func(tenant string) bool { return tenant == "t1" },
			Card: func(_ context.Context, tenant, id string) (mandate.Mandate, int, bool, error) {
				if tenant != "t1" || id != "buys" {
					t.Fatalf("asked for %s %s", tenant, id)
				}
				return buys(mandate.PurchaseAsksAbove, "EUR", "shop"), 3, true, nil
			},
			Paused: func(context.Context, string, string) (Paused, error) { return Paused{}, nil }}
	}
	if err := stands().Check(ctx, row); err != nil {
		t.Fatalf("a Card as it was: %v", err)
	}
	card := func(m mandate.Mandate, revision int, ok bool, err error) func(*CardStands) {
		return func(c *CardStands) {
			c.Card = func(context.Context, string, string) (mandate.Mandate, int, bool, error) { return m, revision, ok, err }
		}
	}
	as := buys(mandate.PurchaseAsksAbove, "EUR", "shop")
	other := as
	other.ID = "other"
	unread := errors.New("unread")
	for name, change := range map[string]func(*CardStands){
		"changed since":    card(as, 4, true, nil),
		"another Card":     card(other, 3, true, nil),
		"none in force":    card(mandate.Mandate{}, 0, false, nil),
		"another agent's":  card(buys(mandate.PurchaseAsksAbove, "EUR", "other"), 3, true, nil),
		"asks each time":   card(buys(mandate.PurchaseAskEachTime, "EUR", "shop"), 3, true, nil),
		"another currency": card(buys(mandate.PurchaseAsksAbove, "USD", "shop"), 3, true, nil),
		"unread":           card(as, 3, true, unread),
		"paused": func(c *CardStands) {
			c.Paused = func(context.Context, string, string) (Paused, error) { return Paused{Reason: "owner"}, nil }
		},
		"pause unread": func(c *CardStands) {
			c.Paused = func(context.Context, string, string) (Paused, error) { return Paused{}, unread }
		},
		"another account":     func(c *CardStands) { c.Pays = func(string) bool { return false } },
		"paid for no account": func(c *CardStands) { c.Pays = nil },
	} {
		c := stands()
		change(c)
		if err := c.Check(ctx, row); !errors.Is(err, ErrCardGone) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := (*CardStands)(nil).Check(ctx, row); !errors.Is(err, ErrCardGone) {
		t.Errorf("nothing to ask: %v", err)
	}
}
