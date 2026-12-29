package cardrules

import (
	"cmp"
	"reflect"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// Change is what an owner asked to change of what their agent is held to, and nothing else. KIFF reads the rest from the Cards in
// force, so no rule that nobody mentioned passes through whoever writes it down.
type Change struct {
	// From names the Cards it was read over, as KIFF's preview said it. A change made over others is refused.
	From string `json:"from,omitempty"`
	Put  []Put  `json:"put,omitempty"`
	Away []Away `json:"away,omitempty"`
}

// Put is a tool that something changes on, with the fields that change and no other. A limit takes the place of the one with its
// name, or is one more. A tool that has no rule has its whole one here.
type Put struct {
	Tool     string     `json:"tool"`
	On       string     `json:"on,omitempty"`
	EachCall string     `json:"each_call,omitempty"`
	Limits   []PutLimit `json:"limits,omitempty"`
	Wait     string     `json:"wait,omitempty"`
	Purchase *Purchase  `json:"purchase,omitempty"`
}

// PutLimit is one figure that a change puts. A figure left out stays as it's in force, and one sent as nought is refused as whole
// rules refuse it, so the two are never read alike.
type PutLimit struct {
	Limit
	Most *int64 `json:"most,omitempty"`
}

// Away is a tool the agent loses or, with Limit, one limit of a tool that stays.
type Away struct {
	Tool  string `json:"tool"`
	On    string `json:"on,omitempty"`
	Limit *Name  `json:"limit,omitempty"`
}

// Name tells a tool's limits apart: what each counts, over which time, what happens past it, and for each of what. The figure is no
// part of it. Two limits on the money of one day are two names, where one asks and the other refuses.
type Name struct {
	Of     string `json:"of"`
	Window string `json:"window"`
	Past   string `json:"past"`
	Per    string `json:"per,omitempty"`
}

func (l Limit) name() Name { return Name{l.Of, l.Window, l.Past, l.Per} }

func (n Name) String() string {
	return strings.TrimSpace(strings.Join([]string{n.Of, n.Window, n.Past, n.Per}, " "))
}

// What a change names that KIFF can't find, or can't tell which.
const (
	NotThere     = "not_there"     // nothing in force has that name; Can has what's there
	TwoFit       = "two_fit"       // more than one has it; Can tells them apart
	Twice        = "twice"         // the change names one thing twice
	NotConnected = "not_connected" // its app isn't connected now, so nothing new can be said of it
)

// Changed is what a change makes of the Cards in force.
type Changed struct {
	// Written are the Cards that it changes, and those it ends. Any other stands as its owner signed it, with what it counted.
	Written
	// Rules are the whole of what the agent would be held to, Actions which of the account's tools each is for, and Stays, in the
	// rules' order, what of each the change left as it is.
	Rules   []Rule
	Actions []Action
	Stays   []Stay
}

// Stay says of one rule whether it stays but for its limits, and which of those do, by their places.
type Stay struct {
	EachCall bool  `json:"each_call"`
	Limits   []int `json:"limits"`
	// Kept says that KIFF put it there from the Cards in force, on a change that says what changes: nobody sent it, so nobody marks
	// it. Without it whoever sent the rules sent this one again, the same.
	Kept bool `json:"kept,omitempty"`
}

// Standing says of rules sent whole what in each is the same as f's Cards in force hold, in their order. What can't be told is said
// not to stay.
func Standing(f From, rules []Rule, actions []Action) []Stay {
	was := standing(f, actions)
	placed, _ := resolve(cloned(rules), actions)
	out := make([]Stay, len(rules))
	for i, r := range rules {
		out[i].Limits = []int{}
		var on []Rule // the account's tools it's for
		for _, p := range placed {
			if p.Tool == r.Tool && p.On == r.On {
				on = append(on, p)
			}
		}
		if len(on) == 0 {
			continue
		}
		out[i].EachCall = !slices.ContainsFunc(on, func(p Rule) bool {
			return !slices.ContainsFunc(was, func(w Rule) bool { return w.action == p.action && sameButLimits(w, p) })
		})
		for j := range r.Limits {
			if !slices.ContainsFunc(on, func(p Rule) bool { return !inForce(was, p.Limits[j]) }) {
				out[i].Limits = append(out[i].Limits, j)
			}
		}
	}
	return out
}

// sameButLimits says whether now, as it was sent, says of its tool what was does, its limits aside.
func sameButLimits(was, now Rule) bool {
	if was.EachCall != now.EachCall || waitOf(now, was.kept) != was.kept || (was.Purchase == nil) != (now.Purchase == nil) {
		return false
	}
	return was.Purchase == nil || strings.EqualFold(was.Purchase.Currency, now.Purchase.Currency) &&
		sameSet(was.Purchase.Ways, now.Purchase.Ways) && sameSet(was.Purchase.Categories, now.Purchase.Categories) && sameSet(was.Purchase.shops(), now.Purchase.shops())
}

// sameSet says whether a and b hold the same, in whichever order.
func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// Apply puts c into what the Cards in force hold. A Card is written only where it would come out otherwise with the change than
// without it: what KIFF itself would write differently today is no reason to have its owner sign anew.
func Apply(f From, c Change, actions []Action) (Changed, []Problem) {
	f.Classes = withGone(f)
	was := standing(f, actions)
	before := f
	before.DeliverTo, before.Redelivers = nil, false
	fixed := map[string]Problem{} // the tools on Cards that KIFF can't write now, and why
	for _, h := range f.Before {
		if h.Limit != nil && slices.ContainsFunc(h.Tools, f.gone) {
			if _, sum := sumOf(h.Limit.Of); sum {
				for _, t := range h.Tools {
					fixed[t] = Problem{Code: NotConnected, Why: "its figure is money that can't be told while the app isn't connected; connect it again first"}
				}
			}
		}
	}
	var old Written
	for {
		spread(f.Before, fixed)
		var problems []Problem
		rules, acts := without(was, fixed)
		if old, problems = Write(less(before, fixed), rules, acts); len(problems) == 0 {
			break
		}
		n := len(fixed)
		for _, p := range problems {
			for _, r := range was {
				if r.Tool == p.Tool && r.On == p.On {
					fixed[r.action] = p
				}
			}
		}
		if len(fixed) == n {
			return Changed{}, problems
		}
	}

	ch := changing{f: f, actions: actions, rules: cloned(was), fixed: fixed}
	ends := ch.apply(c)
	if len(ch.problems) > 0 {
		return Changed{}, ch.problems
	}
	slices.SortStableFunc(ch.rules, func(a, b Rule) int { return cmp.Or(strings.Compare(a.Tool, b.Tool), strings.Compare(a.On, b.On)) })
	named(ch.rules)
	rules, acts := without(ch.rules, fixed)
	now, problems := Write(less(f, fixed), rules, acts)
	if len(problems) > 0 {
		return Changed{}, problems
	}
	out := Changed{Rules: ch.rules, Stays: ch.stays(was)}
	_, out.Actions = without(ch.rules, nil)
	out.Ends = append(ends, slices.DeleteFunc(now.Ends, func(id string) bool { return slices.Contains(old.Ends, id) })...)
	for _, card := range now.Cards {
		if !slices.ContainsFunc(old.Cards, func(o contract.Card) bool { return reflect.DeepEqual(o, card) }) {
			out.Cards = append(out.Cards, card)
		}
	}
	for _, a := range now.AsksAnyway {
		if !slices.ContainsFunc(old.AsksAnyway, func(o AsksAnyway) bool { return reflect.DeepEqual(o, a) }) {
			out.AsksAnyway = append(out.AsksAnyway, a)
		}
	}
	for _, n := range now.OnNoCard {
		if !slices.ContainsFunc(old.OnNoCard, func(o OnNoCard) bool { return reflect.DeepEqual(o, n) }) {
			out.OnNoCard = append(out.OnNoCard, n)
		}
	}
	return out, nil
}

func (f From) gone(action string) bool { return f.Gone != nil && f.Gone(action) }

// withGone is f's classes with one for each tool whose app isn't connected now, so that the Card it's on can be written round it. Its
// grant is taken from the Card in force to the letter, by whoever has that Card.
func withGone(f From) map[string]tooloutcome.ToolClass {
	out := map[string]tooloutcome.ToolClass{}
	for a, tc := range f.Classes {
		out[a] = tc
	}
	for _, h := range f.Before {
		for _, t := range h.Tools {
			if f.gone(t) {
				out[t] = tooloutcome.ToolClass{}
			}
		}
	}
	return out
}

// standing reads f's Cards in force as rules, one for each tool, by the names actions has for them. A tool that it has none for is
// named as KIFF names it.
func standing(f From, actions []Action) []Rule {
	var out []Rule
	at := func(tool string) *Rule {
		i := slices.IndexFunc(out, func(r Rule) bool { return r.action == tool })
		if i < 0 {
			i, out = len(out), append(out, Rule{Tool: tool, EachCall: Runs, action: tool})
			for _, a := range actions {
				if strings.EqualFold(a.Action, tool) {
					out[i].Tool = a.Tool
					if slices.ContainsFunc(actions, func(b Action) bool { return b.Tool == a.Tool && b.Action != a.Action }) {
						out[i].On = a.On
					}
				}
			}
		}
		return &out[i]
	}
	for _, h := range f.Before {
		switch {
		case h.Buys != nil:
			p, r := h.Buys.Purchase, at(h.Tool)
			r.Purchase, r.Limits = &p, slices.Clone(h.Buys.Limits)
			if !h.Buys.Alone {
				r.EachCall = Asks
			}
			for i := range r.Limits {
				r.Limits[i].tools = []string{h.Tool}
			}
			if h.Buys.FillsIn != "" {
				at(h.Buys.FillsIn)
			}
		case h.Shared != "":
			for _, t := range h.Tools {
				r := at(t)
				r.kept = h.Wait
				if h.Shared == Asks {
					r.EachCall = Asks
				}
			}
		case h.Limit != nil && !h.Idle:
			l := *h.Limit
			l.tools = slices.Clone(h.Tools)
			if tc := f.Classes[h.Tools[0]]; tc.Amount != "" && strings.EqualFold(l.Of, "sum("+tc.Amount+")") {
				l.Currency = tc.AmountUnit // the Card names none for a tool's own amount
			}
			for _, t := range h.Tools {
				at(t)
			}
			r := at(h.Tools[0])
			r.Limits = append(r.Limits, l)
		}
	}
	slices.SortStableFunc(out, func(a, b Rule) int { return cmp.Or(strings.Compare(a.Tool, b.Tool), strings.Compare(a.On, b.On)) })
	named(out)
	return out
}

// named says each limit's other tools by the names their rules have.
func named(rules []Rule) {
	for i := range rules {
		for j := range rules[i].Limits {
			l := &rules[i].Limits[j]
			l.With = nil
			for _, r := range rules {
				if r.action != rules[i].action && slices.Contains(l.tools, r.action) {
					l.With = append(l.With, Other{Tool: r.Tool, On: r.On})
				}
			}
		}
	}
}

// spread puts into fixed every tool that shares a Card with one that's there: a Card is written whole or not at all.
func spread(before []Held, fixed map[string]Problem) {
	for more := true; more; {
		more = false
		on := map[string]Problem{} // by Card
		for _, h := range before {
			for _, t := range h.of() {
				if p, ok := fixed[t]; ok {
					on[h.CardID] = p
				}
			}
		}
		for _, h := range before {
			if p, ok := on[h.CardID]; ok {
				for _, t := range h.of() {
					if _, there := fixed[t]; !there {
						fixed[t], more = p, true
					}
				}
			}
		}
	}
}

// of is every tool on h's Card that h speaks for.
func (h Held) of() []string {
	if h.Buys != nil {
		if h.Buys.FillsIn != "" {
			return []string{h.Tool, h.Buys.FillsIn}
		}
		return []string{h.Tool}
	}
	return h.Tools
}

// less is f without the Cards whose tools are in fixed.
func less(f From, fixed map[string]Problem) From {
	f.Before = slices.DeleteFunc(slices.Clone(f.Before), func(h Held) bool {
		return slices.ContainsFunc(h.of(), func(t string) bool { _, ok := fixed[t]; return ok })
	})
	return f
}

// without is rules as they're sent, without the tools in fixed, and the account's tool that each is for.
func without(rules []Rule, fixed map[string]Problem) (out []Rule, actions []Action) {
	for _, r := range rules {
		if _, ok := fixed[r.action]; !ok {
			out, actions = append(out, r), append(actions, Action{Tool: r.Tool, On: r.On, Action: r.action})
		}
	}
	return out, actions
}

func cloned(rules []Rule) []Rule {
	out := slices.Clone(rules)
	for i := range out {
		out[i].Limits = slices.Clone(out[i].Limits)
	}
	return out
}

// changing is a change being put into the rules in force.
type changing struct {
	f        From
	actions  []Action
	rules    []Rule
	fixed    map[string]Problem
	problems []Problem
}

func (c *changing) say(tool, on, field, code, why string, can ...string) {
	c.problems = append(c.problems, Problem{Code: code, Tool: tool, On: on, Field: field, Why: why, Can: can})
}

// apply puts ch in, what goes first, and answers the Cards that end with a tool KIFF can't write anything else of.
func (c *changing) apply(ch Change) (ends []string) {
	seen := map[string]bool{}
	once := func(tool, on, field, key string) bool {
		if seen[key] {
			c.say(tool, on, field, Twice, "this change names it twice")
			return false
		}
		seen[key] = true
		return true
	}
	gone := map[string]bool{} // the tools it takes away whole
	for _, a := range ch.Away {
		action := c.find(a.Tool, a.On, true)
		if action == "" {
			continue
		}
		if a.Limit == nil {
			if once(a.Tool, a.On, "tool", action) {
				gone[action] = true
			}
			continue
		}
		if !once(a.Tool, a.On, "limit", action+"\x00"+a.Limit.String()) || c.stuck(a.Tool, a.On, action) {
			continue
		}
		if i, j := c.limit(a.Tool, a.On, "limit", action, *a.Limit, nil, true); i >= 0 {
			c.rules[i].Limits = slices.Delete(c.rules[i].Limits, j, j+1)
		}
	}
	for _, p := range ch.Put {
		action := c.find(p.Tool, p.On, false)
		if action == "" || !once(p.Tool, p.On, "tool", action) || c.stuck(p.Tool, p.On, action) {
			continue
		}
		if c.f.gone(action) {
			c.say(p.Tool, p.On, "tool", NotConnected, "its app isn't connected now, so nothing new can be said of it; connect it again first")
			continue
		}
		i := slices.IndexFunc(c.rules, func(r Rule) bool { return r.action == action })
		if i < 0 {
			i, c.rules = len(c.rules), append(c.rules, Rule{Tool: p.Tool, On: p.On, action: action})
		}
		r := &c.rules[i]
		if p.On != "" {
			r.On = p.On // as the change names it, so that its answer is found by it
		}
		if p.EachCall != "" {
			if r.EachCall != p.EachCall {
				r.kept = 0 // it goes to the tools that do so, and waits as they do
			}
			r.EachCall = p.EachCall
		}
		if p.Wait != "" {
			r.Wait = p.Wait
		}
		if p.Purchase != nil {
			b := Purchase{}
			if r.Purchase != nil {
				b = *r.Purchase
			} else if slices.ContainsFunc(c.rules, func(o Rule) bool { return o.Purchase != nil }) {
				c.say(p.Tool, p.On, "purchase", "", "one Card buys for an agent, so one rule does")
				continue
			}
			b.Currency = cmp.Or(p.Purchase.Currency, b.Currency)
			if p.Purchase.Ways != nil {
				b.Ways = p.Purchase.Ways
			}
			if p.Purchase.Categories != nil {
				b.Categories = p.Purchase.Categories
			}
			if p.Purchase.Shops != nil { // none of them, where they buy anywhere again
				b.Shops = p.Purchase.Shops
			}
			r.Purchase = &b
		}
		for n, l := range p.Limits {
			field := strings.TrimSuffix(limitAt(n, ""), ".")
			if once(p.Tool, p.On, field, action+"\x00"+l.name().String()) {
				c.putLimit(p, action, field, l)
			}
		}
	}
	for action := range gone {
		if _, ok := c.fixed[action]; ok {
			ends = append(ends, c.endFixed(action, gone)...)
		}
	}
	c.drop(gone)
	slices.Sort(ends)
	return slices.Compact(ends)
}

// newSumBare is said of a new sum of money that says no currency: only a limit whose figure stays keeps the one it had.
const newSumBare = "a new sum of money says its currency; without one, nobody can tell what the figure is in"

// putLimit puts l on action's tool: in the place of the one with its name, or as one more.
func (c *changing) putLimit(p Put, action, field string, put PutLimit) {
	l := put.Limit
	if put.Most != nil {
		if l.Most = *put.Most; l.Most <= 0 {
			c.say(p.Tool, p.On, field+".most", "", aboveZero, Asks)
			return
		}
	}
	others := []string{action}
	for _, o := range l.With {
		other := c.find(o.Tool, o.On, true)
		if other == "" {
			return
		}
		others = append(others, other)
	}
	slices.Sort(others)
	var with []string
	if l.With != nil {
		with = others
	}
	n := len(c.problems)
	i, j := c.limit(p.Tool, p.On, field, action, l.name(), with, false)
	if len(c.problems) > n {
		return
	}
	l.tools = others
	if i >= 0 {
		had := c.rules[i].Limits[j]
		if l.Currency == "" && had.Currency != "" && l.Most != 0 && l.Most != had.Most {
			c.say(p.Tool, p.On, field+".currency", "", newSumBare, had.Currency) // its figure could be in any unit
			return
		}
		if l.With == nil {
			l.tools = had.tools
		}
		l.Most, l.Currency = cmp.Or(l.Most, had.Most), cmp.Or(l.Currency, had.Currency)
	}
	to := slices.IndexFunc(c.rules, func(r Rule) bool { return r.action == action })
	if i == to {
		c.rules[i].Limits[j] = l
		return
	}
	if i >= 0 {
		c.rules[i].Limits = slices.Delete(c.rules[i].Limits, j, j+1) // a total said under another of its tools
	}
	c.rules[to].Limits = append(c.rules[to].Limits, l)
}

// find is the account's tool that a change names, or "" once it's said why there's none. ruled: it has to have a rule.
func (c *changing) find(tool, on string, ruled bool) string {
	var fit []Action
	has := func(action string) bool {
		return slices.ContainsFunc(c.rules, func(r Rule) bool { return strings.EqualFold(r.action, action) })
	}
	for _, a := range c.actions {
		if a.Tool == tool && (on == "" || a.On == on) && (!ruled || has(a.Action)) {
			fit = append(fit, a)
		}
	}
	if len(fit) == 0 {
		for _, r := range c.rules { // one that no connection gives now goes by KIFF's own name
			if r.Tool == tool && (on == "" || r.On == on) {
				fit = append(fit, Action{Tool: r.Tool, On: r.On, Action: r.action})
			}
		}
	}
	switch len(fit) {
	case 1:
		for _, r := range c.rules {
			if strings.EqualFold(r.action, fit[0].Action) {
				return r.action
			}
		}
		return fit[0].Action
	case 0:
		var there []string
		for _, r := range c.rules {
			there = append(there, strings.TrimSuffix(r.Tool+" on "+r.On, " on "))
		}
		c.say(tool, on, "tool", NotThere, "this agent has no such tool", there...)
	default:
		var can []string
		for _, a := range fit {
			can = append(can, "on "+a.On)
		}
		c.say(tool, on, "on", TwoFit, "more than one connection has this tool: say which one", can...)
	}
	return ""
}

// limit is where the limit named n that counts action's tool is, by its rule and its place there, or -1. with, where it's said, is
// every tool that it counts. must: it has to be there.
func (c *changing) limit(tool, on, field, action string, n Name, with []string, must bool) (rule, at int) {
	type place struct{ i, j int }
	var fit []place
	var there []string
	for i, r := range c.rules {
		for j, l := range r.Limits {
			if !slices.Contains(l.tools, action) {
				continue
			}
			there = append(there, l.name().String())
			if l.name() == n {
				fit = append(fit, place{i, j})
			}
		}
	}
	if len(fit) > 1 && with != nil {
		same := slices.DeleteFunc(slices.Clone(fit), func(p place) bool { return !slices.Equal(c.rules[p.i].Limits[p.j].tools, with) })
		if len(same) == 1 {
			fit = same
		}
	}
	switch {
	case len(fit) == 1:
		return fit[0].i, fit[0].j
	case len(fit) > 1:
		var can []string
		for _, p := range fit {
			said := "of this tool alone"
			if l := c.rules[p.i].Limits[p.j]; len(l.tools) > 1 {
				said = "with " + strings.Join(slices.DeleteFunc(slices.Clone(l.tools), func(t string) bool { return t == action }), ", ")
			}
			can = append(can, said)
		}
		c.say(tool, on, field, TwoFit, "more than one limit has this name", can...)
	case must:
		c.say(tool, on, field, NotThere, "this tool has no such limit", there...)
	}
	return -1, -1
}

// stuck says why action's tool can't be written now, where it can't.
func (c *changing) stuck(tool, on, action string) bool {
	p, ok := c.fixed[action]
	if ok {
		p.Tool, p.On = tool, on
		c.problems = append(c.problems, p)
	}
	return ok
}

// endFixed ends the Cards of a tool that KIFF can't write now, where every tool on them goes.
func (c *changing) endFixed(action string, gone map[string]bool) (ends []string) {
	for _, h := range c.f.Before {
		if !slices.Contains(h.of(), action) {
			continue
		}
		if slices.ContainsFunc(h.of(), func(t string) bool { return !gone[t] }) {
			r := c.rules[slices.IndexFunc(c.rules, func(r Rule) bool { return r.action == action })]
			c.stuck(r.Tool, r.On, action)
			return nil
		}
		ends = append(ends, h.CardID)
	}
	return ends
}

// drop takes the tools in gone away. A total over several stays over the others.
func (c *changing) drop(gone map[string]bool) {
	var homeless []Limit
	for i := range c.rules {
		r := &c.rules[i]
		var keep []Limit
		for _, l := range r.Limits {
			had := len(l.tools)
			l.tools = slices.DeleteFunc(slices.Clone(l.tools), func(t string) bool { return gone[t] })
			switch {
			case len(l.tools) == 0:
			case gone[r.action] && had > 1:
				homeless = append(homeless, l)
			default:
				keep = append(keep, l)
			}
		}
		r.Limits = keep
	}
	c.rules = slices.DeleteFunc(c.rules, func(r Rule) bool { return gone[r.action] })
	for _, l := range homeless {
		i := slices.IndexFunc(c.rules, func(r Rule) bool { return r.action == l.tools[0] })
		c.rules[i].Limits = append(c.rules[i].Limits, l)
	}
}

// stays is what of each rule is as it was. A term that the change names again as it stands is one of them: nothing of it is new.
func (c *changing) stays(was []Rule) []Stay {
	out := make([]Stay, len(c.rules))
	for i, r := range c.rules {
		out[i].Limits = []int{}
		at := slices.IndexFunc(was, func(w Rule) bool { return w.action == r.action })
		if at < 0 {
			continue
		}
		out[i].EachCall, out[i].Kept = sameButLimits(was[at], r), true
		for j, l := range r.Limits {
			if inForce(was, l) {
				out[i].Limits = append(out[i].Limits, j)
			}
		}
	}
	return out
}

// inForce says whether was has l, over the very tools it counts.
func inForce(was []Rule, l Limit) bool {
	return slices.ContainsFunc(was, func(w Rule) bool {
		return slices.ContainsFunc(w.Limits, func(o Limit) bool {
			return o.name() == l.name() && o.Most == l.Most && strings.EqualFold(o.Currency, l.Currency) && sameSet(o.tools, l.tools)
		})
	})
}
