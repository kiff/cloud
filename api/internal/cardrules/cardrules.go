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

	action string // the account's tool it's for (resolve)
}

// Action is which of the account's tools a rule is for: KIFF's own name for it has its connection in it, and nobody agreed
// to it by that name. Said beside the rules, never in them.
type Action struct {
	Tool   string `json:"tool"`
	On     string `json:"on,omitempty"`
	Action string `json:"action"`
}

// Limit is one figure: of what, how much, over what, and what happens past it.
type Limit struct {
	Of       string `json:"of"` // count, or sum(<the tool's argument>)
	Most     int64  `json:"most"`
	Currency string `json:"currency,omitempty"`
	Window   string `json:"window"` // each, or a Card's window
	Past     string `json:"past"`
	Per      string `json:"per,omitempty"` // for each value of this argument
}

// Problem is a rule KIFF can't hold as it was agreed: which tool, which of its fields, why, and what KIFF can hold
// instead. Every one is answered at once.
type Problem struct {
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
	Tool   string // KIFF's name for it (Action.Action)
	Limit  *Limit
	// Wait is how long its questions wait.
	Wait time.Duration
	// Shared is Runs or Asks on the Card of the tools with no limit that run, or that ask each time.
	Shared string
	// Buys is what the Card that buys holds, in place of Limit.
	Buys *Buys
	// Kinds are the kinds its owner signed for its tools, by tool.
	Kinds map[string]Kind
}

