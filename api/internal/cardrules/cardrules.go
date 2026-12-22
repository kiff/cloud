// Package cardrules writes an agent's Cards from the rules its owner agreed: one rule for each tool, in the owner's own
// figures. What a Card needs beyond them (the openings, which tools share one) is KIFF's, and is written here alone.
//
// Each limit is a Card of its own, under an id it keeps for as long as the agent has it. A limit then changes without
// touching another, and what was already counted stays counted: usage is kept by the Card's id and what it counts, so
// the same limit under a new id would start again from zero.
package cardrules

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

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

// Rule is what the owner agreed for one tool. A field they gave no answer for isn't there.
type Rule struct {
	Tool     string  `json:"tool"`
	EachCall string  `json:"each_call"`
	Limits   []Limit `json:"limits,omitempty"`
	// Suggested says the tool was the assistant's idea: said on the line, never enforced.
	Suggested bool `json:"suggested,omitempty"`
}

// Limit is one figure: of what, how much, over what, and what happens past it.
type Limit struct {
	Of       string `json:"of"` // count, or sum(<the tool's argument>)
	Most     int64  `json:"most"`
	Currency string `json:"currency,omitempty"`
	Window   string `json:"window"` // each, or a Card's window
	Past     string `json:"past"`
	Per      string `json:"per,omitempty"` // for each value of this argument
	// Suggested says the figure was the assistant's idea: said on the line, never enforced.
	Suggested bool `json:"suggested,omitempty"`
}

// Problem is a rule KIFF can't hold as it was agreed: which tool, which of its fields, why, and what KIFF can hold
// instead. Every one is answered at once.
type Problem struct {
	Tool  string   `json:"tool"`
	Field string   `json:"field"`
	Why   string   `json:"why"`
	Can   []string `json:"can,omitempty"`
}

// Held is what a Card in force holds, read from the Card itself (HeldBy): the one limit of its one tool, or tools with
// none (Shared). Nothing else is kept of the rules it came from, so nothing can say otherwise than the Card signed.
type Held struct {
	CardID string
	Tool   string
	Limit  *Limit
	// Shared is Runs or Asks on the Card of the tools with no limit that run, or that ask each time.
	Shared string
}

// Written is what the rules make: the Cards, and the Cards of before that no rule needs now.
type Written struct {
	Cards []contract.Card
	Ends  []string
}

// From is who the Cards are for and what KIFF knows when it writes them.
type From struct {
	Agent  string
	Domain string
	// Classes are the account's tools as KIFF classes them.
	Classes map[string]tooloutcome.ToolClass
	// Before is what each of the agent's Cards in force holds (HeldBy).
	Before []Held
	// Taken says a Card id was ever used on the account.
	Taken func(id string) bool
}

