// Package cardrules writes an agent's Cards from the rules its owner agreed: one rule for each tool, in the owner's own
// figures. What a Card needs beyond them (the openings, which tools share one) is KIFF's, and is written here alone.
//
// Each limit is a Card of its own, under an id it keeps for as long as the agent has it. A limit then changes without
// touching another, and what was already counted stays counted: a Card is written with what its tools have had already
// (mandate.Beginning), whichever id its limit lands on. Only a limit for each item can't be carried so, since each Card
// keeps its items under a mark of its own.
package cardrules

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// What each call of a tool does when no limit speaks.
const (
	Runs = "runs"
	Asks = "asks"
)

// What happens to a call past a limit.
const (
	PastAsks    = "asks"
	PastRefused = "refused"
)

// Each is the window of a limit on one call.
const Each = "each"

// Count is what a limit on the number of calls counts.
const Count = "count"

// Rule is what the owner agreed for one tool, by the names they read. A field they gave no answer for isn't there.
type Rule struct {
	Tool string `json:"tool"`
	// On is which of their connections, by the name they know it by, where they have two of one app and said which.
	On       string  `json:"on,omitempty"`
	EachCall string  `json:"each_call"`
	Limits   []Limit `json:"limits,omitempty"`
	// Wait is how long a question about it waits, as a Card spells one ("2h").
	Wait string `json:"wait,omitempty"`
	// Purchase is there for the tool that pays a shop's checkout, and for no other.
	Purchase *Purchase `json:"purchase,omitempty"`

	action string        // the account's tool it's for (resolve)
	under  []Limit       // the other rules' limits that count it too (resolve)
	kept   time.Duration // how long its questions wait on the Card in force, where it's read from one (standing)
}

// holding is every limit that counts r's tool, whichever rule says it.
func (r Rule) holding() []Limit { return append(slices.Clone(r.Limits), r.under...) }

// Other is another rule's tool, as that rule names it.
type Other struct {
	Tool string `json:"tool"`
	On   string `json:"on,omitempty"`
}

// Action is which of the account's tools a rule is for: KIFF's own name for it has its connection in it, and nobody agreed
// to it by that name. Said beside the rules, never in them.
type Action struct {
	Tool   string `json:"tool"`
	On     string `json:"on,omitempty"`
	Action string `json:"action"`
	// Stays is KIFF's own, where the agent has Cards in force: what of its rule stays as its owner signed it, so it's in what they
	// sign.
	Stays *Stay `json:"stays,omitempty"`
}

// Limit is one figure: of what, how much, over what, and what happens past it.
type Limit struct {
	Of       string `json:"of"` // count, or sum(<the tool's argument>)
	Most     int64  `json:"most"`
	Currency string `json:"currency,omitempty"`
	Window   string `json:"window"` // each, or a Card's window
	Past     string `json:"past"`
	Per      string `json:"per,omitempty"` // for each value of this argument
	// With are the other tools it counts together with its rule's, each by its own rule: "€410 a day in all", said once.
	With []Other `json:"with,omitempty"`

	tools []string // the account's tools it counts (resolve)
}

// Problem is a rule KIFF can't hold as it was agreed: which tool, which of its fields, why, and what KIFF can hold
// instead. Every one is answered at once.
type Problem struct {
	Code  string   `json:"code,omitempty"` // what's wrong with what a change names (NotThere and the others), or none
	Tool  string   `json:"tool"`
	On    string   `json:"on,omitempty"`
	Field string   `json:"field"`
	Why   string   `json:"why"`
	Can   []string `json:"can,omitempty"`
}

// Held is what a Card in force holds of one limit, read from the Card itself (HeldBy): that limit of its one tool, or
// tools with none (Shared). Nothing else is kept of the rules it came from, so nothing can say otherwise than the Card
// signed.
type Held struct {
	CardID string
	Tool   string // KIFF's name for it (Action.Action); of several, the first
	Limit  *Limit
	// Tools are the tools Limit counts: Tool alone for a figure for each call, and each of the Card's for a total. With Shared, they're
	// those of the Card.
	Tools []string
	// Wait is how long its questions wait.
	Wait time.Duration
	// Shared is Runs or Asks on the Card of the tools with no limit that run, or that ask each time.
	Shared string
	// RefusesPast is that a Card whose tools run refuses past KIFF's own ceiling, as Cards did before KIFF wrote them. No rule says
	// it and no owner asked for it; but on such a Card a call that asks is refused too, so only one of looks alone is a rule's.
	RefusesPast bool
	// Idle is that Limit is a figure for one call on a Card that asks before every call, so it says nothing more. No rule is
	// written over it, so it takes no Card's id; a change that leaves it out says that it goes.
	Idle bool
	// Buys is what the Card that buys holds, in place of Limit.
	Buys *Buys
	// Kinds are the kinds its owner signed for its tools, by tool.
	Kinds map[string]Kind
}

// Kind is what the owner signed that a tool does (mandate.Grant.Kind), and where that came from.
type Kind struct {
	Kind, From string
	// SaidOf is the tool they gave their whole word on beside it (mandate.Grant.SaidOf), or "".
	SaidOf string
}

// Written is what the rules make: the Cards, and the Cards of before that no rule needs now.
type Written struct {
	Cards []contract.Card
	Ends  []string
	// AsksAnyway are the rules that say their tool runs, where KIFF asks before every call of it.
	AsksAnyway []AsksAnyway
	// OnNoCard are the figures of the rules that no Card holds.
	OnNoCard []OnNoCard
}

