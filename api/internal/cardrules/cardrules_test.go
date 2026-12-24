package cardrules

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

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

// Invariant: each rule is for the account's tools it was agreed for, and what it says adds up once
// Category: authority
// Attack: "200 a day" over two shops becomes 200 for each, so 400 goes; a tool nobody agreed to a rule for gets a Card; a
// rule for one mailbox is written for the other
// Refused: two connections under one limit over a time are both named; a tool with no rule is refused, and a rule with no tool
func TestARuleIsForTheConnectionAgreed(t *testing.T) {
	f := From{Agent: "rae", Domain: "gateway", Classes: map[string]tooloutcome.ToolClass{
		"pay_a": {Class: mandate.ClassMoney, Amount: "amount", AmountUnit: "EUR"}, "pay_b": {Class: mandate.ClassMoney, Amount: "amount", AmountUnit: "EUR"}}}
	both := []Action{{Tool: "pay", On: "Paris", Action: "pay_a"}, {Tool: "pay", On: "Lyon", Action: "pay_b"}}
	upTo := func(window string) []Limit {
		return []Limit{{Of: "sum(amount)", Most: 20000, Currency: "EUR", Window: window, Past: PastRefused}}
	}
	actionsOf := func(w Written) []string {
		var out []string
		for _, c := range w.Cards {
			for _, g := range c.Grants {
				if !slices.Contains(out, g.Action) {
					out = append(out, g.Action)
				}
			}
		}
		slices.Sort(out)
		return out
	}
	for name, c := range map[string]struct {
		rules   []Rule
		actions []Action
		field   string   // of the one problem, "" for none
		want    []string // the tools on a Card, or what the problem offers
	}{
		"a day over both":              {[]Rule{{Tool: "pay", EachCall: Runs, Limits: upTo("calendar_day")}}, both, "on", []string{"Paris", "Lyon"}},
		"a day over one":               {[]Rule{{Tool: "pay", On: "Lyon", EachCall: Runs, Limits: upTo("calendar_day")}}, both[1:], "", []string{"pay_b"}},
		"a day over each":              {[]Rule{{Tool: "pay", On: "Lyon", EachCall: Runs, Limits: upTo("calendar_day")}, {Tool: "pay", On: "Paris", EachCall: Asks}}, both, "", []string{"pay_a", "pay_b"}},
		"a figure for each, over both": {[]Rule{{Tool: "pay", EachCall: Asks, Limits: upTo(Each)}}, both, "", []string{"pay_a", "pay_b"}},
		"one nobody spoke of":          {[]Rule{{Tool: "pay", On: "Lyon", EachCall: Asks}}, both, "tool", nil},
		"one that isn't connected":     {[]Rule{{Tool: "pay", On: "Nice", EachCall: Asks}}, nil, "tool", nil},
		"two rules for one tool":       {[]Rule{{Tool: "pay", EachCall: Asks}, {Tool: "pay", On: "Lyon", EachCall: Runs}}, both, "tool", nil},
	} {
		w, problems := Write(f, c.rules, c.actions)
		if c.field == "" {
			if len(problems) != 0 || !slices.Equal(actionsOf(w), c.want) {
				t.Errorf("%s: %v and %+v, want Cards for %v", name, actionsOf(w), problems, c.want)
			}
			continue
		}
		if len(problems) != 1 || problems[0].Field != c.field || !slices.Equal(problems[0].Can, c.want) || len(w.Cards) != 0 {
			t.Errorf("%s: %d Cards and %+v, want one about %s", name, len(w.Cards), problems, c.field)
		}
	}
}

// A question waits as long as was agreed, or a day; a Card that never asks says no wait; and one signed already keeps its
// own when nobody says another.
func TestAQuestionWaitsAsAgreed(t *testing.T) {
	f := From{Agent: "rae", Domain: "gateway", Classes: map[string]tooloutcome.ToolClass{
		"post": {Class: mandate.ClassWrite}, "mail": {Class: mandate.ClassIrreversible}, "note": {Class: mandate.ClassWrite}}}
	three := func(past string) []Limit { return []Limit{{Of: Count, Most: 3, Window: "calendar_day", Past: past}} }
	waits := func(rules ...Rule) map[string]string {
		t.Helper()
		w, problems := write(f, rules...)
		if len(problems) != 0 {
			t.Fatalf("%+v", problems)
		}
		out := map[string]string{}
		for _, c := range w.Cards {
			for _, g := range c.Grants {
				out[g.Action] = c.HoldExpiry
			}
		}
		return out
	}
	got := waits(Rule{Tool: "post", EachCall: Asks, Wait: "2h"}, Rule{Tool: "note", EachCall: Asks}, Rule{Tool: "mail", EachCall: Runs, Limits: three(PastRefused)})
	if got["post"] != "2h" || got["note"] != "24h" || got["mail"] != "" {
		t.Errorf("waits: %v", got)
	}
	f.Before = []Held{{CardID: "c1", Shared: Asks, Wait: 10 * time.Minute}, {CardID: "c2", Tool: "post", Limit: &three(PastAsks)[0], Wait: time.Hour}}
	if got = waits(Rule{Tool: "note", EachCall: Asks}, Rule{Tool: "post", EachCall: Runs, Limits: three(PastAsks)}); got["note"] != "10m" || got["post"] != "1h" {
		t.Errorf("signed already: %v", got)
	}
	if got = waits(Rule{Tool: "note", EachCall: Asks, Wait: "8h"}); got["note"] != "8h" {
		t.Errorf("agreed anew: %v", got)
	}
	f.Before = nil
	for name, r := range map[string]Rule{"no time": {Tool: "note", EachCall: Asks, Wait: "soon"}, "a month": {Tool: "note", EachCall: Asks, Wait: "720h"},
		"nothing that asks": {Tool: "note", EachCall: Runs, Limits: three(PastRefused), Wait: "2h"}} {
		if _, problems := write(f, r); len(problems) != 1 || problems[0].Field != "wait" {
			t.Errorf("%s: %+v", name, problems)
		}
	}
}

