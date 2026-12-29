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
	return Rule{Tool: "pay", EachCall: Runs, Limits: limits, Purchase: &Purchase{Currency: "EUR", Ways: []string{mandate.WayCardOnPage}, Categories: []string{"stationery_stores_office_and_school_supply_stores"}}}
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

	// The shops they named are on the Card as KIFF keeps them, and are read back from it. The same shop said another way is no change;
	// one more is, and so is none.
	at := func(shops ...string) Rule {
		r := buyRule(all[0])
		p := *r.Purchase
		p.Shops = shops
		r.Purchase = &p
		return r
	}
	named, problems := write(buyingFrom(), at("https://www.Stationer.example/pens", "paper.example"))
	if shops := named.Cards[0].Grants[0].Purchase.Shops; len(problems) != 0 || !slices.Equal(shops, []string{"stationer.example", "paper.example"}) {
		t.Fatalf("the shops on the Card: %q %+v", shops, problems)
	}
	inForce.Grants[0].Purchase.Shops = []string{"stationer.example", "paper.example"}
	if read, ok := HeldBy(inForce); !ok || !slices.Equal(read[0].Buys.Shops, inForce.Grants[0].Purchase.Shops) {
		t.Errorf("a Card with shops read back: %+v %v", read, ok)
	}
	kept := at("stationer.example", "paper.example")
	for name, c := range map[string]struct {
		now  Rule
		same bool
	}{
		"said another way": {at("paper.example", "https://stationer.example"), true}, "one more": {at("paper.example", "stationer.example", "ink.example"), false}, "none": {at(), false},
	} {
		if got := sameButLimits(kept, c.now); got != c.same {
			t.Errorf("the shops, %s: the same is %v", name, got)
		}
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
		"a shop that many share":   {at("myshopify.com"), "purchase.shops", ""},
		"a shop said twice":        {at("stationer.example", "www.stationer.example"), "purchase.shops", ""},
		"a shop that's no address": {at("the pen shop"), "purchase.shops", ""},
		"nothing said of what":     {with(func(r *Rule) { r.Purchase = nil }), "purchase", ""},
		"a tool that pays nothing": {with(func(r *Rule) { r.Tool = "post" }), "purchase", ""},
		"no way to pay":            {with(func(r *Rule) { r.Purchase.Ways = nil }), "purchase.ways", "card_on_page"},
		"a way KIFF hasn't":        {with(func(r *Rule) { r.Purchase.Ways = []string{"cash"} }), "purchase.ways", "card_on_page"},
		"no kind of shop":          {with(func(r *Rule) { r.Purchase.Categories = nil }), "purchase.categories", "department_stores"},
		"a kind KIFF hasn't":       {with(func(r *Rule) { r.Purchase.Categories = []string{"book_stores", "any"} }), "purchase.categories", "department_stores"},
		"a kind twice":             {with(func(r *Rule) { r.Purchase.Categories = []string{"book_stores", "book_stores"} }), "purchase.categories", "department_stores"},
		"every kind there is":      {with(func(r *Rule) { r.Purchase.Categories = contract.ShopKindCodes() }), "purchase.categories", "department_stores"},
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

// Invariant: a Card buys by itself up to the figure its person said, inside their total, and only on an account where KIFF pays
// such a purchase; everywhere else every purchase asks
// Category: money
// Attack: an account KIFF doesn't pay for signs "by yourself up to €30"; the figure is written with no total around it; a total
// they said is never passed becomes one past which it asks; or the Card can't be read back, and the next change makes a second
// Refused: each of those is a Card that asks for every purchase, with what's never passed still refused
func TestABuyingRuleGoesAloneOnlyUpToTheirFigure(t *testing.T) {
	money := func(most int64, window, past string) Limit {
		return Limit{Of: Total, Most: most, Currency: "EUR", Window: window, Past: past}
	}
	upTo, month := money(3000, Each, PastAsks), money(20000, Month, PastAsks)
	paid := func(currency string) bool { return currency == "EUR" }
	for name, c := range map[string]struct {
		paid   func(string) bool
		each   string
		limits []Limit
		alone  int64
		month  int64
		never  int64
	}{
		"up to a figure, inside a total":     {paid, Runs, []Limit{upTo, month}, 3000, 20000, 0},
		"and never one over €100":            {paid, Runs, []Limit{money(10000, Each, PastRefused), upTo, month}, 3000, 20000, 10000},
		"on an account KIFF doesn't pay for": {nil, Runs, []Limit{upTo, month}, 0, 0, 0},
		"in a currency it doesn't pay":       {func(string) bool { return false }, Runs, []Limit{upTo, month}, 0, 0, 0},
		"with no total":                      {paid, Runs, []Limit{upTo}, 0, 0, 0},
		"with a count and no total":          {paid, Runs, []Limit{upTo, {Of: Count, Most: 3, Window: "calendar_day", Past: PastAsks}}, 0, 0, 0},
		"inside a total alone":               {paid, Runs, []Limit{month}, 20000, 20000, 0},
		"and never one over €50":             {paid, Runs, []Limit{money(5000, Each, PastRefused), month}, 5000, 20000, 5000},
		"and never one over more than it":    {paid, Runs, []Limit{money(30000, Each, PastRefused), month}, 20000, 20000, 30000},
		"with no figure at all":              {paid, Runs, nil, 0, 0, 0},
		"never one over €50, and no total":   {paid, Runs, []Limit{money(5000, Each, PastRefused)}, 0, 0, 5000},
		"with a count alone":                 {paid, Runs, []Limit{{Of: Count, Most: 3, Window: "calendar_day", Past: PastAsks}}, 0, 0, 0},
		"a total alone, that asks each time": {paid, Asks, []Limit{month}, 0, 0, 0},
		"that asks each time":                {paid, Asks, []Limit{upTo, month}, 0, 0, 0},
		"a total never passed":               {paid, Runs, []Limit{upTo, money(20000, Month, PastRefused)}, 0, 20000, 0},
		"a total under the figure":           {paid, Runs, []Limit{upTo, money(2000, "calendar_day", PastAsks), month}, 0, 0, 0},
		"never one over less than it":        {paid, Runs, []Limit{money(2000, Each, PastRefused), upTo, month}, 0, 0, 2000},
	} {
		f := buyingFrom()
		f.PaysAlone = c.paid
		r := buyRule(c.limits...)
		r.EachCall = c.each
		w, problems := write(f, r)
		if len(problems) != 0 || len(w.Cards) != 1 {
			t.Errorf("%s: %d Cards, %+v", name, len(w.Cards), problems)
			continue
		}
		p := w.Cards[0].Grants[0].Purchase
		mode := mandate.PurchaseAskEachTime
		if c.alone > 0 {
			mode = mandate.PurchaseAsksAbove
		}
		if p.Mode != mode || p.AloneUpTo != c.alone || p.PerMonth != c.month || p.PerPurchase != c.never {
			t.Errorf("%s: %+v", name, p)
		}
		if c.alone == 0 {
			continue
		}
		// Read back from the Card alone, it's what they said, and a change keeps its Card.
		held, ok := HeldBy(mandate.Mandate{ID: "c9", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney}},
			Purchase: &mandate.PurchaseRule{Mode: p.Mode, Currency: p.Currency, PerPurchase: p.PerPurchase, PerMonth: p.PerMonth, AloneUpTo: p.AloneUpTo, Ways: p.Ways, Categories: p.Categories}}}})
		if !ok || !slices.EqualFunc(held[0].Buys.Limits, c.limits, func(a, b Limit) bool { return Order(a, b) == 0 }) {
			t.Fatalf("%s, read back: %+v %v", name, held, ok)
		}
		f.Before, f.PaysAlone = held, nil
		if again, _ := write(f, r); again.Cards[0].ID != "c9" || again.Cards[0].Grants[0].Purchase.Mode != mandate.PurchaseAskEachTime {
			t.Errorf("%s, once KIFF no longer pays it: %+v", name, again.Cards[0])
		}
	}
}

