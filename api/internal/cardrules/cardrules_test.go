package cardrules

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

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
		w, problems := Write(f, []Rule{{Tool: "nowhere", EachCall: Runs}, c.rule})
		if len(problems) != 2 || len(w.Cards) != 0 {
			t.Errorf("%s: %d Cards and %+v, want none and both rules said", name, len(w.Cards), problems)
			continue
		}
		p := problems[1]
		if p.Tool != c.rule.Tool || p.Field != c.field || p.Why == "" || !strings.Contains(strings.Join(p.Can, " "), c.can) {
			t.Errorf("%s: %+v, want %s and %q", name, p, c.field, c.can)
		}
	}
	if _, problems := Write(f, []Rule{{Tool: "post", EachCall: Runs}, {Tool: "post", EachCall: Asks}}); len(problems) != 1 || problems[0].Field != "tool" {
		t.Errorf("two rules for one tool: %+v", problems)
	}
}

// An id a Card once had is never given to another: what that one counted isn't this one's.
func TestALimitAgreedAgainIsANewCard(t *testing.T) {
	f := From{Agent: "rae", Domain: "gateway", Classes: map[string]tooloutcome.ToolClass{"post": {Class: mandate.ClassWrite}}}
	rules := []Rule{{Tool: "post", EachCall: Runs, Limits: []Limit{{Of: Count, Most: 3, Window: "calendar_day", Past: PastAsks}}}}
	first, _ := Write(f, rules)
	id := first.Cards[0].ID
	f.Taken = func(x string) bool { return x == id }
	if again, _ := Write(f, rules); again.Cards[0].ID == id {
		t.Error("a limit agreed again took the id of the Card that ended")
	}
	f.Before = first.Holds
	if kept, _ := Write(f, rules); kept.Cards[0].ID != id || len(kept.Ends) != 0 {
		t.Errorf("a limit still in force lost its Card: %s, ends %v", kept.Cards[0].ID, kept.Ends)
	}
}
