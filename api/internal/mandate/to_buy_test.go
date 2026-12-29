package mandate_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a call goes under a purchase's yes only on Cards in force that hold the shop's pages beside a pay that goes by
// itself, and types nothing of the person's but the address they signed
// Category: authority, what leaves
// Attack: the Card ended, asks for each purchase now, or refuses past its limits; another Card covers the call with a rule of
// its own; or the text is a mail address, half of the address, or somebody else's
// Refused: each asks, as it would with no purchase
func TestWhatGoesUnderAPurchasesYes(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	card := func(change func(*mandate.Mandate)) mandate.Mandate {
		m := mandate.Mandate{ID: "c1", TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour),
			Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}, // as every Card with no total of its owner's is kept
			Grants: []mandate.Grant{
				{Action: "browse_pay_k3x9", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}, Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 3000, PerWeek: 10000,
					Categories: []string{"stationery"}, Shops: []string{"shop.example"}, DeliverTo: &mandate.DeliveryAddress{Name: "Test Buyer", Line1: "1 rue de l'Exemple", PostalCode: "75001", City: "Paris", Country: "FR"}}},
				{Action: "browse_act_k3x9", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}}}
		if change != nil {
			change(&m)
		}
		return m
	}
	other := mandate.Mandate{ID: "c2", TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour),
		Grants: []mandate.Grant{{Action: "browse_act_k3x9"}}}
	call := mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "browse_act_k3x9", K4: true, Class: mandate.ClassIrreversible}
	for name, c := range map[string]struct {
		cards []mandate.Mandate
		texts []string
		want  bool
	}{
		"nothing typed":             {[]mandate.Mandate{card(nil)}, nil, true},
		"the address they signed":   {[]mandate.Mandate{card(nil)}, []string{"1 Rue de l'Exemple ", "75001", "paris"}, true},
		"a mail address":            {[]mandate.Mandate{card(nil)}, []string{"a@b.example"}, false},
		"the name on that address":  {[]mandate.Mandate{card(nil)}, []string{"Test Buyer"}, true},
		"another name":              {[]mandate.Mandate{card(nil)}, []string{"Test"}, false},
		"half of the address":       {[]mandate.Mandate{card(nil)}, []string{"rue de l'Exemple"}, false},
		"nothing, as a text":        {[]mandate.Mandate{card(nil)}, []string{""}, false},
		"the address and a message": {[]mandate.Mandate{card(nil)}, []string{"75001", "call me"}, false},
		"no Card":                   {nil, nil, false},
		"a Card that ended":         {[]mandate.Mandate{card(func(m *mandate.Mandate) { m.ValidUntil = now.Add(-time.Minute) })}, nil, false},
		"the street of the version before": {[]mandate.Mandate{card(func(m *mandate.Mandate) {
			was := now.Add(-time.Minute)
			m.ID, m.RevokedAt = "c0", &was
			m.Grants[0].Purchase.DeliverTo = &mandate.DeliveryAddress{Line1: "9 old street", PostalCode: "75002", City: "Paris", Country: "FR"}
		}), card(nil)}, []string{"9 old street"}, false},
		"asks for each purchase now": {[]mandate.Mandate{card(func(m *mandate.Mandate) {
			m.Grants[0].Purchase.Mode, m.Grants[0].Purchase.AloneUpTo = mandate.PurchaseAskEachTime, 0
		})}, nil, false},
		"another connection's pay":      {[]mandate.Mandate{card(func(m *mandate.Mandate) { m.Grants[0].Action = "browse_pay_q1q1" })}, nil, false},
		"another Card's rule beside it": {[]mandate.Mandate{card(nil), other}, nil, false},
		"a count its owner set": {[]mandate.Mandate{card(func(m *mandate.Mandate) {
			m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}}
		})}, nil, false},
		"a kind of its own": {[]mandate.Mandate{card(func(m *mandate.Mandate) { m.Grants[1].Kind = "read" })}, nil, false},
	} {
		at := ""
		if len(c.texts) > 0 {
			at = "shop.example"
		}
		if got, _ := mandate.ToBuy(c.cards, call, c.texts, false, at, now); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
		// These Cards all have a total, so a call that also sends numbers nobody was shown changes nothing.
		if got, _ := mandate.ToBuy(c.cards, call, c.texts, true, at, now); got != c.want {
			t.Errorf("%s, with a number of the shop's own: %v", name, got)
		}
	}
	// Without a total nothing bounds what such a number puts in the cart, so it asks; what the steps say goes as it did.
	noTotal := card(func(m *mandate.Mandate) {
		m.Grants[0].Purchase = &mandate.PurchaseRule{Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 3000, PerDayCount: 3, Categories: []string{"stationery"}}
	})
	for says, want := range map[bool]bool{false: true, true: false} {
		if goes, held := mandate.ToBuy([]mandate.Mandate{noTotal}, call, nil, says, "", now); goes != want || !held {
			t.Errorf("no total, says %v: goes %v, held %v", says, goes, held)
		}
	}
	if goes, _ := mandate.ToBuy([]mandate.Mandate{card(nil), noTotal}, call, nil, true, "", now); goes {
		t.Error("one Card of two has no total, and it went")
	}
	// Their address goes to a shop the Card names and to one under it, typed or in its form, and asks anywhere else.
	shops := func(names ...string) []mandate.Mandate {
		return []mandate.Mandate{card(func(m *mandate.Mandate) { m.Grants[0].Purchase.Shops = names })}
	}
	boundless := card(func(m *mandate.Mandate) {
		m.Grants[0].Purchase.Mode, m.Grants[0].Purchase.AloneUpTo, m.Grants[0].Purchase.PerWeek = mandate.PurchaseWithinLimits, 0, 0
		m.Grants[0].Purchase.PerPurchase, m.Grants[0].Purchase.PerDayCount = 3000, 3
	})
	for name, c := range map[string]struct {
		cards []mandate.Mandate
		at    string
		want  bool
	}{
		"at the shop": {shops("shop.example"), "shop.example", true}, "at its checkout": {shops("shop.example"), "checkout.shop.example", true}, "at the second shop": {shops("pens.example", "shop.example"), "shop.example", true},
		"another site": {shops("shop.example"), "other.example", false}, "one that ends in its letters": {shops("shop.example"), "myshop.example", false}, "the shop, named under it": {shops("checkout.shop.example"), "shop.example", false},
		"another port": {shops("shop.example"), "shop.example:8443", false}, "no shop named": {shops(), "shop.example", false}, "no site said": {shops("shop.example"), "", false},
		"one Card of two names another": {append(shops("shop.example"), shops("pens.example")...), "shop.example", false}, "no total": {[]mandate.Mandate{boundless}, "shop.example", false},
	} {
		if goes, held := mandate.ToBuy(c.cards, call, []string{"75001"}, false, c.at, now); goes != c.want || !held {
			t.Errorf("the address, %s: goes %v, held %v", name, goes, held)
		}
		elsewhere, named := mandate.AddressElsewhere(c.cards, call, []string{"75001"}, c.at, now)
		if alone := !c.want && c.at != "" && name != "no total"; elsewhere != alone || named != (alone && name != "no shop named") {
			t.Errorf("the address, %s: elsewhere %v, a shop named %v", name, elsewhere, named)
		}
		if also, _ := mandate.AddressElsewhere(c.cards, call, []string{"75001", "call me"}, c.at, now); also {
			t.Errorf("the address and a message, %s: said to be the address alone", name)
		}
		if goes, _ := mandate.ToBuy(c.cards, call, nil, false, c.at, now); goes != (c.want || c.at == "") {
			t.Errorf("its form with nothing typed, %s: goes %v", name, goes)
		}
	}
}