// Invariant: no term of a Card is passed over when it's read as a rule
// Category: authority
// Attack: a Card its owner gave an end date, or an item more room, is read as one with none, and written again without it when
// another tool is added
// Refused: every field of a Card, set, either changes what's read or makes it no rule's; one that needs neither is here with why
func TestEveryFieldOfACardIsReadOrRefused(t *testing.T) {
	passes := map[string]string{
		"Mandate.ID":              "read: the Card's own id",
		"Mandate.TenantID":        "the account it was read in",
		"Mandate.Subject":         "its agent, checked before (cardsFromRules)",
		"Mandate.Holders":         "more than one is refused before (cardsFromRules)",
		"Mandate.Domain":          "another domain's is refused before (cardsFromRules)",
		"Mandate.DomainID":        "the domain's own id, KIFF's",
		"Mandate.ValidFrom":       "only a Card in force is read, and a revision keeps its start",
		"Mandate.RevokedAt":       "only a Card in force is read",
		"Mandate.ArchivedAt":      "only a Card in force is read",
		"Mandate.Location":        "kept as it's written again (cardsFromRules)",
		"Mandate.DefaultLocation": "never stored",
		"Mandate.Revision":        "KIFF's count of its revisions",
		"Mandate.Title":           "its owner's name for it, kept by the store",
		"Mandate.FromHold":        "a record of where a revision came from",
		"Mandate.Reask":           "a record of why it's asked again",
		"Mandate.DraftID":         "a record of its draft",
		"Grant.Opens":             "KIFF's: written again from the tool's class, and a wider one takes the fingerprint",
		"Grant.KindFrom":          "goes with Kind, which is refused",
		"Total.Quantity.item":     "one item's own key, worked out as a call is counted and never stored",
		"Cap.Quantity.item":       "one item's own key, worked out as a call is counted and never stored",
		"Aggregate.Origin":        "read: KIFF's own ceiling is no limit of its owner's",
		"PurchaseRule.Mode":       "a purchase is paid only once it's approved, so every one a rule writes asks, and the lines say so",
	}
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}
	total := func() mandate.Mandate {
		return mandate.Mandate{ID: "c", OnExceed: mandate.OnExceedOwner, HoldExpiry: time.Hour, Grants: []mandate.Grant{{Action: "pay"}},
			Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 200, Window: mandate.WindowCalendarDay}}}
	}
	capped := func() mandate.Mandate {
		m := total()
		m.Aggregates, m.Grants[0].PerAction = nil, []mandate.PerActionLimit{{Quantity: sum, Max: 50}}
		return m
	}
	buying := func() mandate.Mandate {
		m := total()
		m.Aggregates, m.Grants[0].Purchase = nil, &mandate.PurchaseRule{Mode: mandate.PurchaseAskEachTime, Currency: "EUR"}
		return m
	}
	set := func(v reflect.Value) {
		switch v.Kind() {
		case reflect.String:
			v.SetString("other")
		case reflect.Int64, reflect.Int:
			v.SetInt(v.Int() + 7)
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
		case reflect.Struct:
			v.Set(reflect.ValueOf(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)))
		default:
			t.Fatalf("a field of a kind this test can't set: %s", v.Kind())
		}
	}
	for name, part := range map[string]struct {
		card func() mandate.Mandate
		of   func(*mandate.Mandate) reflect.Value
	}{
		"Mandate":        {total, func(m *mandate.Mandate) reflect.Value { return reflect.ValueOf(m).Elem() }},
		"Grant":          {total, func(m *mandate.Mandate) reflect.Value { return reflect.ValueOf(&m.Grants[0]).Elem() }},
		"Aggregate":      {total, func(m *mandate.Mandate) reflect.Value { return reflect.ValueOf(&m.Aggregates[0]).Elem() }},
		"Total.Quantity": {total, func(m *mandate.Mandate) reflect.Value { return reflect.ValueOf(&m.Aggregates[0].Quantity).Elem() }},
		"PerActionLimit": {capped, func(m *mandate.Mandate) reflect.Value { return reflect.ValueOf(&m.Grants[0].PerAction[0]).Elem() }},
		"Cap.Quantity": {capped, func(m *mandate.Mandate) reflect.Value {
			return reflect.ValueOf(&m.Grants[0].PerAction[0].Quantity).Elem()
		}},
		"PurchaseRule": {buying, func(m *mandate.Mandate) reflect.Value { return reflect.ValueOf(m.Grants[0].Purchase).Elem() }},
	} {
		plain, ok := HeldBy(part.card())
		if !ok {
			t.Fatalf("%s: the plain Card is no rule's", name)
		}
		m := part.card()
		for i := range part.of(&m).NumField() {
			m := part.card()
			field := name + "." + part.of(&m).Type().Field(i).Name
			if part.of(&m).Field(i).Type() == reflect.TypeOf(mandate.Quantity{}) {
				continue // each of its own fields is a row
			}
			if !part.of(&m).Field(i).CanSet() {
				if passes[field] == "" {
					t.Errorf("%s: can't be set here, so say why it isn't read", field)
				}
				continue
			}
			set(part.of(&m).Field(i))
			if h, ok := HeldBy(m); ok && reflect.DeepEqual(h, plain) && passes[field] == "" {
				t.Errorf("%s: set, the Card is read as if it weren't", field)
			}
		}
	}
}
