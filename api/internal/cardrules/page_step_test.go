package cardrules

import (
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// Invariant: the page tool that its person lets run is on a Card that opens a search alone, beside the class that each other step
// asks by; one that asks each time, one that they count, and any other tool KIFF doesn't know are as they were
// Category: authority
// Attack: "without asking me each time" of a tool nobody knows opens it whole
func TestAPageToolThatRunsOpensASearchAlone(t *testing.T) {
	unknown := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true}
	named := unknown
	named.Sites = []string{"shop.example"}
	f := From{Agent: "rae", Domain: "gateway", Classes: map[string]tooloutcome.ToolClass{"browse_act_k3x9": named, "browse_act_q1q1": unknown, "acme_do": named}}
	rule := func(tool, each string, limits ...Limit) Rule { return Rule{Tool: tool, EachCall: each, Limits: limits} }
	for name, c := range map[string]struct {
		rule  Rule
		alone bool
	}{
		"it runs":                {rule("browse_act_k3x9", Runs), true},
		"it asks each time":      {rule("browse_act_k3x9", Asks), false},
		"it's counted":           {rule("browse_act_k3x9", Runs, Limit{Of: Count, Most: 5, Window: "calendar_day", Past: PastAsks}), false},
		"its sites aren't known": {rule("browse_act_q1q1", Runs), false},
		"another tool's name":    {rule("acme_do", Runs), false},
	} {
		out, problems := Write(f, []Rule{c.rule}, []Action{{Tool: c.rule.Tool, Action: c.rule.Tool}})
		if len(problems) > 0 {
			t.Fatalf("%s: %+v", name, problems)
		}
		none := slices.ContainsFunc(out.Cards, func(m contract.Card) bool {
			return slices.ContainsFunc(m.Aggregates, func(a contract.CardAggregate) bool { return a.Quantity == Count && a.Limit == 0 })
		})
		search := slices.ContainsFunc(out.Cards, func(m contract.Card) bool {
			return slices.ContainsFunc(m.Grants, func(g contract.CardGrant) bool {
				return slices.Contains(g.Opens, contract.CardOpening{Class: mandate.ClassIrreversible, Argument: contract.ClassArgStep, Value: contract.StepSearch}) &&
					slices.Contains(g.Opens, contract.CardOpening{Class: mandate.ClassIrreversible})
			})
		})
		if search != c.alone || none == c.alone || (len(out.AsksAnyway) == 0) != c.alone && c.rule.EachCall == Runs {
			t.Errorf("%s: opens a search %v, asks each time %v, told %+v: %+v", name, search, none, out.AsksAnyway, out.Cards)
		}
	}
}