// OnNoCard is a rule's figures that are on no Card: past each it asks, and every call of its tool asks before that. Nothing is
// lost by it and it's no other rule, but whoever gave one isn't told that it's on the Card.
type OnNoCard struct {
	Tool   string  `json:"tool"`
	On     string  `json:"on,omitempty"`
	Action string  `json:"action"`
	Limits []Limit `json:"limits"`
}

// From is who the Cards are for and what KIFF knows when it writes them.
type From struct {
	Agent  string
	Domain string
	// Classes are the account's tools as KIFF classes them.
	Classes map[string]tooloutcome.ToolClass
	// Kinds are the kinds the owner signed for the agent's tools, by tool: each is written again on any Card written for it.
	Kinds map[string]Kind
	// Before is what the agent's Cards in force hold (HeldBy).
	Before []Held
	// Gone says that a tool on a Card in force is none of the account's now, its app not being connected; nil: none is.
	Gone func(action string) bool
	// Taken says a Card id was ever used on the account.
	Taken func(id string) bool
	// Pays says a tool pays a shop's checkout; nil: none does.
	Pays func(action string) bool
	// PaysAlone says KIFF pays, on this account and in this currency, a purchase a Card decided without its owner; nil: none.
	PaysAlone func(currency string) bool
	// DeliverTo is where what it buys goes, where its owner said so on their own session. Unsaid, the Card in force keeps its own.
	DeliverTo *contract.CardAddress
	// Redelivers is that their owner has just said where, and this isn't their session: the Card is written with none, so it
	// waits for theirs, and never keeps the one it had as if nothing was said.
	Redelivers bool
}

// placed is one limit of a rule, on the Card it goes on.
type placed struct {
	Rule
	at   int // its place among its rule's limits, as sent
	l    Limit
	id   string
	wait time.Duration
}

// meet says whether two sets of tools share one.
func meet(a, b []string) bool {
	return slices.ContainsFunc(a, func(t string) bool { return slices.Contains(b, t) })
}

