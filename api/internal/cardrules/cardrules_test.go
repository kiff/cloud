package cardrules

import (
	"fmt"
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
	f.Before = []Held{{CardID: id, Tool: "post", Tools: []string{"post"}, Limit: &rules[0].Limits[0]}}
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
	if h, ok := HeldBy(card(func(*mandate.Mandate) {})); !ok || len(h) != 1 || h[0].Tool != "pay" || !sameLimit(*h[0].Limit, Limit{Of: "sum(amount)", Window: "calendar_day"}) || h[0].Limit.Most != 200 || h[0].Limit.Past != PastRefused {
		t.Fatalf("one limit of one tool: %+v, %v", h, ok)
	}
	for name, change := range map[string]func(*mandate.Mandate){
		"one total twice": func(m *mandate.Mandate) { m.Aggregates = append(m.Aggregates, m.Aggregates[0]) },
		"a figure and each call asked": func(m *mandate.Mandate) {
			m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Window: mandate.WindowCalendarDay})
		},
		"a figure for one of two tools": func(m *mandate.Mandate) {
			m.Aggregates, m.Grants = nil, []mandate.Grant{{Action: "pay", PerAction: []mandate.PerActionLimit{{Quantity: sum, Max: 5}}}, {Action: "post"}}
		},
		"one item's total over two": func(m *mandate.Mandate) {
			m.Grants = append(m.Grants, mandate.Grant{Action: "post"})
			m.Aggregates[0].Quantity.Per = "customer"
		},
		"a purchase": func(m *mandate.Mandate) { m.Grants[0].Purchase = &mandate.PurchaseRule{} },
		"one customer alone": func(m *mandate.Mandate) {
			m.Grants[0].Resources = &mandate.ResourceScope{Parameter: "customer", Values: []string{"cus_1"}}
		},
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
	f.Before = []Held{{CardID: "c1", Shared: Asks, Wait: 10 * time.Minute}, {CardID: "c2", Tool: "post", Tools: []string{"post"}, Limit: &three(PastAsks)[0], Wait: time.Hour}}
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
		"Mandate.Location":        "kept as it's written again, and the account's or the person's place on a new one (cardsFromRules, newCardsZone)",
		"Mandate.DefaultLocation": "never stored",
		"Mandate.Revision":        "KIFF's count of its revisions",
		"Mandate.SignedAt":        "when its newest revision was issued, as the store has it",
		"Mandate.Title":           "its owner's name for it, kept by the store",
		"Mandate.FromHold":        "a record of where a revision came from",
		"Mandate.Reask":           "a record of why it's asked again",
		"Mandate.DraftID":         "a record of its draft",
		"Grant.Opens":             "KIFF's: written again from the tool's class, and a wider one takes the fingerprint",
		"Total.Quantity.item":     "one item's own key, worked out as a call is counted and never stored",
		"Cap.Quantity.item":       "one item's own key, worked out as a call is counted and never stored",
		"Grant.KindFrom":          "goes with Kind, which is read, and says nothing alone",
		"Aggregate.ExtraRoom":     "kept by the store as the Card is written again over it (mandate.WithRoomKept)",
		"Aggregate.Origin":        "read: KIFF's own ceiling is no limit of its owner's",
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