// Invariant: where a purchase goes by itself, the page tool of that very connection stands on the same Card, under the same yes;
// everywhere else it asks at each call
// Category: authority
// Attack: a taf that asks before each purchase, or one on an account KIFF doesn't pay for, clicks by itself; the clicks of
// another shop, or of another connection, go under this one's yes; or a figure the person gave for the clicks is dropped
// Refused: each stays on the Card that asks, and the Card that buys is read back as it was written
func TestThePagesOfAPurchaseGoUnderItsYes(t *testing.T) {
	buy := Rule{Tool: "browse_pay_k3x9", EachCall: Runs, Purchase: buyRule().Purchase, Limits: []Limit{
		{Of: Total, Most: 3000, Currency: "EUR", Window: Each, Past: PastAsks}, {Of: Total, Most: 10000, Currency: "EUR", Window: "rolling_7d", Past: PastAsks}}}
	act := Rule{Tool: "browse_act_k3x9", EachCall: Runs}
	from := func(change func(*From)) From {
		page := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true}
		f := From{Agent: "rae", Domain: "gateway", Pays: contract.IsBrowsePay, PaysAlone: func(c string) bool { return c == "EUR" },
			Classes: map[string]tooloutcome.ToolClass{"browse_pay_k3x9": {Class: mandate.ClassMoney}, "browse_act_k3x9": page, "browse_act_q1q1": page}}
		if change != nil {
			change(&f)
		}
		return f
	}
	asksEach, counted, other := buy, act, act
	asksEach.EachCall = Asks
	counted.Limits = []Limit{{Of: Count, Most: 20, Window: "calendar_day", Past: PastAsks}}
	other.Tool = "browse_act_q1q1"
	theirs := act
	theirs.EachCall = Asks
	for name, c := range map[string]struct {
		from  From
		rules []Rule
		under bool
	}{
		"beside its purchase":                {from(nil), []Rule{buy, act}, true},
		"a purchase that asks each time":     {from(nil), []Rule{asksEach, act}, false},
		"an account KIFF doesn't pay for":    {from(func(f *From) { f.PaysAlone = nil }), []Rule{buy, act}, false},
		"another connection's":               {from(nil), []Rule{buy, other}, false},
		"with no purchase":                   {from(nil), []Rule{act}, false},
		"said to ask":                        {from(nil), []Rule{buy, theirs}, false},
		"with a figure of its own":           {from(nil), []Rule{buy, counted}, false},
		"with a kind its person signed once": {from(func(f *From) { f.Kinds = map[string]Kind{"browse_act_k3x9": {Kind: "read", From: "person"}} }), []Rule{buy, act}, false},
	} {
		w, problems := write(c.from, c.rules...)
		if len(problems) != 0 {
			t.Errorf("%s: %+v", name, problems)
			continue
		}
		page := c.rules[len(c.rules)-1].Tool
		under, apart := false, false
		for _, card := range w.Cards {
			buys := slices.ContainsFunc(card.Grants, func(g contract.CardGrant) bool { return g.Purchase != nil })
			for _, g := range card.Grants {
				if g.Action == page {
					under, apart = under || buys, apart || !buys
					if buys && (len(g.Opens) != 1 || g.Opens[0].Class != mandate.ClassIrreversible) {
						t.Errorf("%s: what a purchase doesn't need is refused there, and never asked: %+v", name, g)
					}
				}
			}
		}
		if under != c.under || apart == c.under {
			t.Errorf("%s: on the Card that buys %v, on another %v", name, under, apart)
		}
		if c.under && (len(w.Cards) != 1 || len(w.AsksAnyway) != 0) {
			t.Errorf("%s: %d Cards, and said to ask: %+v", name, len(w.Cards), w.AsksAnyway)
		}
	}
	// Read back it's one Card that buys, with its pages; and with anything else beside the pay it's no Card a rule makes.
	pay := mandate.Grant{Action: "browse_pay_k3x9", Opens: []mandate.Opening{{Class: mandate.ClassMoney}},
		Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 3000, PerWeek: 10000, Ways: buy.Purchase.Ways, Categories: buy.Purchase.Categories}}
	open := []mandate.Opening{{Class: mandate.ClassIrreversible}}
	for action, want := range map[string]bool{"browse_act_k3x9": true, "browse_act_q1q1": false, "send_mail": false} {
		held, ok := HeldBy(mandate.Mandate{ID: "c9", OnExceed: mandate.OnExceedOwner, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}, Grants: []mandate.Grant{pay, {Action: action, Opens: open}}})
		if ok != want || want && held[0].Buys.FillsIn != action {
			t.Errorf("read back with %s: %v %+v", action, ok, held)
		}
	}
}