// Kind is what the owner signed that a tool does (mandate.Grant.Kind), and where that came from.
type Kind struct{ Kind, From string }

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
	// Kinds are the kinds the owner signed for the agent's tools, by tool: each is written again on any Card written for it.
	Kinds map[string]Kind
	// Before is what the agent's Cards in force hold (HeldBy).
	Before []Held
	// Taken says a Card id was ever used on the account.
	Taken func(id string) bool
	// Pays says a tool pays a shop's checkout; nil: none does.
	Pays func(action string) bool
	// DeliverTo is where what it buys goes, where its owner said so on their own session. Unsaid, the Card in force keeps its own.
	DeliverTo *contract.CardAddress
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
			if r.Purchase != nil || sharedOf(r, classOf(f, r.action)) != shared {
				continue
			}
			w := waitOf(r, unsaid)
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

	for _, r := range rules {
		if r.Purchase != nil {
			// One Card buys for an agent, so its figures are on that one, and it keeps its id whatever changes on it.
			wait, to := mandate.DefaultHoldExpiry, f.DeliverTo
			if at := slices.IndexFunc(left, func(h Held) bool { return h.Buys != nil }); at >= 0 {
				wait = left[at].Wait
				if a := left[at].Buys.DeliverTo; to == nil && a != nil {
					to = &contract.CardAddress{Name: a.Name, Line1: a.Line1, Line2: a.Line2, PostalCode: a.PostalCode, City: a.City, Region: a.Region, Country: a.Country}
				}
			}
			out.Cards = append(out.Cards, buyingCard(f, r, idFor(func(h Held) bool { return h.Buys != nil }, "buys"), waitOf(r, wait), to))
			continue
		}
		if sharedOf(r, classOf(f, r.action)) == Asks {
			// Every call asks already, so a figure for each past which it asks says nothing more.
			r.Limits = slices.DeleteFunc(slices.Clone(r.Limits), func(l Limit) bool { return l.Window == Each && l.Past == PastAsks })
		}
		ids, waits := make([]string, len(r.Limits)), make([]time.Duration, len(r.Limits))
		// A limit that only changed its figure, or what happens past it, is found first; then one whose window changed.
		for _, same := range []func(a, b Limit) bool{sameLimit, sameCounted} {
			for i, l := range r.Limits {
				at := slices.IndexFunc(left, func(h Held) bool { return h.Tool == r.action && h.Limit != nil && same(*h.Limit, l) })
				if ids[i] == "" && at >= 0 {
					ids[i], waits[i] = left[at].CardID, left[at].Wait
					used[ids[i]] = true
					left = slices.Delete(left, at, at+1)
				}
			}
		}
		// A Card written before with several limits keeps them, and has one answer past them all: that of its totals, whose
		// count is the Card's. A figure for each call counts nothing, so with another answer it goes to a Card of its own.
		answers := map[string]string{}
		for i, l := range r.Limits {
			if ids[i] == "" || l.Window == Each {
				continue
			}
			if a, ok := answers[ids[i]]; ok && a != l.Past {
				problems = append(problems, Problem{Tool: r.Tool, On: r.On, Field: limitAt(i, "past"),
					Why: "this limit is on one Card with another, which has one answer past both, and on a Card of its own it would count from zero again", Can: []string{a}})
			}
			answers[ids[i]] = l.Past
		}
		for i, l := range r.Limits {
			if a, ok := answers[ids[i]]; ids[i] != "" && ok && a != l.Past {
				ids[i] = ""
			} else if ids[i] != "" && !ok {
				answers[ids[i]] = l.Past
			}
		}
		at := map[string]int{}
		for i, l := range r.Limits {
			if ids[i] == "" {
				ids[i], waits[i] = newID(f, used, r.action, l.Of, l.Per, l.Window), mandate.DefaultHoldExpiry
			}
			n, there := at[ids[i]]
			if !there {
				n = len(out.Cards)
				at[ids[i]] = n
				out.Cards = append(out.Cards, newCard(f, ids[i], l.Past, waitOf(r, waits[i]), []contract.CardGrant{grantOf(f, r, false)}))
			}
			card := &out.Cards[n]
			if l.Window == Each {
				card.Grants[0].PerActionMax = append(card.Grants[0].PerActionMax, contract.CardPerAction{Quantity: l.Of, Max: l.Most})
			} else {
				card.Aggregates = append(card.Aggregates, contract.CardAggregate{Quantity: l.Of, Limit: l.Most, Window: l.Window, Per: l.Per})
			}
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

// HeldBy reads what m holds, one for each of its limits, or says it's no Card a rule makes: one whose limits count several
// tools together, or a term no rule has (a scope, a state, an end date). KIFF's own ceiling is no limit of its owner's, and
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
			limits = append(limits, Limit{Of: p.Quantity.String(), Most: p.Max, Window: Each, Past: past})
		}
		if g.Kind != "" {
			if kinds == nil {
				kinds = map[string]Kind{}
			}
			kinds[g.Action] = Kind{Kind: g.Kind, From: g.KindFrom}
		}
	}
	caps := len(limits)
	for _, a := range m.Aggregates {
		usual := a
		usual.Measure = ""
		if len(a.Quantity.Actions) > 0 || a.EffectiveMeasure() != usual.EffectiveMeasure() {
			return nil, false
		}
		if !a.Guard() {
			limits = append(limits, Limit{Of: a.Quantity.String(), Most: a.Limit, Window: string(a.Window), Past: past, Per: a.Quantity.Per})
		}
	}
	if slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return g.Purchase != nil }) {
		h, ok := buysOf(m, len(limits)-caps)
		h.Kinds = kinds
		return []Held{h}, ok
	}
	h := Held{CardID: m.ID, Wait: m.HoldFor(), Kinds: kinds}
	switch {
	case len(limits) == 0 && past == PastAsks:
		h.Shared = Runs
		return []Held{h}, true
	case caps == 0 && len(limits) == 1 && limits[0].Most == 0 && limits[0].Of == Count && limits[0].Per == "" && past == PastAsks:
		h.Shared = Asks
		return []Held{h}, true
	case len(m.Grants) != 1 || len(limits) == 0:
		return nil, false
	}
	var out []Held
	for i, l := range limits {
		// Two of one thing over one time, or a figure of none beside another, is nothing a rule says.
		if len(limits) > 1 && l.Most == 0 || slices.ContainsFunc(limits[:i], func(o Limit) bool { return sameLimit(o, l) }) {
			return nil, false
		}
		one := h
		one.Tool, one.Limit = m.Grants[0].Action, &l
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
	return out, problems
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
			switch asks := r.Purchase != nil || sharedOf(r, tc) != "" || slices.ContainsFunc(r.Limits, func(l Limit) bool { return l.Past == PastAsks }); {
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
				say(at("most"), "a limit is above zero; for none without asking, each_call is asks", Asks)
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
			if slices.ContainsFunc(before, func(o Limit) bool { return sameLimit(o, l) && o.Past == l.Past }) {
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
	k := f.Kinds[r.action]
	return contract.CardGrant{Action: r.action, Opens: opensFor(classOf(f, r.action), asks), Kind: k.Kind, KindFrom: k.From}
}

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
// without asking (mandate.CountedOpening). A count for each item says nothing of how many run in all, so it isn't one.
func counted(r Rule) bool {
	return len(r.Limits) > 0 && !slices.ContainsFunc(r.Limits, func(l Limit) bool { return l.Of != Count || l.Per != "" })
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
