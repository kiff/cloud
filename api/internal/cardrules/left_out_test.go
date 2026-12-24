package cardrules

import (
	"fmt"
	"testing"
)

// Invariant: a figure in force that new rules say nothing of is named, and one that only changed isn't
// Category: money, truth
// Attack: "never more than 40 a day" takes "up to €100 each" off with it, and nobody is told; or every change of a figure is
// said to leave one out, and nobody reads it any more; or one total over two tools is named twice, or as two
// Refused: each figure that's gone, once, with the tools it counted; none for a new amount, a new time, or a new answer past it
func TestAFigureThatAChangeLeavesOutIsNamed(t *testing.T) {
	money := func(most int64, window, past string) Limit {
		l := inAll410(past)
		l.Most, l.Window = most, window
		return l
	}
	each, day, never := money(10000, Each, PastAsks), money(20000, "calendar_day", PastAsks), money(50000, "calendar_day", PastRefused)
	held := func(tools []string, ls ...Limit) []Held {
		var out []Held
		for _, l := range ls {
			out = append(out, Held{CardID: "c", Tool: tools[0], Tools: tools, Limit: &l})
		}
		return out
	}
	one, both := []string{"refund"}, []string{"deposit", "invoice"}
	refund := func(ls ...Limit) []Rule { return []Rule{{Tool: "refund", EachCall: Runs, Limits: ls}} }
	inAll := day
	inAll.With = []Other{{Tool: "invoice"}}
	for name, c := range map[string]struct {
		before []Held
		rules  []Rule
		want   string
	}{
		"said again":                       {held(one, each, day), refund(each, day), "[]"},
		"a day's figure lowered":           {held(one, each, day), refund(each, money(4000, "calendar_day", PastRefused)), "[]"},
		"a day become a week":              {held(one, day), refund(money(4000, "rolling_7d", PastAsks)), "[]"},
		"the figure for each gone with it": {held(one, each, day), refund(money(4000, "calendar_day", PastRefused)), "[refund sum(amount) 10000 each asks []]"},
		"every figure":                     {held(one, each, day), refund(), "[refund sum(amount) 10000 each asks [] refund sum(amount) 20000 calendar_day asks []]"},
		"one of two over a day":            {held(one, day, never), refund(money(30000, "calendar_day", PastAsks)), "[refund sum(amount) 50000 calendar_day refused []]"},
		"the one still said isn't named":   {held(one, day, never), refund(never), "[refund sum(amount) 20000 calendar_day asks []]"},
		"a total over two tools":           {held(both, day), []Rule{{Tool: "deposit", EachCall: Runs}, {Tool: "invoice", EachCall: Runs}}, "[deposit sum(amount) 20000 calendar_day asks [invoice]]"},
		"it counts one of them now":        {held(both, day), []Rule{{Tool: "deposit", EachCall: Runs, Limits: []Limit{day}}, {Tool: "invoice", EachCall: Runs}}, "[invoice sum(amount) 20000 calendar_day asks [deposit]]"},
		"a total of its own for each":      {held(both, day), []Rule{{Tool: "deposit", EachCall: Runs, Limits: []Limit{day}}, {Tool: "invoice", EachCall: Runs, Limits: []Limit{day}}}, "[]"},
		"the total still counts both":      {held(both, day), []Rule{{Tool: "deposit", EachCall: Runs, Limits: []Limit{inAll}}, {Tool: "invoice", EachCall: Runs}}, "[]"},
		"the other tool gone":              {held(both, day), []Rule{{Tool: "deposit", EachCall: Runs, Limits: []Limit{day}}}, "[]"},
		"another tool's figure":            {held(one, day), []Rule{{Tool: "refund", EachCall: Runs}, {Tool: "invoice", EachCall: Runs, Limits: []Limit{day}}}, "[refund sum(amount) 20000 calendar_day asks []]"},
		"its first tool gone":              {held(both, day), []Rule{{Tool: "invoice", EachCall: Runs}}, "[invoice sum(amount) 20000 calendar_day asks [deposit]]"},
		"the tool itself gone":             {held(one, day), []Rule{{Tool: "invoice", EachCall: Runs}}, "[]"},
		"of what it buys":                  {[]Held{{CardID: "b", Tool: "shop", Buys: &Buys{Limits: []Limit{{Of: Total, Most: 3000, Window: Each, Past: PastRefused}, {Of: Count, Most: 3, Window: "calendar_day", Past: PastRefused}}}}}, []Rule{{Tool: "shop", EachCall: Asks, Purchase: &Purchase{Currency: "EUR"}, Limits: []Limit{{Of: Total, Most: 5000, Window: Each, Past: PastRefused}}}}, "[shop count 3 calendar_day refused []]"},
	} {
		var actions []Action
		for _, r := range c.rules {
			actions = append(actions, Action{Tool: r.Tool, Action: r.Tool})
		}
		got := []string{}
		for _, l := range LeftOut(c.before, c.rules, actions) {
			got = append(got, fmt.Sprint(l.Action, " ", l.Limit.Of, " ", l.Limit.Most, " ", l.Limit.Window, " ", l.Limit.Past, " ", l.Beside))
		}
		if fmt.Sprint(got) != c.want {
			t.Errorf("%s: %v, want %s", name, got, c.want)
		}
	}
}