// Write makes the Cards rules ask for, or says every rule KIFF can't hold. The same rules over the same Cards always
// make the same Cards, so what a preview showed is what a submit stores.
func Write(f From, rules []Rule, actions []Action) (Written, []Problem) {
	var out Written
	rules, problems := resolve(rules, actions)
	problems = append(problems, check(f, rules)...)
	if len(problems) > 0 {
		return out, problems
	}
	slices.SortStableFunc(rules, func(a, b Rule) int { return strings.Compare(a.action, b.action) })
	left := slices.DeleteFunc(slices.Clone(f.Before), func(h Held) bool { return h.Idle }) // its Card is there by what it's shared for
	used := map[string]bool{}
	idFor := func(match func(Held) bool, slot ...string) string {
		if i := slices.IndexFunc(left, match); i >= 0 {
			id := left[i].CardID
			left = slices.Delete(left, i, i+1)
			used[id] = true
			return id
		}
		return newID(f, used, slot...)
	}

	// The tools with no limit share a Card: those that run, and those that ask each time, apart where their questions wait
	// for another time, since a Card has one. Nothing is counted on it, so which id it has loses nobody anything.
	for _, shared := range []string{Runs, Asks} {
		// Where they said no time, the Card they have keeps its own.
		unsaid := mandate.DefaultHoldExpiry
		if at := slices.IndexFunc(left, func(h Held) bool { return h.Shared == shared }); at >= 0 &&
			!slices.ContainsFunc(left, func(h Held) bool { return h.Shared == shared && h.Wait == unsaid }) {
			unsaid = left[at].Wait
		}
		grants, waits := map[time.Duration][]contract.CardGrant{}, []time.Duration{}
		for _, r := range rules {
			if r.Purchase != nil || fillsToBuy(f, rules, r) || sharedOf(r, classOf(f, r.action)) != shared {
				continue
			}
			w := waitOf(r, unsaid)
			if r.Wait == "" && r.kept > 0 {
				w = r.kept
			}
			if !slices.Contains(waits, w) {
				waits = append(waits, w)
			}
			grants[w] = append(grants[w], grantOf(f, r, shared == Asks))
		}
		slices.Sort(waits)
		ids := make([]string, len(waits))
		// The Card that waits as long already keeps its id; then any other of its kind.
		for i, w := range waits {
			if at := slices.IndexFunc(left, func(h Held) bool { return h.Shared == shared && h.Wait == w }); at >= 0 {
				ids[i] = idFor(func(h Held) bool { return h.CardID == left[at].CardID })
			}
		}
		for i, w := range waits {
			if ids[i] == "" {
				ids[i] = idFor(func(h Held) bool { return h.Shared == shared }, shared)
			}
			card := newCard(f, ids[i], PastAsks, w, grants[w])
			if shared == Asks {
				// A count of none is how a Card says that each call asks.
				card.Aggregates = []contract.CardAggregate{{Quantity: Count, Limit: 0, Window: string(mandate.WindowCalendarDay)}}
			}
			out.Cards = append(out.Cards, card)
		}
	}

	var all []*placed
	for _, r := range rules {
		if r.Purchase != nil {
			// One Card buys for an agent, so its figures are on that one, and it keeps its id whatever changes on it.
			wait, to := mandate.DefaultHoldExpiry, f.DeliverTo
			var fills *Rule
			if at := slices.IndexFunc(rules, func(o Rule) bool { return contract.ActBesidePay(r.action) == o.action && fillsToBuy(f, rules, o) }); at >= 0 {
				fills = &rules[at]
			}
			if at := slices.IndexFunc(left, func(h Held) bool { return h.Buys != nil }); at >= 0 {
				wait = left[at].Wait
				if a := left[at].Buys.DeliverTo; to == nil && a != nil && !f.Redelivers {
					to = &contract.CardAddress{Name: a.Name, Line1: a.Line1, Line2: a.Line2, PostalCode: a.PostalCode, City: a.City, Region: a.Region, Country: a.Country}
				}
			}
			out.Cards = append(out.Cards, buyingCard(f, r, idFor(func(h Held) bool { return h.Buys != nil }, "buys"), waitOf(r, wait), to, fills))
			if anyway := asksAnyway(f, r); anyway != nil {
				out.AsksAnyway = append(out.AsksAnyway, *anyway)
			}
			if aloneUpTo(f, r) == 0 {
				out.leaveOff(r, func(l Limit) bool { return l.Past == PastAsks }) // as buyingCard does
			}
			continue
		}
		if fillsToBuy(f, rules, r) {
			continue // on the Card that buys
		}
		anyway := asksAnyway(f, r)
		if anyway != nil {
			out.AsksAnyway = append(out.AsksAnyway, *anyway)
		}
		// Every call asks already, so a figure for each past which it asks says nothing more. Nor does any other, where no
		// figure would let the tool run: on a Card it would read as one that counts.
		needless := func(l Limit) bool {
			return l.Window == Each && l.Past == PastAsks && sharedOf(r, classOf(f, r.action)) == Asks || anyway != nil && anyway.needless(l)
		}
		out.leaveOff(r, needless)
		for i, l := range r.Limits {
			if needless(l) {
				continue
			}
			all = append(all, &placed{Rule: r, at: i, l: l, wait: mandate.DefaultHoldExpiry})
		}
	}
	// A limit that only changed its figure, or what happens past it, is found first; then one whose window changed. One that
	// counts the same tools goes before one that counts another set of them, and what's counted already stays either way.
	for _, same := range []func(a, b Limit) bool{sameLimit, sameCounted} {
		for _, whole := range []bool{true, false} {
			for _, p := range all {
				at := slices.IndexFunc(left, func(h Held) bool {
					return h.Limit != nil && same(*h.Limit, p.l) && (slices.Equal(h.Tools, p.l.tools) || !whole && meet(h.Tools, p.l.tools))
				})
				if p.id == "" && at >= 0 {
					p.id, p.wait = left[at].CardID, left[at].Wait
					used[p.id] = true
					left = slices.Delete(left, at, at+1)
				}
			}
		}
	}
	// A Card written before with several limits keeps them. It has one answer past them all and counts each total over all
	// its tools: those of its first total. A limit that takes another answer, or counts others, goes to a Card of its own, and
	// what it counted goes with it, but for a total for each item. A figure for each call counts nothing, so it goes too.
	totals := map[string]*placed{}
	for _, p := range all {
		if p.id == "" || p.l.Window == Each {
			continue
		}
		had := totals[p.id]
		if had == nil {
			totals[p.id] = p
			continue
		}
		if p.l.Per == "" {
			if had.l.Past != p.l.Past || !slices.Equal(had.l.tools, p.l.tools) {
				p.id = ""
			}
			continue
		}
		refuse := func(field, why string, can ...string) {
			problems = append(problems, Problem{Tool: p.Tool, On: p.On, Field: limitAt(p.at, field), Why: "this limit is on one Card with another, which " + why + ", and on a Card of its own it would count from zero again", Can: can})
		}
		if had.l.Past != p.l.Past {
			refuse("past", "has one answer past both", had.l.Past)
		}
		if !slices.Equal(had.l.tools, p.l.tools) {
			refuse("with", "counts the same tools for both")
		}
	}
	firsts := map[string]*placed{}
	for _, p := range all {
		if p.id == "" || p.l.Window != Each {
			continue
		}
		switch t, f := totals[p.id], firsts[p.id]; {
		case t != nil && (t.l.Past != p.l.Past || !slices.Contains(t.l.tools, p.action)), t == nil && f != nil && f.l.Past != p.l.Past:
			p.id = ""
		case f == nil:
			firsts[p.id] = p
		}
	}
	at := map[string]int{}
	for _, p := range all {
		if p.id == "" {
			slot := []string{p.action, p.l.Of, p.l.Per, p.l.Window}
			if len(p.l.tools) > 1 {
				slot = append(slot, p.l.tools...)
			}
			p.id = newID(f, used, slot...)
		}
		n, there := at[p.id]
		if !there {
			n = len(out.Cards)
			at[p.id] = n
			out.Cards = append(out.Cards, newCard(f, p.id, p.l.Past, waitOf(p.Rule, p.wait), nil))
		}
		card := &out.Cards[n]
		for _, tool := range p.l.tools {
			if !slices.ContainsFunc(card.Grants, func(g contract.CardGrant) bool { return g.Action == tool }) {
				card.Grants = append(card.Grants, grantOf(f, rules[slices.IndexFunc(rules, func(r Rule) bool { return r.action == tool })], false))
			}
		}
		if p.l.Window == Each {
			g := &card.Grants[slices.IndexFunc(card.Grants, func(g contract.CardGrant) bool { return g.Action == p.action })]
			g.PerActionMax = append(g.PerActionMax, contract.CardPerAction{Quantity: p.l.Of, Max: p.l.Most})
		} else {
			t := contract.CardAggregate{Quantity: p.l.Of, Limit: p.l.Most, Window: p.l.Window, Per: p.l.Per}
			if p.l.Of == Count {
				t.Measure = string(mandate.MeasureEffects) // "three a day" is three done: one proved to have done nothing isn't of them
			}
			card.Aggregates = append(card.Aggregates, t)
		}
	}
	if len(problems) > 0 {
		return Written{}, problems
	}
	for _, h := range left {
		// One of a Card's limits gone, the Card that keeps another stays.
		if !used[h.CardID] && !slices.Contains(out.Ends, h.CardID) {
			out.Ends = append(out.Ends, h.CardID)
		}
	}
	return out, nil
}