// Invariant: a Card written before with two limits is changed where it stands, and nothing it counted starts again
// Category: money
// Attack: "make it 80" on a Card of 50 each and 200 a day writes the day anew, and what was refunded today is forgotten; or
// the day starts to ask, and the figure for each asks with it, though nobody said so
// Refused: each limit keeps the Card's id for as long as it's on it; a figure for one call, which counts nothing, moves to a
// Card of its own where its answer is another; two totals with two answers are refused by name, and never counted from zero
func TestACardWithTwoLimitsIsChangedWhereItStands(t *testing.T) {
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}
	held, ok := HeldBy(mandate.Mandate{ID: "old", OnExceed: mandate.OnExceedRefuse, Grants: []mandate.Grant{{Action: "pay", PerAction: []mandate.PerActionLimit{{Quantity: sum, Max: 50}}}},
		Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 200, Window: mandate.WindowCalendarDay}}})
	if !ok || len(held) != 2 || held[0].Limit.Window != Each || held[1].Limit.Window != "calendar_day" || held[1].CardID != "old" {
		t.Fatalf("read: %+v %v", held, ok)
	}
	f := From{Agent: "rae", Domain: "gateway", Before: held, Classes: map[string]tooloutcome.ToolClass{"pay": {Class: mandate.ClassMoney, Amount: "amount", AmountUnit: "EUR"}},
		Taken: func(id string) bool { return id == "old" }}
	each := func(most int64, past string) Limit {
		return Limit{Of: "sum(amount)", Most: most, Currency: "EUR", Window: Each, Past: past}
	}
	over := func(window string, most int64, past string) Limit {
		return Limit{Of: "sum(amount)", Most: most, Currency: "EUR", Window: window, Past: past}
	}
	// said is each Card as its id (or "new"), its answer, and its figures for one call and over a time.
	said := func(w Written) []string {
		var out []string
		for _, c := range w.Cards {
			id := c.ID
			if id != "old" {
				id = "new"
			}
			s := id + " " + c.OnExceed
			for _, p := range c.Grants[0].PerActionMax {
				s += fmt.Sprintf(" each %d", p.Max)
			}
			for _, a := range c.Aggregates {
				s += fmt.Sprintf(" %s %d", a.Window, a.Limit)
			}
			out = append(out, s)
		}
		slices.Sort(out)
		return append(out, w.Ends...)
	}
	for name, c := range map[string]struct {
		limits []Limit
		want   []string
	}{
		"one figure changed":             {[]Limit{each(80, PastRefused), over("calendar_day", 200, PastRefused)}, []string{"old refuse each 80 calendar_day 200"}},
		"both answers changed":           {[]Limit{each(50, PastAsks), over("calendar_day", 200, PastAsks)}, []string{"old owner each 50 calendar_day 200"}},
		"the figure for each asks":       {[]Limit{each(50, PastAsks), over("calendar_day", 200, PastRefused)}, []string{"new owner each 50", "old refuse calendar_day 200"}},
		"the day's asks":                 {[]Limit{each(50, PastRefused), over("calendar_day", 200, PastAsks)}, []string{"new refuse each 50", "old owner calendar_day 200"}},
		"the figure for each taken away": {[]Limit{over("calendar_day", 200, PastRefused)}, []string{"old refuse calendar_day 200"}},
		"the day's taken away":           {[]Limit{each(50, PastRefused)}, []string{"new owner calendar_day 0", "old refuse each 50"}}, // with no total, money asks
		"a week beside them":             {[]Limit{each(50, PastRefused), over("calendar_day", 200, PastRefused), over("rolling_7d", 900, PastAsks)}, []string{"new owner rolling_7d 900", "old refuse each 50 calendar_day 200"}},
		"a day turned into a week":       {[]Limit{each(50, PastRefused), over("rolling_7d", 900, PastRefused)}, []string{"old refuse each 50 rolling_7d 900"}},
	} {
		w, problems := write(f, Rule{Tool: "pay", EachCall: Runs, Limits: c.limits})
		if got := said(w); len(problems) != 0 || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v %+v, want %v", name, got, problems, c.want)
		}
	}
	if w, _ := write(f, Rule{Tool: "pay", EachCall: Asks}); !slices.Contains(w.Ends, "old") || len(w.Ends) != 1 {
		t.Errorf("both taken away: ends %v, want the one Card, once", w.Ends)
	}

	held, _ = HeldBy(mandate.Mandate{ID: "old", OnExceed: mandate.OnExceedRefuse, Grants: []mandate.Grant{{Action: "pay"}},
		Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 200, Window: mandate.WindowCalendarDay}, {Quantity: sum, Limit: 900, Window: mandate.WindowRollingWeek}}})
	f.Before = held
	w, problems := write(f, Rule{Tool: "pay", EachCall: Runs, Limits: []Limit{over("calendar_day", 200, PastAsks), over("rolling_7d", 900, PastRefused)}})
	if want := []string{"new refuse rolling_7d 900", "old owner calendar_day 200"}; len(problems) != 0 || !slices.Equal(said(w), want) {
		t.Errorf("two totals, two answers: %v %+v, want %v", said(w), problems, want)
	}

	// A total for each item can't take its count to another Card, so the same change of one is refused, by name.
	perItem := over("rolling_7d", 900, PastRefused)
	perItem.Per = "customer"
	ofEach := sum
	ofEach.Per = "customer"
	held, _ = HeldBy(mandate.Mandate{ID: "old", OnExceed: mandate.OnExceedRefuse, Grants: []mandate.Grant{{Action: "pay"}},
		Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 200, Window: mandate.WindowCalendarDay}, {Quantity: ofEach, Limit: 900, Window: mandate.WindowRollingWeek}}})
	f.Before = held
	w, problems = write(f, Rule{Tool: "pay", EachCall: Runs, Limits: []Limit{over("calendar_day", 200, PastAsks), perItem}})
	if len(w.Cards) != 0 || len(problems) != 1 || problems[0].Field != "limits[1].past" || !slices.Equal(problems[0].Can, []string{PastAsks}) {
		t.Errorf("a total for each item, another answer: %d Cards, %+v", len(w.Cards), problems)
	}
}