// Write makes the Cards rules ask for, or says every rule KIFF can't hold. The same rules over the same Cards always
// make the same Cards, so what a preview showed is what a submit stores.
func Write(f From, rules []Rule) (Written, []Problem) {
	var out Written
	problems := check(f, rules)
	if len(problems) > 0 {
		return out, problems
	}
	rules = slices.Clone(rules)
	slices.SortStableFunc(rules, func(a, b Rule) int { return strings.Compare(a.Tool, b.Tool) })
	left := slices.Clone(f.Before)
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

	// The tools with no limit share a Card: those that run, and those that ask each time.
	for _, shared := range []string{Runs, Asks} {
		var grants []contract.CardGrant
		for _, r := range rules {
			if sharedOf(r, classOf(f, r.Tool)) == shared {
				grants = append(grants, contract.CardGrant{Action: r.Tool, Opens: opensFor(classOf(f, r.Tool), shared == Asks)})
			}
		}
		if len(grants) == 0 {
			continue
		}
		card := newCard(f, idFor(func(h Held) bool { return h.Shared == shared }, shared), PastAsks, grants)
		if shared == Asks {
			// A count of none is how a Card says that each call asks.
			card.Aggregates = []contract.CardAggregate{{Quantity: Count, Limit: 0, Window: string(mandate.WindowCalendarDay)}}
		}
		out.Cards = append(out.Cards, card)
	}

	for _, r := range rules {
		if sharedOf(r, classOf(f, r.Tool)) == Asks {
			// Every call asks already, so a figure for each past which it asks says nothing more.
			r.Limits = slices.DeleteFunc(slices.Clone(r.Limits), func(l Limit) bool { return l.Window == Each && l.Past == PastAsks })
		}
		ids := make([]string, len(r.Limits))
		// A limit that only changed its figure, or what happens past it, is found first; then one whose window changed.
		for _, same := range []func(a, b Limit) bool{sameLimit, sameCounted} {
			for i, l := range r.Limits {
				at := slices.IndexFunc(left, func(h Held) bool { return h.Tool == r.Tool && h.Limit != nil && same(*h.Limit, l) })
				if ids[i] == "" && at >= 0 {
					ids[i] = left[at].CardID
					used[ids[i]] = true
					left = slices.Delete(left, at, at+1)
				}
			}
		}
		for i, l := range r.Limits {
			if ids[i] == "" {
				ids[i] = newID(f, used, r.Tool, l.Of, l.Per, l.Window)
			}
			grant := contract.CardGrant{Action: r.Tool, Opens: opensFor(classOf(f, r.Tool), false)}
			card := newCard(f, ids[i], l.Past, nil)
			if l.Window == Each {
				grant.PerActionMax = []contract.CardPerAction{{Quantity: l.Of, Max: l.Most}}
			} else {
				card.Aggregates = []contract.CardAggregate{{Quantity: l.Of, Limit: l.Most, Window: l.Window, Per: l.Per}}
			}
			card.Grants = []contract.CardGrant{grant}
			out.Cards = append(out.Cards, card)
		}
	}
	for _, h := range left {
		out.Ends = append(out.Ends, h.CardID)
	}
	return out, nil
}

// HeldBy reads what m holds, or says it's no Card a rule makes: one with several limits, a purchase, or a term no rule
// has (a scope, a state, a kind its owner signed). KIFF's own ceiling is no limit of its owner's.
func HeldBy(m mandate.Mandate) (Held, bool) {
	var totals []mandate.Aggregate
	for _, a := range m.Aggregates {
		if !a.Guard() {
			totals = append(totals, a)
		}
	}
	caps := 0
	for _, g := range m.Grants {
		if g.Purchase != nil || len(g.EntityStates) > 0 || g.Resources != nil || len(g.NextSteps) > 0 || g.Kind != "" {
			return Held{}, false
		}
		caps += len(g.PerAction)
	}
	h := Held{CardID: m.ID}
	past := PastAsks
	if m.OnExceed == mandate.OnExceedRefuse {
		past = PastRefused
	}
	switch {
	case caps == 0 && len(totals) == 0 && past == PastAsks:
		h.Shared = Runs
	case caps == 0 && len(totals) == 1 && totals[0].Limit == 0 && totals[0].Quantity.Key() == Count && past == PastAsks:
		h.Shared = Asks
	case len(m.Grants) != 1 || caps+len(totals) != 1:
		return Held{}, false
	case caps == 1:
		c := m.Grants[0].PerAction[0]
		h.Tool, h.Limit = m.Grants[0].Action, &Limit{Of: c.Quantity.String(), Most: c.Max, Window: Each, Past: past}
	default:
		t := totals[0]
		h.Tool, h.Limit = m.Grants[0].Action, &Limit{Of: t.Quantity.String(), Most: t.Limit, Window: string(t.Window), Past: past, Per: t.Quantity.Per}
	}
	return h, true
}

