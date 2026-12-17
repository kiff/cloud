package mandate_test

import (
	"testing"
	"time"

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