// Invariant: what somebody signed that a tool does lasts when another of its rules changes
// Category: the yes
// Attack: they said on an approval that a tool only reads; one figure of another tool changes, and it asks at each call again
// Refused: the kind is written again on whatever Card is written for the tool, which is held by that kind, as each call is
func TestAKindTheirOwnerSignedIsWrittenAgain(t *testing.T) {
	held, ok := HeldBy(mandate.Mandate{ID: "c", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "list", Kind: mandate.ClassRead, KindFrom: "person"}, {Action: "post"}}})
	if want := (Kind{Kind: mandate.ClassRead, From: "person"}); !ok || held[0].Kinds["list"] != want || len(held[0].Kinds) != 1 {
		t.Fatalf("read: %+v %v", held, ok)
	}
	f := From{Agent: "rae", Domain: "gateway", Before: held, Classes: map[string]tooloutcome.ToolClass{
		"list": {Class: mandate.ClassIrreversible, Unknown: true}, "post": {Class: mandate.ClassWrite}}}
	rules := []Rule{{Tool: "list", EachCall: Runs}, {Tool: "post", EachCall: Runs, Limits: []Limit{{Of: Count, Most: 3, Window: "calendar_day", Past: PastAsks}}}}
	if w, _ := write(f, rules...); w.Cards[0].Aggregates == nil || len(w.Cards[0].Aggregates) != 1 {
		t.Fatalf("a tool KIFF doesn't know, with no word of its owner's, asks each time: %+v", w.Cards[0])
	}
	f.Kinds = held[0].Kinds
	w, problems := write(f, rules...)
	if c := w.Cards[0]; len(problems) != 0 || c.ID != "c" || len(c.Aggregates) != 0 || c.Grants[0].Action != "list" || c.Grants[0].Kind != mandate.ClassRead || c.Grants[0].KindFrom != "person" || len(c.Grants[0].Opens) != 0 {
		t.Errorf("the tool they said only reads: %+v %+v", w.Cards[0], problems)
	}
	if g := w.Cards[1].Grants[0]; g.Kind != "" || g.KindFrom != "" {
		t.Errorf("a kind nobody signed: %+v", g)
	}
}