// check is every rule KIFF can't hold as it was agreed.
func check(f From, rules []Rule) []Problem {
	var out []Problem
	seen := map[string]bool{}
	for _, r := range rules {
		say := func(field, why string, can ...string) {
			out = append(out, Problem{Tool: r.Tool, Field: field, Why: why, Can: can})
		}
		tc, known := f.Classes[r.Tool]
		if strings.TrimSpace(r.Tool) == "" || !known {
			say("tool", "KIFF has no such tool on this account; connect its app first")
			continue
		}
		if seen[r.Tool] {
			say("tool", "a tool has one rule")
			continue
		}
		seen[r.Tool] = true
		if r.EachCall != Runs && r.EachCall != Asks {
			say("each_call", "each_call is runs or asks", Runs, Asks)
			continue
		}
		var before []Limit
		for i, l := range r.Limits {
			at := func(field string) string { return "limits[" + strconv.Itoa(i) + "]." + field }
			arg, sum := sumOf(l.Of)
			switch {
			case l.Of != Count && !sum:
				say(at("of"), "a limit is of count, or of sum(<an argument of the tool>)", Count)
			case sum && tc.Amount != "" && !strings.EqualFold(arg, tc.Amount):
				say(at("of"), "the tool's amount is "+tc.Amount, "sum("+tc.Amount+")")
			case sum && tc.AmountUnit != "" && !strings.EqualFold(l.Currency, tc.AmountUnit):
				say(at("currency"), "the tool's amount is in "+tc.AmountUnit, tc.AmountUnit)
			}
			if l.Most <= 0 {
				say(at("most"), "a limit is above zero; for none without asking, each_call is asks", Asks)
			}
			if l.Past != PastAsks && l.Past != PastRefused {
				say(at("past"), "past a limit a call asks or is refused", PastAsks, PastRefused)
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
			if slices.ContainsFunc(before, func(o Limit) bool { return sameLimit(o, l) && o.Past == l.Past }) {
				say(at("window"), "two limits count the same thing over the same time")
			}
			before = append(before, l)
		}
	}
	return out
}

// windows are the times a Card's total can run over.
var windows = []string{string(mandate.WindowRollingHour), string(mandate.WindowCalendarDay), string(mandate.WindowRollingDay),
	string(mandate.WindowRollingWeek), string(mandate.WindowLifetime)}

func classOf(f From, tool string) tooloutcome.ToolClass { return f.Classes[tool] }

// sharedOf is which shared Card r's tool is on: Asks for one KIFF asks about each time, whatever its limits, Runs for one
// that runs with no limit, "" for one its limits alone hold. A tool KIFF asks about needs a Card that asks: on Cards
// that refuse alone, the question would come back to its agent as a refusal.
func sharedOf(r Rule, tc tooloutcome.ToolClass) string {
	switch {
	case r.EachCall == Asks, tc.Unknown, tc.Class == mandate.ClassMoney && !bounded(r, tc),
		(tc.Class == mandate.ClassIrreversible || tc.Class == mandate.ClassDelete) && !counted(r):
		return Asks
	case len(r.Limits) > 0:
		return ""
	}
	return Runs
}

// bounded says whether r's figures let its tool move money without asking, as KIFF decides it (mandate.MoneyBounded): a
// total in the amount, and a bound on each payment, which that total is by itself where KIFF knows the currency.
func bounded(r Rule, tc tooloutcome.ToolClass) bool {
	total, each := false, false
	for _, l := range r.Limits {
		if _, sum := sumOf(l.Of); sum && l.Per == "" {
			total, each = total || l.Window != Each, each || l.Window == Each
		}
	}
	return total && (each || tc.AmountUnit != "")
}

// counted says whether r numbers its calls on every Card it makes, which is what lets one that can't be undone run
// without asking (mandate.CountedOpening).
func counted(r Rule) bool {
	return len(r.Limits) > 0 && !slices.ContainsFunc(r.Limits, func(l Limit) bool { return l.Of != Count })
}

// opensFor is what a grant opens so its tool's calls aren't refused as closed. Where every call asks, the whole class:
// nothing runs by it. Where calls run, the narrowest KIFF's review gives, as a draft's openings are filled, and money
// within the Card's figures. A tool KIFF doesn't know is opened too: unopened, its calls are refused, and opened, each asks.
func opensFor(tc tooloutcome.ToolClass, asks bool) []contract.CardOpening {
	if !mandate.GatedClass(tc.Class) {
		return nil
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

func newCard(f From, id, past string, grants []contract.CardGrant) contract.Card {
	exceed := mandate.OnExceedOwner
	if past == PastRefused {
		exceed = mandate.OnExceedRefuse
	}
	return contract.Card{ID: id, Subject: f.Agent, Domain: f.Domain, Grants: grants, Aggregates: []contract.CardAggregate{}, OnExceed: exceed}
}

// newID is an id no Card of the account ever had: a limit taken away and agreed again later counts from then.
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
