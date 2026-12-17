package mandate_test

import (
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a purchase finds its purchase rule only on a Card in force, held by the paying agent, whose grant for that action buys in the checkout's currency
// Category: money
// Attack: a USD checkout is paid under an EUR-only Card, so its amount is counted against a rule in another currency (or a Card past its validity, or another agent's, lets it through)
// Refused: no grant is found (purchase_no_rule), and nothing is bought
func TestAPurchaseFindsOnlyAGrantInItsCheckoutsCurrency(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	rule := func(cur string) *mandate.PurchaseRule {
		return &mandate.PurchaseRule{Mode: mandate.PurchaseWithinLimits, Currency: cur, PerPurchase: 500, PerDay: 1500, PerDayCount: 3, Categories: []string{"stationery"}}
	}
	card := func(id, holder, action string, r *mandate.PurchaseRule, from, until time.Time) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: holder, Domain: "gateway", ValidFrom: from, ValidUntil: until,
			Grants: []mandate.Grant{{Action: action, Opens: []mandate.Opening{{Class: mandate.ClassMoney}}, Purchase: r}}}
	}
	in := func(id, cur string) mandate.Mandate {
		return card(id, "agent://buyer", "browse_pay", rule(cur), now.Add(-time.Hour), now.Add(time.Hour))
	}
	eur := in("eur", "EUR")
	for name, c := range map[string]struct {
		cards    []mandate.Mandate
		agent    string
		action   string
		currency string
		want     string
	}{
		"an EUR checkout under the EUR Card":    {[]mandate.Mandate{eur}, "agent://buyer", "browse_pay", "EUR", "eur"},
		"a USD checkout under an EUR-only Card": {[]mandate.Mandate{eur}, "agent://buyer", "browse_pay", "USD", ""},
		"a currency's case is never folded":     {[]mandate.Mandate{eur}, "agent://buyer", "browse_pay", "eur", ""},
		"a USD checkout finds the USD Card":     {[]mandate.Mandate{eur, in("usd", "USD")}, "agent://buyer", "browse_pay", "USD", "usd"},
		"another agent's Card":                  {[]mandate.Mandate{eur}, "agent://other", "browse_pay", "EUR", ""},
		"another action":                        {[]mandate.Mandate{eur}, "agent://buyer", "browse_other", "EUR", ""},
		"a grant with no purchase rule":         {[]mandate.Mandate{card("bare", "agent://buyer", "browse_pay", nil, now.Add(-time.Hour), now.Add(time.Hour))}, "agent://buyer", "browse_pay", "EUR", ""},
		"a Card past its validity":              {[]mandate.Mandate{card("old", "agent://buyer", "browse_pay", rule("EUR"), now.Add(-2*time.Hour), now.Add(-time.Hour))}, "agent://buyer", "browse_pay", "EUR", ""},
		"a Card not yet valid":                  {[]mandate.Mandate{card("soon", "agent://buyer", "browse_pay", rule("EUR"), now.Add(time.Hour), now.Add(2*time.Hour))}, "agent://buyer", "browse_pay", "EUR", ""},
	} {
		m, r, ok := mandate.BuyingGrant(c.cards, c.agent, c.action, c.currency, now)
		if ok != (c.want != "") || m.ID != c.want {
			t.Errorf("%s: found %v on %q, want %q", name, ok, m.ID, c.want)
			continue
		}
		if ok && r.Currency != c.currency {
			t.Errorf("%s: the rule found is in %s", name, r.Currency)
		}
	}
}

// Invariant: a Card buys each action in one currency, so a total over that action's amounts never adds one currency to another
// Category: money
// Attack: a Card holds an EUR and a USD buying grant for one action, so a day's total of its purchases sums euros and dollars into one figure the owner never set
// Refused: Validate refuses the Card (ErrInvalidMandate); a second currency is another Card
func TestACardBuysEachActionInOneCurrency(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	specs := []domain.ActionSpec{{Name: "browse_pay"}, {Name: "browse_pay_other"}}
	grant := func(action, cur string) mandate.Grant {
		return mandate.Grant{Action: action, Opens: []mandate.Opening{{Class: mandate.ClassMoney}},
			Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseAskEachTime, Currency: cur, Categories: []string{"stationery"}}}
	}
	card := func(gs ...mandate.Grant) mandate.Mandate {
		return mandate.Mandate{ID: "c", TenantID: "t1", Subject: "agent://buyer", Domain: "gateway", OnExceed: mandate.OnExceedRefuse, Grants: gs,
			Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
	}
	if err := mandate.Validate(card(grant("browse_pay", "EUR")), specs); err != nil {
		t.Fatalf("one action in one currency: %v", err)
	}
	if err := mandate.Validate(card(grant("browse_pay", "EUR"), grant("browse_pay_other", "USD")), specs); err != nil {
		t.Errorf("two actions, each in its own currency: %v", err)
	}
	if err := mandate.Validate(card(grant("browse_pay", "EUR"), grant("browse_pay", "USD")), specs); !errors.Is(err, mandate.ErrInvalidMandate) {
		t.Errorf("one action in EUR and USD on one Card: %v", err)
	}
}

// Invariant: a Card that buys refuses past its limits (on_exceed refuse, named on the Card), in both purchase modes; a Card with no buying grant keeps whatever policy it names
// Category: money
// Attack: a buying Card set to owner, or with its policy left out (kept from the Card in force, or the owner's for a new Card), holds a purchase past its limits for an approval that would bind a checkout that may have moved since
// Refused: Validate refuses the Card (ErrInvalidMandate) unless its on_exceed is refuse
func TestACardThatBuysRefusesPastItsLimits(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	specs := []domain.ActionSpec{{Name: "browse_pay"}, {Name: "browse_checkout"}}
	card := func(onExceed string, g mandate.Grant) mandate.Mandate {
		return mandate.Mandate{ID: "c", TenantID: "t1", Subject: "agent://buyer", Domain: "gateway", OnExceed: onExceed,
			Grants: []mandate.Grant{{Action: "browse_checkout"}, g}, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()},
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
	}
	buys := func(mode string) mandate.Grant {
		r := &mandate.PurchaseRule{Mode: mode, Currency: "EUR", Categories: []string{"stationery"}}
		if mode == mandate.PurchaseWithinLimits {
			r.PerPurchase, r.PerDay, r.PerDayCount = 500, 1500, 3
		}
		return mandate.Grant{Action: "browse_pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}, Purchase: r}
	}
	for _, mode := range []string{mandate.PurchaseAskEachTime, mandate.PurchaseWithinLimits} {
		if err := mandate.Validate(card(mandate.OnExceedRefuse, buys(mode)), specs); err != nil {
			t.Errorf("%s, refuse: %v", mode, err)
		}
		for _, policy := range []string{mandate.OnExceedOwner, mandate.OnExceedKeep, ""} {
			if err := mandate.Validate(card(policy, buys(mode)), specs); !errors.Is(err, mandate.ErrInvalidMandate) {
				t.Errorf("%s, on_exceed %q: %v", mode, policy, err)
			}
		}
	}
	// A Card that doesn't buy keeps the policy it names.
	pays := mandate.Grant{Action: "browse_pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}}
	if err := mandate.Validate(card(mandate.OnExceedOwner, pays), specs); err != nil {
		t.Errorf("a money grant with no purchase rule, owner: %v", err)
	}
}
