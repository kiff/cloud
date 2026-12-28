package cardrules

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// inForceOf is cards as they stand once they're signed.
func inForceOf(t *testing.T, cards []contract.Card) []Held {
	t.Helper()
	quantity := func(s, per string) mandate.Quantity {
		q, err := mandate.ParseQuantity(s)
		if err != nil {
			t.Fatal(err)
		}
		q.Per = per
		return q
	}
	var out []Held
	for _, c := range cards {
		m := mandate.Mandate{ID: c.ID, OnExceed: c.OnExceed}
		m.HoldExpiry, _ = time.ParseDuration(c.HoldExpiry)
		for _, g := range c.Grants {
			one := mandate.Grant{Action: g.Action, Kind: g.Kind, KindFrom: g.KindFrom}
			for _, p := range g.PerActionMax {
				one.PerAction = append(one.PerAction, mandate.PerActionLimit{Quantity: quantity(p.Quantity, ""), Max: p.Max})
			}
			for _, o := range g.Opens {
				one.Opens = append(one.Opens, mandate.Opening{Class: o.Class, Argument: o.Argument, Value: o.Value, Within: o.Within})
			}
			if p := g.Purchase; p != nil {
				one.Purchase = &mandate.PurchaseRule{Mode: p.Mode, Currency: p.Currency, Ways: p.Ways, Categories: p.Categories, AloneUpTo: p.AloneUpTo,
					PerPurchase: p.PerPurchase, PerDay: p.PerDay, PerWeek: p.PerWeek, PerMonth: p.PerMonth, PerDayCount: p.PerDayCount, PerHour: p.PerHour}
			}
			m.Grants = append(m.Grants, one)
		}
		for _, a := range c.Aggregates {
			m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: quantity(a.Quantity, a.Per), Limit: a.Limit, Window: mandate.Window(a.Window), Measure: mandate.Measure(a.Measure)})
		}
		held, ok := HeldBy(m)
		if !ok {
			t.Fatalf("no rule makes %+v", c)
		}
		out = append(out, held...)
	}
	return out
}

// works is a taf at work: a deposit that asks past 135 in a day and is refused past 410, an invoice with 50 in a week that a deposit
// counts toward, a look that runs, a message that asks, and one that asks and waits longer.
func works(t *testing.T) (f From, actions []Action) {
	t.Helper()
	classes := map[string]tooloutcome.ToolClass{}
	for _, a := range []string{"deposit", "invoice"} {
		classes[a+"_k3f9"] = tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, Amount: "amount", AmountUnit: "EUR"}
	}
	classes["look_k3f9"] = tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true}
	for _, a := range []string{"post_k3f9", "mail_k3f9", "post_z9zz", "stock_k3f9"} {
		classes[a] = tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true}
	}
	f = From{Agent: "rae", Domain: "gateway", Classes: classes, Kinds: map[string]Kind{}, Taken: func(string) bool { return false }}
	for _, a := range []string{"deposit", "invoice", "look", "mail", "stock"} {
		actions = append(actions, Action{Tool: a, On: "Shop", Action: a + "_k3f9"})
	}
	actions = append(actions, Action{Tool: "post", On: "Shop", Action: "post_k3f9"}, Action{Tool: "post", On: "Other", Action: "post_z9zz"})
	w, problems := Write(f, []Rule{
		{Tool: "deposit", EachCall: Runs, Limits: []Limit{eur(13500, "calendar_day", PastAsks), eur(41000, "calendar_day", PastRefused), eur(5000, "rolling_7d", PastAsks, "invoice")}},
		{Tool: "invoice", EachCall: Runs},
		{Tool: "look", EachCall: Runs},
		{Tool: "post", On: "Shop", EachCall: Asks},
		{Tool: "mail", EachCall: Asks, Wait: "2h"},
	}, slices.DeleteFunc(slices.Clone(actions), func(a Action) bool { return a.Tool == "stock" || a.On == "Other" }))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	f.Before = inForceOf(t, w.Cards)
	ids := map[string]bool{}
	for _, c := range w.Cards {
		ids[c.ID] = true
	}
	f.Taken = func(id string) bool { return ids[id] }
	return f, actions
}

func eur(most int64, window, past string, with ...string) Limit {
	l := Limit{Of: "sum(amount)", Most: most, Currency: "EUR", Window: window, Past: past}
	for _, w := range with {
		l.With = append(l.With, Other{Tool: w})
	}
	return l
}