// HeldBy reads what m holds, one for each of its limits, or says it's no Card a rule makes: one with a tool that no limit on
// it counts, or a term no rule has (a scope, a state, an end date). KIFF's own ceiling is no limit of its owner's, and
// room given beside a total stays with it as the Card is written again (mandate.WithRoomKept). A field of a Card is read here, refused here, or named with why neither is needed
// (TestEveryFieldOfACardIsReadOrRefused).
func HeldBy(m mandate.Mandate) ([]Held, bool) {
	if !m.ValidUntil.IsZero() || m.Environment != "" {
		return nil, false
	}
	var limits []Limit
	var past string
	switch m.OnExceed {
	case mandate.OnExceedOwner, "":
		past = PastAsks
	case mandate.OnExceedRefuse:
		past = PastRefused
	default:
		return nil, false
	}
	var kinds map[string]Kind
	for _, g := range m.Grants {
		if len(g.EntityStates) > 0 || g.Resources != nil || len(g.NextSteps) > 0 {
			return nil, false
		}
		for _, p := range g.PerAction {
			if p.Quantity.Per != "" || len(p.Quantity.Actions) > 0 {
				return nil, false
			}
			limits = append(limits, Limit{Of: p.Quantity.String(), Most: p.Max, Window: Each, Past: past, tools: []string{g.Action}})
		}
		if g.Kind != "" || g.SaidOf != "" {
			if kinds == nil {
				kinds = map[string]Kind{}
			}
			kinds[g.Action] = Kind{Kind: g.Kind, From: g.KindFrom, SaidOf: g.SaidOf}
		}
	}
	caps := len(limits)
	each, ceiling := false, false // a count of none, which says that each call asks; KIFF's own ceiling
	tools := make([]string, len(m.Grants))
	for i, g := range m.Grants {
		tools[i] = g.Action
	}
	slices.Sort(tools)
	for _, a := range m.Aggregates {
		// A count is of what was done, and of every try on a Card from before; a sum is of what moved.
		if len(a.Quantity.Actions) > 0 || a.Quantity.Kind == mandate.KindSum && a.EffectiveMeasure() != mandate.MeasureEffects {
			return nil, false
		}
		switch {
		case a.Guard():
			ceiling = true
		case a.Limit == 0 && a.Quantity.String() == Count && a.Quantity.Per == "" && past == PastAsks && !each:
			each = true
		default:
			limits = append(limits, Limit{Of: a.Quantity.String(), Most: a.Limit, Window: string(a.Window), Past: past, Per: a.Quantity.Per, tools: tools})
		}
	}
	if slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return g.Purchase != nil }) {
		h, ok := buysOf(m, len(limits)-caps)
		h.Kinds = kinds
		return []Held{h}, ok
	}
	h := Held{CardID: m.ID, Wait: m.HoldFor(), Kinds: kinds}
	switch {
	case each && caps == len(limits):
		h.Shared, h.Tools = Asks, tools
		out := []Held{h}
		for _, l := range limits {
			idle := h
			idle.Shared, idle.Idle, idle.Tool, idle.Tools, idle.Limit = "", true, l.tools[0], l.tools, &l
			out = append(out, idle)
		}
		return out, true
	case each:
		return nil, false // a total beside it counts what they approve, and no rule says both
	case len(limits) == 0 && (past == PastAsks || ceiling):
		h.Shared, h.Tools, h.RefusesPast = Runs, tools, past == PastRefused
		return []Held{h}, true
	case len(limits) == 0:
		return nil, false
	case caps == len(limits) && slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return len(g.PerAction) == 0 }):
		return nil, false
	}
	var out []Held
	for i, l := range limits {
		// Two of one thing over one time, a figure of none beside another, or one item's total over several tools, is nothing
		// a rule says.
		if len(limits) > 1 && l.Most == 0 || len(l.tools) > 1 && l.Per != "" ||
			slices.ContainsFunc(limits[:i], func(o Limit) bool { return sameLimit(o, l) && slices.Equal(o.tools, l.tools) }) {
			return nil, false
		}
		one := h
		one.Tool, one.Tools, one.Limit = l.tools[0], l.tools, &l
		out = append(out, one)
	}
	return out, true
}

