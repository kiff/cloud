package cardrules

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

type contractCard = contract.Card

func inAllFrom() From {
	pays := func(unit string) tooloutcome.ToolClass {
		return tooloutcome.ToolClass{Class: mandate.ClassMoney, Amount: "amount", AmountUnit: unit}
	}
	return From{Agent: "rae", Domain: "gateway", Pays: func(a string) bool { return a == "shop" }, Classes: map[string]tooloutcome.ToolClass{
		"deposit": pays("EUR"), "invoice": pays("EUR"), "refund": pays("EUR"), "dollars": pays("USD"), "someday": pays(""), "shop": pays("EUR"),
		"total": {Class: mandate.ClassMoney, Amount: "total", AmountUnit: "EUR"}, "post": {Class: mandate.ClassWrite}}}
}

func inAll410(past string, with ...string) Limit {
	l := Limit{Of: "sum(amount)", Most: 41000, Currency: "EUR", Window: "calendar_day", Past: past}
	for _, w := range with {
		l.With = append(l.With, Other{Tool: w})
	}
	return l
}

// Invariant: a limit over several tools is one count on one Card, and one that can't be is refused by name
// Category: money
// Attack: "410 a day in all" becomes 410 for each; or euros and dollars are added up; or it's said under both rules, and is two
// Refused: one Card has both tools and the one total, and each tool's own limits stay on their own; a tool with no rule, with
// another currency or none known, with its amount under another name, that buys, or counted twice, isn't counted together
func TestALimitInAllIsOneCountOnOneCard(t *testing.T) {
	f := inAllFrom()
	each := Limit{Of: "sum(amount)", Most: 5000, Currency: "EUR", Window: Each, Past: PastAsks}
	w, problems := write(f, Rule{Tool: "invoice", EachCall: Runs}, Rule{Tool: "deposit", EachCall: Runs, Limits: []Limit{inAll410(PastRefused, "invoice"), each}}, Rule{Tool: "post", EachCall: Runs})
	if len(problems) != 0 || len(w.Cards) != 3 {
		t.Fatalf("%d Cards, %+v", len(w.Cards), problems)
	}
	i := slices.IndexFunc(w.Cards, func(c contractCard) bool { return len(c.Aggregates) == 1 && c.Aggregates[0].Limit == 41000 })
	if c := w.Cards[i]; len(c.Grants) != 2 || c.Grants[0].Action != "deposit" || c.Grants[1].Action != "invoice" || c.OnExceed != mandate.OnExceedRefuse ||
		len(c.Grants[0].PerActionMax)+len(c.Grants[1].PerActionMax) != 0 || !c.Grants[1].Opens[0].Within {
		t.Errorf("the total in all: %+v", c)
	}
	for name, c := range map[string]struct {
		limit Limit
		more  []Rule
		field string
		says  string
	}{
		"no rule for it":         {inAll410(PastRefused, "refund"), nil, "limits[0].with", "no rule is for refund"},
		"its own tool":           {inAll410(PastRefused, "deposit"), nil, "limits[0].with", "counted already"},
		"one twice":              {inAll410(PastRefused, "invoice", "invoice"), nil, "limits[0].with", "counted already"},
		"another currency":       {inAll410(PastRefused, "dollars"), []Rule{{Tool: "dollars", EachCall: Runs}}, "limits[0].with", "one currency"},
		"no currency known":      {inAll410(PastRefused, "someday"), []Rule{{Tool: "someday", EachCall: Runs}}, "limits[0].with", "one currency"},
		"another amount":         {inAll410(PastRefused, "total"), []Rule{{Tool: "total", EachCall: Runs}}, "limits[0].with", "no amount called amount"},
		"no amount at all":       {inAll410(PastRefused, "post"), []Rule{{Tool: "post", EachCall: Runs}}, "limits[0].with", "no amount called amount"},
		"one that buys":          {inAll410(PastRefused, "shop"), []Rule{{Tool: "shop", EachCall: Runs, Purchase: &Purchase{Currency: "EUR", Ways: []string{"shop_system"}, Categories: []string{"book_stores"}}}}, "limits[0].with", "buys"},
		"a figure for each call": {Limit{Of: "sum(amount)", Most: 5, Currency: "EUR", Window: Each, Past: PastAsks, With: []Other{{Tool: "invoice"}}}, nil, "limits[0].with", "one call"},
		"for each customer":      {Limit{Of: Count, Most: 5, Per: "customer", Window: "calendar_day", Past: PastAsks, With: []Other{{Tool: "invoice"}}}, nil, "limits[0].with", "each item"},
		"said under both":        {inAll410(PastRefused, "refund"), []Rule{{Tool: "refund", EachCall: Runs, Limits: []Limit{inAll410(PastRefused, "deposit")}}}, "limits[0].window", "count the same thing"},
	} {
		_, problems := write(f, append([]Rule{{Tool: "deposit", EachCall: Runs, Limits: []Limit{c.limit}}, {Tool: "invoice", EachCall: Runs}}, c.more...)...)
		if len(problems) != 1 || problems[0].Field != c.field || !strings.Contains(problems[0].Why, c.says) {
			t.Errorf("%s: %+v, want %s and %q", name, problems, c.field, c.says)
		}
	}
	two := []Action{{Tool: "deposit", Action: "deposit"}, {Tool: "invoice", On: "Shop A", Action: "invoice"}, {Tool: "invoice", On: "Shop B", Action: "refund"}}
	rules := []Rule{{Tool: "deposit", EachCall: Runs, Limits: []Limit{inAll410(PastRefused, "invoice")}}, {Tool: "invoice", On: "Shop A", EachCall: Runs}, {Tool: "invoice", On: "Shop B", EachCall: Asks}}
	if _, problems := Write(f, rules, two); len(problems) != 1 || !strings.Contains(problems[0].Why, "say which one") {
		t.Errorf("a tool of two connections: %+v", problems)
	}
	rules[0].Limits[0].With[0].On = "Shop A"
	if w, problems := Write(f, rules, two); len(problems) != 0 || len(w.Cards) != 2 {
		t.Errorf("one of two connections: %d Cards, %+v", len(w.Cards), problems)
	}
}