// toldOf is a Card in one line.
func toldOf(c contract.Card) string {
	var parts []string
	for _, g := range c.Grants {
		s := strings.TrimSuffix(g.Action, "_k3f9")
		for _, p := range g.PerActionMax {
			s += fmt.Sprintf(" each %d", p.Max)
		}
		if p := g.Purchase; p != nil {
			s += fmt.Sprintf(" alone %d day %d week %d of %s", p.AloneUpTo, p.PerDay, p.PerWeek, strings.Join(p.Categories, "+"))
		}
		parts = append(parts, s)
	}
	for _, a := range c.Aggregates {
		parts = append(parts, fmt.Sprintf("%s %d %s", a.Quantity, a.Limit, a.Window))
	}
	return strings.Join(append(parts, c.OnExceed, c.HoldExpiry), ", ")
}

func toldRules(rules []Rule, stays []Stay) string {
	var out []string
	for i, r := range rules {
		s := strings.TrimSuffix(r.Tool+"/"+r.On, "/") + " " + r.EachCall
		if stays[i].EachCall {
			s += "="
		}
		for j, l := range r.Limits {
			s += fmt.Sprintf(" [%s %d", l.name(), l.Most)
			for _, o := range l.With {
				s += " +" + o.Tool
			}
			s += "]"
			if slices.Contains(stays[i].Limits, j) {
				s += "="
			}
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

// Invariant: a change writes the Card of what its owner named, and every other Card, figure and wait stands as they signed it
// Category: money, the yes
// Attack: "ask me past 100, not 135" moves the 410 too, or starts the day's count again, or has the look signed anew; a tool taken
// away takes a total over two with it; a wait nobody mentioned falls back to a day
// Refused: only what differs with the change from what stands without it is written, under the id it has; the rest is in the rules
// that are answered, each marked as it was
func TestAChangeWritesWhatItNamesAndNothingElse(t *testing.T) {
	name := func(l Limit) *Name { n := l.name(); return &n }
	const (
		dep   = "deposit runs= [sum(amount) calendar_day asks 13500]= [sum(amount) calendar_day refused 41000]= [sum(amount) rolling_7d asks 5000 +invoice]="
		rest  = "; invoice runs=; look runs=; mail asks=; post/Shop asks="
		inDay = "sum(amount) calendar_day "
	)
	for _, c := range []struct {
		what   string
		change Change
		cards  []string // each Card written, and whether under an id in force
		ends   int
		rules  string
	}{
		{"one of two figures", Change{Put: []Put{{Tool: "deposit", Limits: puts(eur(10000, "calendar_day", PastAsks))}}},
			[]string{"same: deposit, sum(amount) 10000 calendar_day, owner, 24h"}, 0,
			"deposit runs= [" + inDay + "asks 10000] [" + inDay + "refused 41000]= [sum(amount) rolling_7d asks 5000 +invoice]=" + rest},
		{"a total, by its other tool", Change{Put: []Put{{Tool: "invoice", Limits: puts(eur(7000, "rolling_7d", PastAsks))}}},
			[]string{"same: deposit, invoice, sum(amount) 7000 rolling_7d, owner, 24h"}, 0,
			"deposit runs= [" + inDay + "asks 13500]= [" + inDay + "refused 41000]=; invoice runs= [sum(amount) rolling_7d asks 7000 +deposit]; look runs=; mail asks=; post/Shop asks="},
		{"a limit away", Change{Away: []Away{{Tool: "deposit", Limit: name(eur(0, "calendar_day", PastRefused))}}},
			nil, 1, "deposit runs= [" + inDay + "asks 13500]= [sum(amount) rolling_7d asks 5000 +invoice]=" + rest},
		{"a tool away", Change{Away: []Away{{Tool: "look"}}}, nil, 1, dep + "; invoice runs=; mail asks=; post/Shop asks="},
		{"one of a total's tools away", Change{Away: []Away{{Tool: "deposit"}}},
			[]string{"same: invoice, sum(amount) 5000 rolling_7d, owner, 24h"}, 2,
			"invoice runs= [sum(amount) rolling_7d asks 5000]; look runs=; mail asks=; post/Shop asks="},
		{"another tool", Change{Put: []Put{{Tool: "stock", EachCall: Asks}}},
			[]string{"same: post, stock, count 0 calendar_day, owner, 24h"}, 0, dep + rest + "; stock asks"},
		{"the same tool of another account", Change{Put: []Put{{Tool: "post", On: "Other", EachCall: Runs}}},
			[]string{"same: look, post_z9zz, owner, 24h"}, 0, dep + "; invoice runs=; look runs=; mail asks=; post/Other runs; post/Shop asks="},
		{"what each call does", Change{Put: []Put{{Tool: "mail", EachCall: Runs}}},
			[]string{"same: look, mail, owner, 24h"}, 1, dep + "; invoice runs=; look runs=; mail runs; post/Shop asks="},
		{"a limit that stood over two is of one", Change{Put: []Put{{Tool: "deposit", Limits: puts(Limit{Of: "sum(amount)", Window: "rolling_7d", Past: PastAsks, With: []Other{}})}}},
			[]string{"same: deposit, sum(amount) 5000 rolling_7d, owner, 24h", "same: invoice, post, count 0 calendar_day, owner, 24h"}, 0, ""},
		{"nothing", Change{Put: []Put{{Tool: "deposit", Limits: puts(eur(13500, "calendar_day", PastAsks))}}}, nil, 0,
			dep + rest},
	} {
		f, actions := works(t)
		got, problems := Apply(f, c.change, actions)
		if len(problems) > 0 {
			t.Errorf("%s: %+v", c.what, problems)
			continue
		}
		var cards []string
		for _, card := range got.Cards {
			id := "new"
			if f.Taken(card.ID) {
				id = "same"
			}
			cards = append(cards, id+": "+toldOf(card))
		}
		slices.Sort(cards)
		if want := slices.Sorted(slices.Values(c.cards)); !slices.Equal(cards, want) || len(got.Ends) != c.ends {
			t.Errorf("%s:\n  wrote %q, ends %d\n  want  %q, ends %d", c.what, cards, len(got.Ends), want, c.ends)
		}
		if told := toldRules(got.Rules, got.Stays); c.rules != "" && told != c.rules {
			t.Errorf("%s:\n  %s\n  want\n  %s", c.what, told, c.rules)
		}
	}
}

// Invariant: a change that names what isn't there, or what two are, is told so by name, all of it at once, and nothing is guessed
// Category: truth, money
// Attack: "take the weekly limit away" takes the day's; "stop posting" stops both accounts' or one KIFF picks; the second of two
// words for one limit wins
// Refused: each by its code with what's there, and no Card is written
func TestWhatAChangeCantNameIsSaidAtOnce(t *testing.T) {
	f, actions := works(t)
	got, problems := Apply(f, Change{
		Away: []Away{{Tool: "refund"}, {Tool: "deposit", Limit: &Name{Of: "sum(amount)", Window: "rolling_1h", Past: PastAsks}}, {Tool: "look"}, {Tool: "look"}},
		Put:  []Put{{Tool: "post", EachCall: Runs}, {Tool: "deposit", Limits: puts(eur(1, "calendar_day", PastAsks), eur(2, "calendar_day", PastAsks))}, {Tool: "tidy", EachCall: Runs}},
	}, actions)
	var said []string
	for _, p := range problems {
		said = append(said, p.Code+" "+p.Tool+" "+p.Field+" "+strings.Join(p.Can, "|"))
	}
	want := []string{
		"not_there refund tool deposit|invoice|look|mail|post on Shop",
		"not_there deposit limit sum(amount) calendar_day asks|sum(amount) calendar_day refused|sum(amount) rolling_7d asks",
		"twice look tool ",
		"two_fit post on on Shop|on Other",
		"twice deposit limits[1] ",
		"not_there tidy tool deposit|invoice|look|mail|post on Shop",
	}
	if !slices.Equal(said, want) || len(got.Cards)+len(got.Ends) != 0 {
		t.Errorf("said\n%s\nwant\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}

	// Two of one name, one of the tool's own and one it shares: which is said by the tools it counts.
	f, actions = works(t)
	both := Change{Put: []Put{{Tool: "deposit", Limits: puts(eur(9000, "rolling_7d", PastAsks))}}}
	w, _ := Apply(f, Change{Put: []Put{{Tool: "deposit", Limits: puts(Limit{Of: "sum(amount)", Most: 6000, Currency: "EUR", Window: "rolling_7d", Past: PastRefused})}}}, actions)
	if len(w.Cards) != 1 {
		t.Fatalf("%+v", w.Cards)
	}
	f.Before = append(f.Before, inForceOf(t, []contract.Card{func() contract.Card {
		c := w.Cards[0]
		c.ID, c.OnExceed, c.HoldExpiry = "own", mandate.OnExceedOwner, "24h"
		return c
	}()})...)
	if _, problems = Apply(f, both, actions); len(problems) != 1 || problems[0].Code != TwoFit || len(problems[0].Can) != 2 {
		t.Errorf("two of one name: %+v", problems)
	}
	both.Put[0].Limits[0].With = []Other{}
	if w, problems = Apply(f, both, actions); len(problems) != 0 || len(w.Cards) != 1 || w.Cards[0].ID != "own" {
		t.Errorf("the tool's own: %+v %+v", w.Cards, problems)
	}
}

// Invariant: a purchase's figure moves alone, and the week its owner gave stands
// Category: money
// Attack: "up to 3 euros by yourself" on a Card of 2 each and 100 a week comes back with a week of 10,000, called one that was kept
// Refused: the Card KIFF writes has the 3 and the 100, and only the 3 is said as changed; a kind of shop alone is a change
func TestAPurchasesOtherFiguresStand(t *testing.T) {
	f := buyingFrom()
	f.PaysAlone = func(string) bool { return true }
	rule := buyRule(Limit{Of: Total, Most: 200, Currency: "EUR", Window: Each, Past: PastAsks}, Limit{Of: Total, Most: 10000, Currency: "EUR", Window: "rolling_7d", Past: PastAsks})
	rule.EachCall = Runs
	actions := []Action{{Tool: rule.Tool, On: "Browser", Action: rule.Tool}}
	w, problems := Write(f, []Rule{rule}, actions)
	if len(problems) > 0 || len(w.Cards) != 1 {
		t.Fatalf("%+v %+v", w, problems)
	}
	f.Before, f.Taken = inForceOf(t, w.Cards), func(id string) bool { return id == w.Cards[0].ID }
	for what, c := range map[string]struct {
		put  Put
		want string
	}{
		"three by itself": {Put{Limits: puts(Limit{Of: Total, Most: 300, Currency: "EUR", Window: Each, Past: PastAsks})}, "alone 300 day 0 week 10000 of " + strings.Join(rule.Purchase.Categories, "+")},
		"another shop":    {Put{Purchase: &Purchase{Categories: []string{"book_stores"}}}, "alone 200 day 0 week 10000 of book_stores"},
	} {
		c.put.Tool = rule.Tool
		got, problems := Apply(f, Change{Put: []Put{c.put}}, actions)
		if len(problems) > 0 || len(got.Cards) != 1 || got.Cards[0].ID != w.Cards[0].ID || !strings.Contains(toldOf(got.Cards[0]), c.want) {
			t.Errorf("%s: %+v %+v, want %s", what, got.Cards, problems, c.want)
			continue
		}
		week := slices.IndexFunc(got.Rules[0].Limits, func(l Limit) bool { return l.Window == "rolling_7d" })
		if week < 0 || got.Rules[0].Limits[week].Most != 10000 || !slices.Contains(got.Stays[0].Limits, week) || got.Stays[0].EachCall != (c.put.Purchase == nil) {
			t.Errorf("%s: %s", what, toldRules(got.Rules, got.Stays))
		}
	}
	bare := Put{Tool: rule.Tool, Limits: puts(Limit{Of: Total, Most: 30000, Window: Each, Past: PastAsks})}
	if got, problems := Apply(f, Change{Put: []Put{bare}}, actions); len(problems) != 1 || problems[0].Field != "limits[0].currency" || len(got.Cards) != 0 {
		t.Errorf("a new figure of nothing: %+v %+v", got.Cards, problems)
	}
}

// Invariant: a new address alone is a change, of where the purchases go and of nothing else
// Category: money, the yes
// Attack: "deliver to my new address" is answered with "these rules are in force already", and the next parcel goes to the old one;
// or a second Card buys beside the first
// Refused: the Card that buys is written with the address its owner gave, or with none while it waits for theirs
func TestANewAddressAloneIsAChange(t *testing.T) {
	f := buyingFrom()
	rule := buyRule(Limit{Of: Total, Most: 200, Currency: "EUR", Window: Each, Past: PastRefused})
	actions := []Action{{Tool: rule.Tool, On: "Browser", Action: rule.Tool}, {Tool: "other_pay", On: "Browser", Action: "other_pay"}}
	w, problems := Write(f, []Rule{rule}, actions[:1])
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	f.Before, f.Taken = inForceOf(t, w.Cards), func(string) bool { return true }
	f.Before[0].Buys.DeliverTo = &mandate.DeliveryAddress{Name: "Ada", Line1: "1 rue de l'Exemple", City: "Paris", Country: "FR"}
	if got, problems := Apply(f, Change{}, actions); len(problems) != 0 || len(got.Cards)+len(got.Ends) != 0 {
		t.Errorf("nothing: %+v %+v", got, problems)
	}
	theirs, waits := f, f
	theirs.DeliverTo, waits.Redelivers = &contract.CardAddress{Name: "Ada", Line1: "2 rue de l'Exemple", City: "Paris", Country: "FR"}, true
	for _, c := range []struct {
		f    From
		want string
	}{{theirs, "2 rue de l'Exemple"}, {waits, ""}} {
		got, problems := Apply(c.f, Change{}, actions)
		if len(problems) != 0 || len(got.Cards) != 1 || got.Cards[0].ID != w.Cards[0].ID || !got.Stays[0].EachCall {
			t.Fatalf("%q: %+v %+v", c.want, got, problems)
		}
		line := ""
		if to := got.Cards[0].Grants[0].Purchase.DeliverTo; to != nil {
			line = to.Line1
		}
		if line != c.want {
			t.Errorf("it's delivered to %q, want %q", line, c.want)
		}
	}
	if _, problems := Apply(f, Change{Put: []Put{{Tool: "other_pay", EachCall: Asks, Purchase: rule.Purchase}}}, actions); len(problems) != 1 || problems[0].Field != "purchase" {
		t.Errorf("a second that buys: %+v", problems)
	}
}

// Invariant: a tool whose app isn't connected now stays as it was signed, and nobody has to connect it to change another
// Category: the yes, truth
// Attack: a change of a deposit's figure takes a tool off since its app was disconnected that day; or a sum on it is said in a
// currency nobody can read; or it gets a new rule that KIFF can't hold
// Refused: it stands, whole; what's new on it is refused, by name; it goes only where its owner says so
func TestAToolWhoseAppIsGoneStands(t *testing.T) {
	gone := func(names ...string) (From, []Action) {
		f, actions := works(t)
		for _, n := range names {
			delete(f.Classes, n)
			actions = slices.DeleteFunc(actions, func(a Action) bool { return a.Action == n })
		}
		f.Gone = func(a string) bool { return slices.Contains(names, a) }
		return f, actions
	}
	f, actions := gone("look_k3f9", "mail_k3f9")
	got, problems := Apply(f, Change{Put: []Put{{Tool: "deposit", Limits: puts(eur(10000, "calendar_day", PastAsks))}}}, actions)
	if len(problems) != 0 || len(got.Cards) != 1 || len(got.Ends) != 0 || !strings.Contains(toldRules(got.Rules, got.Stays), "look_k3f9 runs=; mail_k3f9 asks=") {
		t.Errorf("a figure beside it: %+v %+v %s", got.Cards, problems, toldRules(got.Rules, got.Stays))
	}
	got, problems = Apply(f, Change{Put: []Put{{Tool: "stock", EachCall: Runs}}}, actions)
	if len(problems) != 0 || len(got.Cards) != 1 || !strings.HasPrefix(toldOf(got.Cards[0]), "look, stock") {
		t.Errorf("another on its Card: %+v %+v", got.Cards, problems)
	}
	if got, problems = Apply(f, Change{Away: []Away{{Tool: "look_k3f9"}}}, actions); len(problems) != 0 || len(got.Cards) != 0 || len(got.Ends) != 1 {
		t.Errorf("taken away: %+v %+v", got, problems)
	}
	if _, problems = Apply(f, Change{Put: []Put{{Tool: "look_k3f9", EachCall: Asks}}}, actions); len(problems) != 1 || problems[0].Code != NotConnected {
		t.Errorf("something new of it: %+v", problems)
	}

	f, actions = gone("invoice_k3f9")
	if got, problems = Apply(f, Change{Put: []Put{{Tool: "mail", EachCall: Runs}}}, actions); len(problems) != 0 || len(got.Cards) != 1 || !strings.Contains(toldRules(got.Rules, got.Stays), "5000 +invoice_k3f9]=") {
		t.Errorf("a sum it's counted in stands: %+v %s", problems, toldRules(got.Rules, got.Stays))
	}
	if _, problems = Apply(f, Change{Put: []Put{{Tool: "deposit", Limits: puts(eur(10000, "rolling_7d", PastAsks))}}}, actions); len(problems) != 1 || problems[0].Code != NotConnected || problems[0].Tool != "deposit" {
		t.Errorf("a sum it's counted in, changed: %+v", problems)
	}
	if got, problems = Apply(f, Change{Away: []Away{{Tool: "invoice_k3f9"}, {Tool: "deposit"}}}, actions); len(problems) != 0 || len(got.Cards) != 0 || len(got.Ends) != 3 {
		t.Errorf("all of them away: %+v %+v", got, problems)
	}
}

// "Make it up to 3 euros by yourself", with every rule sent again: the week, the kinds of shop and what the page tool does stay as
// they were signed, and the 3 is what's new. What can't be told isn't said to stay.
func TestWhatOfAPurchaseStaysIsSaid(t *testing.T) {
	f := buyingFrom()
	f.PaysAlone = func(string) bool { return true }
	each, week := Limit{Of: Total, Most: 200, Currency: "EUR", Window: Each, Past: PastAsks}, Limit{Of: Total, Most: 10000, Currency: "EUR", Window: "rolling_7d", Past: PastAsks}
	rule := func(change func(*Rule)) Rule {
		r := buyRule(each, week)
		r.EachCall = Runs
		p := *r.Purchase
		r.Purchase = &p
		change(&r)
		return r
	}
	look := Rule{Tool: "post", EachCall: Runs}
	actions := []Action{{Tool: "pay", On: "Browser", Action: "pay"}, {Tool: "post", On: "Browser", Action: "post"}}
	w, problems := Write(f, []Rule{rule(func(*Rule) {}), look}, actions)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	f.Before, f.Taken = inForceOf(t, w.Cards), func(string) bool { return true }
	for name, c := range map[string]struct {
		pay  Rule
		each bool
		want []int
	}{
		"the same":              {rule(func(*Rule) {}), true, []int{0, 1}},
		"3 euros and not 2":     {rule(func(r *Rule) { r.Limits = []Limit{each, week}; r.Limits[0].Most = 300 }), true, []int{1}},
		"the figures turned":    {rule(func(r *Rule) { r.Limits = []Limit{week, each} }), true, []int{0, 1}},
		"another currency":      {rule(func(r *Rule) { r.Limits = []Limit{each, week}; r.Limits[1].Currency = "USD" }), true, []int{0}},
		"over another time":     {rule(func(r *Rule) { r.Limits = []Limit{each, week}; r.Limits[1].Window = "calendar_day" }), true, []int{0}},
		"refused past the week": {rule(func(r *Rule) { r.Limits = []Limit{each, week}; r.Limits[1].Past = PastRefused }), true, []int{0}},
		"another kind of shop":  {rule(func(r *Rule) { r.Purchase.Categories = append(slices.Clone(r.Purchase.Categories), "book_stores") }), false, []int{0, 1}},
		"asks at each purchase": {rule(func(r *Rule) { r.EachCall = Asks }), false, []int{0, 1}},
		"no purchase any more":  {rule(func(r *Rule) { r.Purchase = nil }), false, []int{0, 1}},
	} {
		got := Standing(f, []Rule{look, c.pay}, actions)
		if len(got) != 2 || !got[0].EachCall || got[0].Kept || got[1].EachCall != c.each || !slices.Equal(got[1].Limits, c.want) {
			t.Errorf("%s: %+v, want %v and %v", name, got, c.each, c.want)
		}
	}
	if got := Standing(f, []Rule{{Tool: "write", EachCall: Runs}}, []Action{{Tool: "write", Action: "write"}}); got[0].EachCall || len(got[0].Limits) != 0 {
		t.Errorf("a tool they never had: %+v", got)
	}
	if got := Standing(f, []Rule{look}, nil); got[0].EachCall {
		t.Errorf("a rule for none of the account's tools: %+v", got)
	}
}

// puts are figures as a change sends them. One with no figure of its own keeps what's in force.
func puts(limits ...Limit) (out []PutLimit) {
	for _, l := range limits {
		p := PutLimit{Limit: l}
		if l.Most != 0 {
			p.Most = &l.Most
		}
		out = append(out, p)
	}
	return out
}

// Invariant: a figure sent as nought is never read as one left out
// Category: money, the yes
// Attack: "nothing by yourself any more" is sent as 0, and answered with "that's in force already", or passed over beside another
// change, while up to 135 a day go on by themselves
// Refused: with what to say in its place, alone, below nought and beside another change; one left out keeps its figure
func TestANoughtIsSaidAndNeverPassedOver(t *testing.T) {
	f, actions := works(t)
	of := func(most *int64) PutLimit {
		return PutLimit{Limit: Limit{Of: "sum(amount)", Window: "calendar_day", Past: PastAsks}, Most: most}
	}
	nought, below := int64(0), int64(-1)
	for name, put := range map[string][]Put{
		"alone":                 {{Tool: "deposit", Limits: []PutLimit{of(&nought)}}},
		"below nought":          {{Tool: "deposit", Limits: []PutLimit{of(&below)}}},
		"beside another change": {{Tool: "stock", EachCall: Asks}, {Tool: "deposit", Limits: []PutLimit{of(&nought)}}},
	} {
		got, problems := Apply(f, Change{Put: put}, actions)
		if len(problems) != 1 || problems[0].Field != "limits[0].most" || problems[0].Why != aboveZero || !slices.Equal(problems[0].Can, []string{Asks}) || len(got.Cards) != 0 {
			t.Errorf("%s: %+v, %d Cards", name, problems, len(got.Cards))
		}
	}
	if got, problems := Apply(f, Change{Put: []Put{{Tool: "deposit", Limits: []PutLimit{of(nil)}}}}, actions); len(problems) != 0 || !strings.Contains(toldRules(got.Rules, got.Stays), "asks 13500]=") {
		t.Errorf("one left out: %+v, %s", problems, toldRules(got.Rules, got.Stays))
	}
}

// Invariant: a new sum of money says its currency
// Category: money
// Attack: "up to 3 euros" sent as 30000 of nothing takes the currency of the limit in force and is signed as 300 euros
func TestANewSumSaysItsCurrency(t *testing.T) {
	f, actions := works(t)
	bare := func(most int64) []Put {
		return []Put{{Tool: "deposit", Limits: []PutLimit{{Limit: Limit{Of: "sum(amount)", Window: "calendar_day", Past: PastAsks}, Most: &most}}}}
	}
	got, problems := Apply(f, Change{Put: bare(30000)}, actions)
	if len(problems) != 1 || problems[0].Field != "limits[0].currency" || problems[0].Why != newSumBare || !slices.Equal(problems[0].Can, []string{"EUR"}) || len(got.Cards) != 0 {
		t.Errorf("a new sum of nothing: %+v, %d Cards", problems, len(got.Cards))
	}
	if got, problems := Apply(f, Change{Put: bare(13500)}, actions); len(problems) != 0 || len(got.Cards) != 0 {
		t.Errorf("the figure in force, said again: %+v, %d Cards", problems, len(got.Cards))
	}
	if got, problems := Apply(f, Change{Put: []Put{{Tool: "deposit", Limits: puts(eur(300, "calendar_day", PastAsks))}}}, actions); len(problems) != 0 || len(got.Cards) == 0 {
		t.Errorf("one that says it: %+v", problems)
	}
}

// What's named again as it stands is said to stay: whoever drafts often sends both figures of a tool, and the one that nobody changed
// was signed by its owner. The tool's own terms as well.
func TestWhatIsNamedAgainAsItStandsStays(t *testing.T) {
	f, actions := works(t)
	again := eur(13500, "calendar_day", PastAsks)
	raised := eur(50000, "calendar_day", PastRefused)
	got, problems := Apply(f, Change{Put: []Put{{Tool: "deposit", EachCall: Runs, Limits: puts(again, raised)}}}, actions)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	i := slices.IndexFunc(got.Rules, func(r Rule) bool { return r.Tool == "deposit" })
	stays := func(window, past string) bool {
		j := slices.IndexFunc(got.Rules[i].Limits, func(l Limit) bool { return l.Window == window && l.Past == past })
		return slices.Contains(got.Stays[i].Limits, j)
	}
	if !got.Stays[i].EachCall || !stays("calendar_day", PastAsks) || !stays("rolling_7d", PastAsks) || stays("calendar_day", PastRefused) {
		t.Errorf("what stays: %s", toldRules(got.Rules, got.Stays))
	}
}