// resolve gives each rule the account's tool it's for. A rule may be for the same tool on two connections only where
// nothing it says adds up over a time: a Card for each would let through twice what was agreed, and one total over both is
// a rule nobody stated.
func resolve(rules []Rule, actions []Action) ([]Rule, []Problem) {
	var out []Rule
	var problems []Problem
	named := make([]bool, len(actions))
	for _, r := range rules {
		var on []string
		n := len(out)
		for i, a := range actions {
			if a.Tool != r.Tool || r.On != "" && a.On != r.On {
				continue
			}
			named[i] = true
			r.action = a.Action
			out, on = append(out, r), append(on, a.On)
		}
		switch over := slices.ContainsFunc(r.Limits, func(l Limit) bool { return l.Window != Each }); {
		case len(on) == 0:
			problems = append(problems, Problem{Tool: r.Tool, On: r.On, Field: "tool", Why: "none of the account's tools is said for this rule"})
		case len(on) > 1 && over:
			out = out[:n]
			problems = append(problems, Problem{Tool: r.Tool, Field: "on", Can: on,
				Why: "two connections have this tool, and a limit over a time would count on each apart: say which one, or agree a rule for each"})
		}
	}
	for i, a := range actions {
		if !named[i] {
			problems = append(problems, Problem{Tool: a.Tool, On: a.On, Field: "tool", Why: "no rule is for this tool"})
		}
	}
	return out, append(problems, together(out)...)
}

// together says which tools each limit counts, and puts one that counts others under their rules too.
func together(rules []Rule) []Problem {
	var problems []Problem
	for i := range rules {
		rules[i].Limits = slices.Clone(rules[i].Limits)
		for n := range rules[i].Limits {
			l := &rules[i].Limits[n]
			l.tools = []string{rules[i].action}
			for _, o := range l.With {
				var is []int
				for j, r := range rules {
					if r.Tool == o.Tool && (o.On == "" || r.On == o.On) {
						is = append(is, j)
					}
				}
				why := ""
				switch {
				case len(is) == 0:
					why = "no rule is for " + o.Tool + ", so nothing says what it does by itself"
				case len(is) > 1:
					why = "more than one connection has " + o.Tool + ": say which one it counts"
				case slices.Contains(l.tools, rules[is[0]].action):
					why = o.Tool + " is counted already"
				default:
					l.tools = append(l.tools, rules[is[0]].action)
					continue
				}
				problems = append(problems, Problem{Tool: rules[i].Tool, On: rules[i].On, Field: limitAt(n, "with"), Why: why})
			}
			slices.Sort(l.tools)
		}
	}
	for i := range rules {
		for j := range rules {
			for _, l := range rules[j].Limits {
				if i != j && slices.Contains(l.tools, rules[i].action) {
					rules[i].under = append(rules[i].under, l)
				}
			}
		}
	}
	return problems
}

// check is every rule KIFF can't hold as it was agreed.
func check(f From, rules []Rule) []Problem {
	var out []Problem
	seen := map[string]bool{}
	bought := false
	for _, r := range rules {
		say := func(field, why string, can ...string) {
			out = append(out, Problem{Tool: r.Tool, On: r.On, Field: field, Why: why, Can: can})
		}
		tc, known := f.Classes[r.action]
		if strings.TrimSpace(r.Tool) == "" || !known {
			say("tool", "KIFF has no such tool on this account; connect its app first")
			continue
		}
		if seen[r.action] {
			say("tool", "a tool has one rule")
			continue
		}
		seen[r.action] = true
		if d, err := time.ParseDuration(r.Wait); r.Wait != "" {
			switch asks := r.Purchase != nil || sharedOf(r, tc) != "" || slices.ContainsFunc(r.holding(), func(l Limit) bool { return l.Past == PastAsks }); {
			case err != nil || d < mandate.MinHoldExpiry || d > mandate.MaxHoldExpiry:
				say("wait", "a question waits between "+mandate.MinHoldExpiry.String()+" and "+mandate.MaxHoldExpiry.String()+", as in 2h")
			case !asks:
				say("wait", "nothing this rule does asks a question, so nothing waits")
			}
		}
		if r.EachCall != Runs && r.EachCall != Asks {
			say("each_call", "each_call is runs or asks", Runs, Asks)
			continue
		}
		switch pays := f.Pays != nil && f.Pays(r.action); {
		case pays && r.Purchase == nil:
			say("purchase", "this tool pays a shop's checkout, so its rule says what may be bought: the currency, the kinds of shop, and the ways to pay")
			continue
		case !pays && r.Purchase != nil:
			say("purchase", "this tool pays no shop's checkout, so its rule has no purchase")
			continue
		case pays && bought:
			say("purchase", "one Card buys for an agent, so one rule does")
			continue
		case pays:
			bought = true
			checkPurchase(r, say)
			continue
		}
		var before []Limit
		for i, l := range r.Limits {
			at := func(field string) string { return limitAt(i, field) }
			arg, sum := sumOf(l.Of)
			q, err := mandate.ParseQuantity(l.Of)
			spelled := err == nil && q.String() == l.Of
			switch {
			case err == nil && !spelled:
				// One spelling, the Card's: two of one limit would be two limits here, two digests, and a figure whose Card
				// nobody finds again from its rule.
				say(at("of"), "a limit is spelled as its Card spells it", q.String())
			case l.Of != Count && !sum:
				say(at("of"), "a limit is of count, or of sum(<an argument of the tool>)", Count)
			case sum && tc.Amount != "" && !strings.EqualFold(arg, tc.Amount):
				say(at("of"), "the tool's amount is "+tc.Amount, "sum("+tc.Amount+")")
			case sum && tc.AmountUnit != "" && !strings.EqualFold(l.Currency, tc.AmountUnit):
				say(at("currency"), "the tool's amount is in "+tc.AmountUnit, tc.AmountUnit)
			case (!sum || tc.AmountUnit == "") && l.Currency != "":
				say(at("currency"), "KIFF doesn't know this to be an amount in a currency, so it would hold the figure in whatever the call is in")
			}
			if l.Most <= 0 {
				say(at("most"), aboveZero, Asks)
			} else if l.Most > maxMost {
				say(at("most"), "a figure is at most "+strconv.FormatInt(maxMost, 10))
			}
			if l.Past != PastAsks && l.Past != PastRefused {
				say(at("past"), "past a limit a call asks or is refused", PastAsks, PastRefused)
			}
			if l.Per != strings.TrimSpace(l.Per) {
				say(at("per"), "a limit is spelled as its Card spells it", strings.TrimSpace(l.Per))
			}
			switch {
			case l.Window == Each && l.Of == Count:
				say(at("window"), "one call is always one; a count needs a time", windows...)
			case l.Window == Each && tc.Class != mandate.ClassMoney:
				say(at("window"), "a figure for each call is for what moves money", windows...)
			case l.Window == Each && l.Per != "":
				say(at("per"), "a limit on each call is already apart for each")
			case l.Window != Each && !slices.Contains(windows, l.Window):
				say(at("window"), "KIFF has no such window", append([]string{Each}, windows...)...)
			}
			if why := inAll(f, rules, r, l); why != "" {
				say(at("with"), why)
			}
			again := func(o Limit) bool { return sameLimit(o, l) && o.Past == l.Past && slices.Equal(o.tools, l.tools) }
			if slices.ContainsFunc(before, again) || len(l.tools) > 1 && l.tools[0] != r.action && slices.ContainsFunc(r.under, again) {
				say(at("window"), "two limits count the same thing over the same time")
			}
			before = append(before, l)
		}
	}
	return out
}

