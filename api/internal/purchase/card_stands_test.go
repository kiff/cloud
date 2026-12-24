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
	stands := func() *CardStands {
		return &CardStands{Pays: func(tenant string) bool { return tenant == "t1" },
			Rule: func(_ context.Context, tenant, agent, action, currency string) (mandate.Mandate, int, mandate.PurchaseRule, bool, error) {
				if tenant != "t1" || agent != "shop" || action != "browse_pay_vqdf" || currency != "EUR" {
					t.Fatalf("asked for %s %s %s %s", tenant, agent, action, currency)
				}
				return mandate.Mandate{ID: "buys"}, 3, mandate.PurchaseRule{Mode: mandate.PurchaseAsksAbove, AloneUpTo: 3000}, true, nil
			},
			Page: func(context.Context, string, string, int) (PayPage, error) {
				return PayPage{Tool: "browse_pay_vqdf"}, nil
			},
			Paused: func(context.Context, string, string) (Paused, error) { return Paused{}, nil }}
	}
	if err := stands().Check(ctx, row); err != nil {
		t.Fatalf("a Card as it was: %v", err)
	}
	rule := func(id string, revision int, mode string, ok bool, err error) func(*CardStands) {
		return func(c *CardStands) {
			c.Rule = func(context.Context, string, string, string, string) (mandate.Mandate, int, mandate.PurchaseRule, bool, error) {
				return mandate.Mandate{ID: id}, revision, mandate.PurchaseRule{Mode: mode}, ok, err
			}
		}
	}
	unread := errors.New("unread")
	for name, change := range map[string]func(*CardStands){
		"changed since":  rule("buys", 4, mandate.PurchaseAsksAbove, true, nil),
		"another Card":   rule("other", 3, mandate.PurchaseAsksAbove, true, nil),
		"none in force":  rule("", 0, "", false, nil),
		"asks each time": rule("buys", 3, mandate.PurchaseAskEachTime, true, nil),
		"unread":         rule("buys", 3, mandate.PurchaseAsksAbove, true, unread),
		"paused": func(c *CardStands) {
			c.Paused = func(context.Context, string, string) (Paused, error) { return Paused{Reason: "owner"}, nil }
		},
		"pause unread": func(c *CardStands) {
			c.Paused = func(context.Context, string, string) (Paused, error) { return Paused{}, unread }
		},
		"page unread": func(c *CardStands) {
			c.Page = func(context.Context, string, string, int) (PayPage, error) {
				return PayPage{Tool: "browse_pay_vqdf"}, unread
			}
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