// Invariant: a Card from before KIFF wrote them, on which every call asks beside a figure that asks too, is read as one that asks,
// and its figure as one that says nothing more. What refuses stays on the Card that refuses
// Category: money
// Attack: "asks" takes the place of the limits beside it, so a refund past the figure asks where it was refused; the two Cards
// have the same figure, and the rule's is written on the one that asks
// Refused: the Card with the limits keeps its id and both its figures; the figure of the other is said as left out, and once
func TestAnOlderCardThatAsksEachTimeIsRead(t *testing.T) {
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}
	upTo := []mandate.PerActionLimit{{Quantity: sum, Max: 20400}}
	asks := mandate.Mandate{ID: "a-asks", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "refund", PerAction: upTo}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Window: mandate.WindowCalendarDay}}}
	limits := mandate.Mandate{ID: "b-limits", OnExceed: mandate.OnExceedRefuse, Grants: []mandate.Grant{{Action: "refund", PerAction: upTo}},
		Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 40800, Window: mandate.WindowCalendarDay}}}
	held, ok := HeldBy(asks)
	if !ok || len(held) != 2 || held[0].Shared != Asks || held[0].Limit != nil || !held[1].Idle || held[1].Shared != "" || held[1].Limit.Most != 20400 || held[1].Limit.Past != PastAsks {
		t.Fatalf("read: %+v %v", held, ok)
	}
	beside, ok := HeldBy(limits)
	if !ok || len(beside) != 2 {
		t.Fatalf("the limits: %+v %v", beside, ok)
	}
	f := From{Agent: "rae", Domain: "gateway", Before: append(held, beside...), Classes: map[string]tooloutcome.ToolClass{"refund": {Class: mandate.ClassMoney, Amount: "amount", AmountUnit: "EUR"}},
		Taken: func(id string) bool { return id == "a-asks" || id == "b-limits" }}
	each := Limit{Of: "sum(amount)", Most: 20400, Currency: "EUR", Window: Each, Past: PastRefused}
	day := Limit{Of: "sum(amount)", Most: 40800, Currency: "EUR", Window: "calendar_day", Past: PastRefused}
	rules := []Rule{{Tool: "refund", EachCall: Asks, Limits: []Limit{each, day}}}
	w, problems := write(f, rules...)
	if len(problems) != 0 || len(w.Cards) != 2 || len(w.Ends) != 0 {
		t.Fatalf("the same rules again: %+v %+v", w, problems)
	}
	for _, c := range w.Cards {
		g := c.Grants[0]
		switch c.ID {
		case "a-asks":
			if c.OnExceed != mandate.OnExceedOwner || len(g.PerActionMax) != 0 || len(c.Aggregates) != 1 || c.Aggregates[0].Limit != 0 {
				t.Errorf("the one that asks: %+v", c)
			}
		case "b-limits":
			if c.OnExceed != mandate.OnExceedRefuse || len(g.PerActionMax) != 1 || g.PerActionMax[0].Max != 20400 || len(c.Aggregates) != 1 || c.Aggregates[0].Limit != 40800 {
				t.Errorf("the one with the limits: %+v", c)
			}
		default:
			t.Errorf("a third Card, %s", c.ID)
		}
	}
	left := LeftOut(f.Before, rules, []Action{{Tool: "refund", Action: "refund"}})
	if len(left) != 1 || left[0].Limit == nil || left[0].Limit.Most != 20400 || left[0].Limit.Past != PastAsks {
		t.Errorf("left out: %+v", left)
	}

	// A total beside a count of none says something else: how much of what they approve goes.
	asks.Aggregates = append(asks.Aggregates, mandate.Aggregate{Quantity: sum, Limit: 40800, Window: mandate.WindowCalendarDay})
	if h, ok := HeldBy(asks); ok {
		t.Errorf("each call asked, and a day's total: read as %+v", h)
	}
}

// A Card with KIFF's own ceiling and no limit of its owner's runs, whatever happens past that ceiling: it isn't theirs. That it
// refuses there is said, since what else is on it would be refused where it asks (cardsFromRules).
func TestAnOlderCardThatRefusesPastKIFFsCeilingIsRead(t *testing.T) {
	m := mandate.Mandate{ID: "c", OnExceed: mandate.OnExceedRefuse, Grants: []mandate.Grant{{Action: "list"}, {Action: "find"}}, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}}
	if h, ok := HeldBy(m); !ok || len(h) != 1 || h[0].Shared != Runs || !h[0].RefusesPast {
		t.Errorf("read: %+v %v", h, ok)
	}
	m.OnExceed = mandate.OnExceedOwner
	if h, ok := HeldBy(m); !ok || h[0].Shared != Runs || h[0].RefusesPast {
		t.Errorf("one that asks past it: %+v %v", h, ok)
	}
}

// Invariant: what an owner said of a tool stays on its Card over a change of its rules, and a call their word doesn't cover still asks
// Category: correctness
// Attack: the change drops their word, or drops what opens the tool's own class, so a call that carries a sum is refused and not asked
// Refused: the next Card carries both; one that asks before each call still asks
func TestTheOwnersWholeWordStaysOverAChange(t *testing.T) {
	of := "sha256:" + strings.Repeat("a1", 32)
	f := From{Agent: "rae", Domain: "gateway", Classes: map[string]tooloutcome.ToolClass{"log": {Class: mandate.ClassIrreversible, Unknown: true, SaidOf: of}},
		Kinds: map[string]Kind{"log": {Kind: mandate.ClassWrite, From: "person", SaidOf: of}}}
	for _, each := range []string{Runs, Asks} {
		w, problems := write(f, Rule{Tool: "log", EachCall: each})
		if len(problems) != 0 || len(w.Cards) != 1 {
			t.Fatalf("%s: %d Cards, %+v", each, len(w.Cards), problems)
		}
		g := w.Cards[0].Grants[0]
		if g.SaidOf != of || g.Kind != mandate.ClassWrite || len(g.Opens) != 1 || g.Opens[0].Class != mandate.ClassIrreversible || g.Opens[0].Argument != "" {
			t.Errorf("%s: the Card's grant is %+v", each, g)
		}
	}
}