func limitAt(i int, field string) string { return "limits[" + strconv.Itoa(i) + "]." + field }

// windows are the times a Card's total can run over.
var windows = []string{string(mandate.WindowRollingHour), string(mandate.WindowCalendarDay), string(mandate.WindowRollingDay),
	string(mandate.WindowRollingWeek), string(mandate.WindowLifetime)}

// What its owner signed that it does counts in place of KIFF's class, as it does for each call.
func classOf(f From, tool string) tooloutcome.ToolClass {
	tc := f.Classes[tool]
	if k, ok := f.Kinds[tool]; ok && k.Kind != tc.Class {
		tc.Class, tc.Unknown, tc.Unproved, tc.Conditioned, tc.Opens = k.Kind, false, false, false, nil
	}
	return tc
}

// grantOf is r's tool on a Card, with what KIFF knows to add: its opening, and the kind its owner signed.
func grantOf(f From, r Rule, asks bool) contract.CardGrant {
	k, tc := f.Kinds[r.action], classOf(f, r.action)
	opens := opensFor(tc, asks)
	if k.SaidOf != "" && k.Kind != mandate.ClassRead { // a call of it that carries a sum, or one after it changed, is of its own class: opened it asks, and unopened it's refused
		opens = opensFor(f.Classes[r.action], true)
	}
	if !asks && searchesAlone(r, tc) {
		opens = append(opens, contract.CardOpening{Class: tc.Class, Argument: contract.ClassArgStep, Value: contract.StepSearch})
	}
	return contract.CardGrant{Action: r.action, Opens: opens, Kind: k.Kind, KindFrom: k.From, SaidOf: k.SaidOf}
}

// sharedOf is which shared Card r's tool is on: Asks for one KIFF asks about each time, whatever its limits, Runs for one
// that runs with no limit, "" for one its limits alone hold. A tool KIFF asks about needs a Card that asks: on Cards
// that refuse alone, the question would come back to its agent as a refusal.
func sharedOf(r Rule, tc tooloutcome.ToolClass) string {
	switch {
	case searchesAlone(r, tc):
		return Runs
	case reachesPastAStop(r, tc):
		return Asks
	case r.EachCall == Asks, tc.Unknown, tc.HandsOutEvery && mandate.GatedClass(tc.Class), tc.Class == mandate.ClassMoney && !bounded(r, tc),
		(tc.Class == mandate.ClassIrreversible || tc.Class == mandate.ClassDelete) && !counted(r) && tc.About() == "":
		return Asks
	case len(r.holding()) > 0:
		return ""
	}
	return Runs
}

// reachesPastAStop says that r's calls run and are refused past a figure ("at most ten a day"), where each of them asks: nothing
// binds who it reaches (tooloutcome.Reaches.Anyone), and no figure does. A Card that refuses past its figures can't ask, so on
// that Card alone every call would be refused, the first too. It goes on the Card that asks each time as well, and the figure
// still stops it.
func reachesPastAStop(r Rule, tc tooloutcome.ToolClass) bool {
	return r.EachCall == Runs && tc.Reaches != nil && tc.Reaches.Anyone && slices.ContainsFunc(r.holding(), func(l Limit) bool { return l.Past == PastRefused })
}

// searchesAlone says whether r lets a search on a page go by itself: it's the page tool of a browser's connection, it runs, no
// figure counts it, and its person's yes names each site. Its other steps ask, on the same Card.
func searchesAlone(r Rule, tc tooloutcome.ToolClass) bool {
	return r.EachCall == Runs && tc.Unknown && contract.PageTool(r.action) && len(tc.Sites) > 0 && len(r.holding()) == 0
}