// Invariant: where every purchase asks though its rule says it runs, KIFF says why, what would let it run, and each figure of
// theirs that is on no Card; and given what's missing, it runs
// Category: money, truth
// Attack: "30 euros by yourself, 100 a week" on an account KIFF pays nothing alone for: the Card asks each time and holds no
// figure, and its person is told that both are on it
// Refused: each such figure is named, and none that a Card does hold
func TestAPurchaseThatAsksAnywayNamesTheFiguresOnNoCard(t *testing.T) {
	money := func(most int64, window, past string) Limit {
		return Limit{Of: Total, Most: most, Currency: "EUR", Window: window, Past: past}
	}
	each, week, day := money(3000, Each, PastAsks), money(10000, "rolling_7d", PastAsks), money(9000, "calendar_day", PastRefused)
	paid := func(string) bool { return true }
	for name, c := range map[string]struct {
		paid   func(string) bool
		limits []Limit
		why    string // "": it isn't one of them
		needs  []string
		unused []Limit
	}{
		"KIFF pays none alone here":             {nil, []Limit{each, week}, WhyPaid, nil, []Limit{each, week}},
		"the same, with one that refuses":       {nil, []Limit{each, day}, WhyPaid, nil, []Limit{each}},
		"no total":                              {paid, []Limit{each}, WhyBuys, []string{NeedsTotal}, []Limit{each}},
		"no figure for each":                    {paid, []Limit{week}, "", nil, nil},
		"no figure":                             {paid, nil, WhyBuys, []string{NeedsTotal}, nil},
		"one for each over the total":           {paid, []Limit{money(20000, Each, PastAsks), week}, WhyBuys, []string{NeedsEach}, []Limit{money(20000, Each, PastAsks), week}},
		"a day's total past which it's refused": {paid, []Limit{each, week, day}, WhyRefuses, nil, []Limit{each, week}},
		"up to a figure, inside a total":        {paid, []Limit{each, week}, "", nil, nil},
	} {
		f := buyingFrom()
		f.PaysAlone = c.paid
		w, problems := write(f, buyRule(c.limits...))
		if len(problems) != 0 || len(w.Cards) != 1 {
			t.Fatalf("%s: %+v", name, problems)
		}
		if asks := w.Cards[0].Grants[0].Purchase.Mode == mandate.PurchaseAskEachTime; asks != (c.why != "") || (c.why == "") != (len(w.AsksAnyway) == 0) {
			t.Errorf("%s: asks %v, and said %+v", name, asks, w.AsksAnyway)
			continue
		}
		if c.why == "" {
			if len(w.OnNoCard) != 0 {
				t.Errorf("%s: its figures are on the Card, and said on none: %+v", name, w.OnNoCard)
			}
			continue
		}
		a := w.AsksAnyway[0]
		if len(w.AsksAnyway) != 1 || a.Tool != "pay" || a.Why != c.why || !slices.Equal(a.Needs, c.needs) || !slices.EqualFunc(offOf(w), c.unused, func(x, y Limit) bool { return Order(x, y) == 0 }) {
			t.Errorf("%s: said %+v", name, a)
		}
		if len(a.Needs) == 0 {
			continue
		}
		// Given that, it runs.
		given := slices.DeleteFunc(slices.Clone(c.limits), func(l Limit) bool { return l.Window == Each && slices.Contains(a.Needs, NeedsEach) })
		for _, n := range a.Needs {
			given = append(given, map[string]Limit{NeedsEach: each, NeedsTotal: week}[n])
		}
		if w, _ := write(f, buyRule(given...)); len(w.AsksAnyway) != 0 {
			t.Errorf("%s: given what it needs, still %+v", name, w.AsksAnyway)
		}
	}
	asking := buyRule(each, week)
	asking.EachCall = Asks
	// Agreed to ask each time, it's no surprise that it asks; but their figures are on no Card all the same.
	if w, _ := write(buyingFrom(), asking); len(w.AsksAnyway) != 0 || len(offOf(w)) != 2 {
		t.Errorf("said to ask by its owner: %+v, on no Card %+v", w.AsksAnyway, w.OnNoCard)
	}
}

// offOf is the figures w holds on no Card.
func offOf(w Written) (out []Limit) {
	for _, o := range w.OnNoCard {
		out = append(out, o.Limits...)
	}
	return out
}