// Invariant: what a total in all has counted stays counted, whichever of its tools changes
// Category: money
// Attack: a tool is added to the figure, or taken out of it, and what went out today is forgotten; or the figure is said under
// the other tool's rule, and starts again
// Refused: the total keeps its Card, and its id, as long as one of its tools is counted by it
func TestATotalInAllKeepsItsCard(t *testing.T) {
	f := inAllFrom()
	first, _ := write(f, Rule{Tool: "deposit", EachCall: Runs, Limits: []Limit{inAll410(PastRefused, "invoice")}}, Rule{Tool: "invoice", EachCall: Runs})
	card := first.Cards[0]
	f.Taken = func(id string) bool { return id == card.ID }
	f.Before = []Held{{CardID: card.ID, Tool: "deposit", Tools: []string{"deposit", "invoice"}, Limit: &Limit{Of: "sum(amount)", Most: 41000, Window: "calendar_day", Past: PastRefused}}}
	for name, c := range map[string]struct {
		rules []Rule
		tools []string
	}{
		"as it was":            {[]Rule{{Tool: "deposit", EachCall: Runs, Limits: []Limit{inAll410(PastRefused, "invoice")}}, {Tool: "invoice", EachCall: Runs}}, []string{"deposit", "invoice"}},
		"said under the other": {[]Rule{{Tool: "deposit", EachCall: Runs}, {Tool: "invoice", EachCall: Runs, Limits: []Limit{inAll410(PastRefused, "deposit")}}}, []string{"deposit", "invoice"}},
		"a third with them":    {[]Rule{{Tool: "deposit", EachCall: Runs, Limits: []Limit{inAll410(PastRefused, "invoice", "refund")}}, {Tool: "invoice", EachCall: Runs}, {Tool: "refund", EachCall: Runs}}, []string{"deposit", "invoice", "refund"}},
		"the other taken out":  {[]Rule{{Tool: "deposit", EachCall: Runs, Limits: []Limit{inAll410(PastRefused)}}, {Tool: "invoice", EachCall: Asks}}, []string{"deposit"}},
		"its first taken out":  {[]Rule{{Tool: "deposit", EachCall: Asks}, {Tool: "invoice", EachCall: Runs, Limits: []Limit{inAll410(PastRefused)}}}, []string{"invoice"}},
	} {
		w, problems := write(f, c.rules...)
		i := slices.IndexFunc(w.Cards, func(x contractCard) bool { return x.ID == card.ID })
		if len(problems) != 0 || i < 0 || len(w.Ends) != 0 {
			t.Errorf("%s: %+v, ends %v, %+v", name, w.Cards, w.Ends, problems)
			continue
		}
		var tools []string
		for _, g := range w.Cards[i].Grants {
			tools = append(tools, g.Action)
		}
		if !slices.Equal(tools, c.tools) || w.Cards[i].Aggregates[0].Limit != 41000 {
			t.Errorf("%s: counts %v, want %v", name, tools, c.tools)
		}
	}
}