// Why KIFF asks before every call of a tool whose rule says that it runs.
const (
	WhyLetsIn  = "lets_somebody_in" // each answer carries what lets whoever holds it in
	WhyUnknown = "not_known"        // KIFF doesn't know what it does
	WhyMoney   = "moves_money"
	WhyNoMoney = "no_currency" // it's about money, and says no amount, or none in a currency KIFF knows
	WhyLasting = "cant_be_undone"
	WhyReaches = "reaches_anyone" // nothing binds who it reaches, whatever its figures
	// Of a purchase, which goes by itself inside a total, and only where KIFF pays it so.
	WhyBuys    = "buys"           // the total is missing, or a figure for each doesn't go with it
	WhyPaid    = "not_paid_alone" // KIFF pays no purchase here that its owner didn't approve
	WhyRefuses = "refused_past"   // a total or a count past which it's refused: with one, each purchase asks
)

// What would let it run, by itself, inside it.
const (
	NeedsTotal = "total" // of its amount, over a time
	NeedsCount = "count" // of its calls, over a time
	// NeedsCountAlone is a count too, and the rule has a figure that keeps one from being enough: of something else, or apart
	// for each item. What's missing is that it's the only one, so nobody is asked for a count they gave.
	NeedsCountAlone = "count_alone"
	// NeedsEach is another figure for what one purchase may cost, past which it asks: the one given doesn't go with the others.
	NeedsEach = "each"
)

// leaveOff keeps the figures of r that needless says, as ones on no Card.
func (w *Written) leaveOff(r Rule, needless func(Limit) bool) {
	var off []Limit
	for _, l := range r.Limits {
		if needless(l) {
			off = append(off, l)
		}
	}
	if len(off) > 0 {
		w.OnNoCard = append(w.OnNoCard, OnNoCard{Tool: r.Tool, On: r.On, Action: r.action, Limits: off})
	}
}

// AsksAnyway is one of them: why, and what would let it run, which is no figure where Needs is empty. Whoever drafts asks the
// owner for no figure but one that Needs says.
type AsksAnyway struct {
	Tool   string   `json:"tool"`
	On     string   `json:"on,omitempty"`
	Action string   `json:"action"`
	Why    string   `json:"why"`
	Needs  []string `json:"needs"`
}

// needless says that l, past which its tool asks, says nothing more of a tool that asks each time: one for each call, and any
// where no figure lets it run. One that counts other tools too may hold them, and stays.
func (a AsksAnyway) needless(l Limit) bool {
	return l.Past == PastAsks && (l.Window == Each || len(a.Needs) == 0 && len(l.With) == 0)
}

// OpensLook is what the look at somebody else's record that r lets run is about, or "" (contract.AboutValue). Its owner opens
// it: it's no idea of whoever drafts.
func OpensLook(r Rule, tc tooloutcome.ToolClass) string {
	if r.EachCall != Runs {
		return ""
	}
	return tc.About()
}

// asksAnyway is r as one of them, or nil.
func asksAnyway(f From, r Rule) *AsksAnyway {
	if r.Purchase != nil {
		return buysAsking(f, r)
	}
	tc := classOf(f, r.action)
	if r.EachCall != Runs || sharedOf(r, tc) != Asks {
		return nil
	}
	a := AsksAnyway{Tool: r.Tool, On: r.On, Action: r.action, Needs: []string{}}
	switch {
	case tc.HandsOutEvery:
		a.Why = WhyLetsIn
	case tc.Unknown:
		a.Why = WhyUnknown
	case reachesPastAStop(r, tc):
		a.Why = WhyReaches
	case tc.Class == mandate.ClassMoney && (tc.Amount == "" || tc.AmountUnit == ""):
		a.Why = WhyNoMoney
	case tc.Class == mandate.ClassMoney:
		a.Why, a.Needs = WhyMoney, []string{NeedsTotal}
	default:
		// A tool with an amount has no figure that lets it run: a count alone leaves the amount open, and is refused, and one
		// of its amount beside it makes it ask.
		if a.Why = WhyLasting; tc.Amount == "" {
			a.Needs = []string{NeedsCount}
			if len(r.holding()) > 0 {
				a.Needs = []string{NeedsCountAlone}
			}
		}
	}
	return &a
}

// bounded says whether r's figures let its tool move money without asking, as KIFF decides it (mandate.MoneyBounded): a
// total in the amount, where KIFF knows its currency. In one it doesn't know, each payment asks, whatever its figures.
func bounded(r Rule, tc tooloutcome.ToolClass) bool {
	return tc.AmountUnit != "" && slices.ContainsFunc(r.holding(), func(l Limit) bool {
		_, sum := sumOf(l.Of)
		return sum && l.Per == "" && l.Window != Each
	})
}

