package cardrules

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

func buyingFrom() From {
	return From{Agent: "rae", Domain: "gateway", Pays: func(a string) bool { return strings.HasPrefix(a, "pay") },
		Classes: map[string]tooloutcome.ToolClass{"pay": {Class: mandate.ClassMoney}, "pay2": {Class: mandate.ClassMoney}, "post": {Class: mandate.ClassWrite}}}
}

func buyRule(limits ...Limit) Rule {
	return Rule{Tool: "pay", EachCall: Runs, Limits: limits, Purchase: &Purchase{Currency: "EUR", Ways: []string{mandate.WayCardOnPage}, Categories: []string{"stationery"}}}
}

// Invariant: what a rule says of buying is on the one Card that buys, and a figure is on it only where past it they said refused
// Category: authority
// Attack: a figure past which they're asked becomes a refusal; a limit KIFF has no field for is dropped in silence; a purchase
// is written as one that runs by itself, which is never paid
// Refused: every purchase asks; each limit has its field, or is a Problem that says what KIFF can hold
func TestABuyingRuleIsOneCardThatAsks(t *testing.T) {
	all := []Limit{{Of: Total, Most: 3000, Currency: "EUR", Window: Each, Past: PastRefused}, {Of: Total, Most: 9000, Currency: "EUR", Window: "calendar_day", Past: PastRefused},
		{Of: Count, Most: 3, Window: "calendar_day", Past: PastRefused}, {Of: Count, Most: 2, Window: "rolling_1h", Past: PastRefused}}
	w, problems := write(buyingFrom(), buyRule(all...), Rule{Tool: "post", EachCall: Runs})
	if len(problems) != 0 || len(w.Cards) != 2 {
		t.Fatalf("%d Cards, %+v", len(w.Cards), problems)
	}
	i := slices.IndexFunc(w.Cards, func(c contract.Card) bool { return c.Grants[0].Purchase != nil })
	c := w.Cards[i]
	p := c.Grants[0].Purchase
	if p.Mode != mandate.PurchaseAskEachTime || p.PerPurchase != 3000 || p.PerDay != 9000 || p.PerDayCount != 3 || p.PerHour != 2 || c.OnExceed != mandate.OnExceedOwner || len(c.Aggregates) != 0 {
		t.Errorf("written: %+v on %+v", p, c)
	}
	if w, _ := write(buyingFrom(), buyRule(Limit{Of: Total, Most: 3000, Currency: "EUR", Window: Each, Past: PastAsks})); w.Cards[0].Grants[0].Purchase.PerPurchase != 0 {
		t.Errorf("a figure that asks is on the Card, where KIFF refuses past it: %+v", w.Cards[0].Grants[0].Purchase)
	}

	// Read back, and written again, it's the same Card, with the address its owner signed and its own wait.
	home := &mandate.DeliveryAddress{Line1: "1 Rue X", PostalCode: "69003", City: "Lyon", Country: "FR"}
	inForce := mandate.Mandate{ID: "c9", OnExceed: mandate.OnExceedOwner, HoldExpiry: 2 * time.Hour, Grants: []mandate.Grant{{Action: "pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney}},
		Purchase: &mandate.PurchaseRule{Mode: p.Mode, Currency: p.Currency, PerPurchase: 3000, PerDay: 9000, PerDayCount: 3, PerHour: 2, Ways: p.Ways, Categories: p.Categories, DeliverTo: home}}}}
	read, ok := HeldBy(inForce)
	held := read[0]
	if !ok || held.Buys == nil || !slices.EqualFunc(held.Buys.Limits, all, func(a, b Limit) bool { return Order(a, b) == 0 }) {
		t.Fatalf("read back: %+v %v", held, ok)
	}
	f := buyingFrom()
	f.Before = []Held{held}
	again, _ := write(f, buyRule(all[0]))
	if c := again.Cards[0]; c.ID != "c9" || c.HoldExpiry != "2h" || c.Grants[0].Purchase.DeliverTo == nil || c.Grants[0].Purchase.DeliverTo.Line1 != home.Line1 || len(again.Ends) != 0 {
		t.Errorf("changed: %+v, ends %v", c, again.Ends)
	}
	f.DeliverTo = &contract.CardAddress{Line1: "2 Rue Y", PostalCode: "69003", City: "Lyon", Country: "FR"}
	if again, _ = write(f, buyRule(all[0])); again.Cards[0].Grants[0].Purchase.DeliverTo.Line1 != "2 Rue Y" {
		t.Error("the address they said now isn't on the Card")
	}

	with := func(change func(*Rule)) Rule {
		r := buyRule(all[0])
		r.Limits = slices.Clone(r.Limits)
		p := *r.Purchase
		r.Purchase = &p
		change(&r)
		return r
	}
	for name, c := range map[string]struct {
		rule  Rule
		field string
		can   string
	}{
		"nothing said of what":     {with(func(r *Rule) { r.Purchase = nil }), "purchase", ""},
		"a tool that pays nothing": {with(func(r *Rule) { r.Tool = "post" }), "purchase", ""},
		"no way to pay":            {with(func(r *Rule) { r.Purchase.Ways = nil }), "purchase.ways", "card_on_page"},
		"a way KIFF hasn't":        {with(func(r *Rule) { r.Purchase.Ways = []string{"cash"} }), "purchase.ways", "card_on_page"},
		"no kind of shop":          {with(func(r *Rule) { r.Purchase.Categories = nil }), "purchase.categories", ""},
		"no currency":              {with(func(r *Rule) { r.Purchase.Currency = "" }), "purchase.currency", ""},
		"a figure in another":      {with(func(r *Rule) { r.Limits[0].Currency = "USD" }), "limits[0].currency", "EUR"},
		"an hour's total":          {with(func(r *Rule) { r.Limits[0].Window = "rolling_1h" }), "limits[0].window", Month},
		"for each shop":            {with(func(r *Rule) { r.Limits[0].Per = "shop" }), "limits[0].per", ""},
		"of the tool's own amount": {with(func(r *Rule) { r.Limits[0].Of = "sum(amount)" }), "limits[0].of", Total},
		"a limit of none":          {with(func(r *Rule) { r.Limits[0].Most = 0 }), "limits[0].most", Asks},
		"more than a Card can count": {with(func(r *Rule) {
			r.Limits[0] = Limit{Of: Count, Most: 1 << 40, Window: "calendar_day", Past: PastRefused}
		}), "limits[0].most", Asks},
	} {
		w, problems := write(buyingFrom(), c.rule)
		if len(w.Cards) != 0 || !slices.ContainsFunc(problems, func(p Problem) bool {
			return p.Field == c.field && p.Why != "" && strings.Contains(strings.Join(p.Can, " "), c.can)
		}) {
			t.Errorf("%s: %+v, want one about %s", name, problems, c.field)
		}
	}
	two := buyRule()
	two.Tool = "pay2"
	if _, problems := write(buyingFrom(), buyRule(), two); len(problems) != 1 || problems[0].Field != "purchase" {
		t.Errorf("two rules that buy: %+v", problems)
	}
}
