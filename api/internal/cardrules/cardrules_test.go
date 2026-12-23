package cardrules

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// write is Write with each rule for the account's tool of its own name.
func write(f From, rules ...Rule) (Written, []Problem) {
	var actions []Action
	for _, r := range rules {
		if a := (Action{Tool: r.Tool, On: r.On, Action: r.Tool}); !slices.Contains(actions, a) {
			actions = append(actions, a)
		}
	}
	return Write(f, rules, actions)
}

// A rule KIFF can't hold is said, with its tool, its field and what KIFF can hold instead; every one at once, and no Card is written.
func TestEveryRuleKIFFCantHoldIsSaidAtOnce(t *testing.T) {
	f := From{Agent: "rae", Domain: "gateway", Classes: map[string]tooloutcome.ToolClass{
		"pay":  {Class: mandate.ClassMoney, Amount: "amount", AmountUnit: "EUR"},
		"post": {Class: mandate.ClassWrite},
	}}
	ok := Limit{Of: "sum(amount)", Most: 100, Currency: "EUR", Window: "calendar_day", Past: PastAsks}
	with := func(change func(*Limit)) Rule {
		l := ok
		change(&l)
		return Rule{Tool: "pay", EachCall: Runs, Limits: []Limit{l}}
	}
	for name, c := range map[string]struct {
		rule       Rule
		field, can string
	}{
		"a tool that isn't there": {Rule{Tool: "gone", EachCall: Runs}, "tool", ""},
		"no word on each call":    {Rule{Tool: "post"}, "each_call", Asks},
		"another argument":        {with(func(l *Limit) { l.Of = "sum(tip)" }), "limits[0].of", "sum(amount)"},
		"a limit of nothing":      {with(func(l *Limit) { l.Of = "sum()" }), "limits[0].of", Count},
		"another currency":        {with(func(l *Limit) { l.Currency = "USD" }), "limits[0].currency", "EUR"},
		"no figure":               {with(func(l *Limit) { l.Most = 0 }), "limits[0].most", Asks},
		"nothing past it":         {with(func(l *Limit) { l.Past = "" }), "limits[0].past", PastRefused},
		"a month":                 {with(func(l *Limit) { l.Window = "month" }), "limits[0].window", "rolling_7d"},
		"a count for each call":   {with(func(l *Limit) { l.Of, l.Currency, l.Window = Count, "", Each }), "limits[0].window", "calendar_day"},
		"each, for each invoice":  {with(func(l *Limit) { l.Window, l.Per = Each, "invoice" }), "limits[0].per", ""},
		"a figure for each post":  {Rule{Tool: "post", EachCall: Runs, Limits: []Limit{{Of: "sum(size)", Most: 1, Window: Each, Past: PastAsks}}}, "limits[0].window", "calendar_day"},
		"the same limit twice":    {Rule{Tool: "pay", EachCall: Runs, Limits: []Limit{ok, ok}}, "limits[1].window", ""},
	} {
		w, problems := write(f, Rule{Tool: "nowhere", EachCall: Runs}, c.rule)
		if len(problems) != 2 || len(w.Cards) != 0 {
			t.Errorf("%s: %d Cards and %+v, want none and both rules said", name, len(w.Cards), problems)
			continue
		}
		p := problems[1]
		if p.Tool != c.rule.Tool || p.Field != c.field || p.Why == "" || !strings.Contains(strings.Join(p.Can, " "), c.can) {
			t.Errorf("%s: %+v, want %s and %q", name, p, c.field, c.can)
		}
	}
	if _, problems := write(f, Rule{Tool: "post", EachCall: Runs}, Rule{Tool: "post", EachCall: Asks}); len(problems) != 1 || problems[0].Field != "tool" {
		t.Errorf("two rules for one tool: %+v", problems)
	}
}

// An id a Card once had is never given to another: what that one counted isn't this one's.
func TestALimitAgreedAgainIsANewCard(t *testing.T) {
	f := From{Agent: "rae", Domain: "gateway", Classes: map[string]tooloutcome.ToolClass{"post": {Class: mandate.ClassWrite}}}
	rules := []Rule{{Tool: "post", EachCall: Runs, Limits: []Limit{{Of: Count, Most: 3, Window: "calendar_day", Past: PastAsks}}}}
	first, _ := write(f, rules...)
	id := first.Cards[0].ID
	f.Taken = func(x string) bool { return x == id }
	if again, _ := write(f, rules...); again.Cards[0].ID == id {
		t.Error("a limit agreed again took the id of the Card that ended")
	}
	f.Before = []Held{{CardID: id, Tool: "post", Limit: &rules[0].Limits[0]}}
	if kept, _ := write(f, rules...); kept.Cards[0].ID != id || len(kept.Ends) != 0 {
		t.Errorf("a limit still in force lost its Card: %s, ends %v", kept.Cards[0].ID, kept.Ends)
	}
}

// A Card with a term no rule has is never read as a rule: written again from one, the term would be lost.
func TestACardNoRuleMakesIsNotReadAsOne(t *testing.T) {
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}
	card := func(change func(*mandate.Mandate)) mandate.Mandate {
		m := mandate.Mandate{ID: "c", OnExceed: mandate.OnExceedRefuse, Grants: []mandate.Grant{{Action: "pay"}},
			Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 200, Window: mandate.WindowCalendarDay}}}
		change(&m)
		return m
	}
	if h, ok := HeldBy(card(func(*mandate.Mandate) {})); !ok || h.Tool != "pay" || *h.Limit != (Limit{Of: "sum(amount)", Most: 200, Window: "calendar_day", Past: PastRefused}) {
		t.Fatalf("one limit of one tool: %+v, %v", h, ok)
	}
	for name, change := range map[string]func(*mandate.Mandate){
		"two totals":        func(m *mandate.Mandate) { m.Aggregates = append(m.Aggregates, m.Aggregates[0]) },
		"a cap and a total": func(m *mandate.Mandate) { m.Grants[0].PerAction = []mandate.PerActionLimit{{Quantity: sum, Max: 5}} },
		"a total of two":    func(m *mandate.Mandate) { m.Grants = append(m.Grants, mandate.Grant{Action: "post"}) },
		"a purchase":        func(m *mandate.Mandate) { m.Grants[0].Purchase = &mandate.PurchaseRule{} },
		"one customer alone": func(m *mandate.Mandate) {
			m.Grants[0].Resources = &mandate.ResourceScope{Parameter: "customer", Values: []string{"cus_1"}}
		},
		"a kind they signed":  func(m *mandate.Mandate) { m.Grants[0].Kind = mandate.ClassWrite },
		"a refusal, no limit": func(m *mandate.Mandate) { m.Aggregates = nil },
	} {
		if h, ok := HeldBy(card(change)); ok {
			t.Errorf("%s: read as %+v", name, h)
		}
	}
}