// inAll is why l can't count its other tools together with r's, or "".
func inAll(f From, rules []Rule, r Rule, l Limit) string {
	if len(l.With) == 0 {
		return ""
	}
	arg, sum := sumOf(l.Of)
	switch {
	case l.Window == Each:
		return "a figure for each call is for one call, so it counts no other tool"
	case l.Per != "":
		return "a total for each item is of one tool"
	}
	for _, o := range rules {
		if o.action == r.action || !slices.Contains(l.tools, o.action) {
			continue
		}
		tc := f.Classes[o.action]
		switch {
		case o.Purchase != nil:
			return o.Tool + " buys, and what it spends is counted on its own Card"
		case sum && !strings.EqualFold(tc.Amount, arg):
			return o.Tool + " has no amount called " + arg + ", so the two can't be added up"
		case sum && (tc.AmountUnit == "" || !strings.EqualFold(tc.AmountUnit, f.Classes[r.action].AmountUnit)):
			return "KIFF doesn't know " + r.Tool + " and " + o.Tool + " to be in one currency, so the two can't be added up"
		}
	}
	return ""
}

// counted says whether r numbers its calls on every Card it makes, which is what lets one that can't be undone run
// without asking (mandate.CountedOpening). A count for each item says nothing of how many run in all, so it isn't one.
func counted(r Rule) bool {
	return len(r.holding()) > 0 && !slices.ContainsFunc(r.holding(), func(l Limit) bool { return l.Of != Count || l.Per != "" })
}

// opensFor is what a grant opens so its tool's calls aren't refused as closed. Where every call asks, the whole class:
// nothing runs by it. Where calls run, the narrowest KIFF's review gives, as a draft's openings are filled, and money
// within the Card's figures. A tool KIFF doesn't know is opened too: unopened, its calls are refused, and opened, each asks.
func opensFor(tc tooloutcome.ToolClass, asks bool) []contract.CardOpening {
	if !mandate.GatedClass(tc.Class) {
		return nil
	}
	if about := tc.About(); about != "" {
		if asks {
			return nil // unopened, it asks
		}
		return []contract.CardOpening{{Class: tc.Class, Argument: contract.ClassArgAbout, Value: about}}
	}
	within := tc.Class == mandate.ClassMoney && !asks
	if asks || tc.Unknown || len(tc.Opens) == 0 && !tc.Conditioned {
		return []contract.CardOpening{{Class: tc.Class, Within: within}}
	}
	if tc.Conditioned {
		return nil
	}
	var out []contract.CardOpening
	for _, o := range tc.Opens {
		out = append(out, contract.CardOpening{Class: tc.Class, Argument: o.Argument, Value: o.Value, Within: within})
	}
	return out
}

// newCard is a Card with no figure yet. It says how long its questions wait, whoever said it: a Card that refuses has none.
func newCard(f From, id, past string, wait time.Duration, grants []contract.CardGrant) contract.Card {
	c := contract.Card{ID: id, Subject: f.Agent, Domain: f.Domain, Grants: grants, Aggregates: []contract.CardAggregate{}, OnExceed: mandate.OnExceedOwner}
	if past == PastRefused {
		c.OnExceed = mandate.OnExceedRefuse
	} else {
		c.HoldExpiry = spelled(wait)
	}
	return c
}

// waitOf is how long a question about r waits: as it says, else unsaid.
func waitOf(r Rule, unsaid time.Duration) time.Duration {
	if d, err := time.ParseDuration(r.Wait); err == nil && d > 0 {
		return d
	}
	return unsaid
}

// spelled is d as a Card's body spells one: 24h and 90m, and not 24h0m0s.
func spelled(d time.Duration) string {
	switch {
	case d%time.Hour == 0:
		return strconv.FormatInt(int64(d/time.Hour), 10) + "h"
	case d%time.Minute == 0:
		return strconv.FormatInt(int64(d/time.Minute), 10) + "m"
	}
	return d.String()
}

// maxMost is the largest whole number every reader of JSON keeps exactly: a rule's figure is in its digest.
const maxMost = 1<<53 - 1

// aboveZero is what's said of a figure of nought or less.
const aboveZero = "a limit is above zero; for none without asking, each_call is asks"

// BackID is the id under which agent has the terms of a Card that has ended, card at revision, again: one no Card of the account ever
// had (taken), so no yes to that Card counts for this one. What its calls had counted does, inside the window (mandate.Beginning).
func BackID(agent, card string, revision int64, taken func(id string) bool) string {
	return newID(From{Agent: agent, Taken: taken}, map[string]bool{}, "back", card, strconv.FormatInt(revision, 10))
}

// newID is an id no Card of the account ever had.
func newID(f From, used map[string]bool, slot ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(append([]string{f.Agent}, slot...), "\x00")))
	for n := 1; ; n++ {
		id := fmt.Sprintf("card-%s-%d", hex.EncodeToString(sum[:8]), n)
		if !used[id] && (f.Taken == nil || !f.Taken(id)) {
			used[id] = true
			return id
		}
	}
}

// sameLimit says two limits of a tool count the same thing over the same time: only their figure or what happens past
// it may differ.
func sameLimit(a, b Limit) bool { return sameCounted(a, b) && a.Window == b.Window }

// sameCounted says two limits of a tool count the same thing, so what one Card counted answers for the other. A limit
// on each call counts nothing, so it's only ever the same as another of its kind.
func sameCounted(a, b Limit) bool {
	return a.Of == b.Of && strings.EqualFold(a.Per, b.Per) && (a.Window == Each) == (b.Window == Each)
}

func sumOf(of string) (string, bool) {
	arg, ok := strings.CutPrefix(of, "sum(")
	if !ok || !strings.HasSuffix(arg, ")") {
		return "", false
	}
	arg = strings.TrimSuffix(arg, ")")
	return arg, strings.TrimSpace(arg) != ""
}
