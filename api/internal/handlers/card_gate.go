package handlers

import (
	"encoding/json"
	"strings"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// A drafted grant's gate is what KIFF does with its calls on this Card, so
// each app's "What this taf may do" row draws it instead of working it out
// again from the class:
//   - none: the call isn't of a gated class (a read or a change), so no row
//     says closed, asks or limits for it;
//   - closed: the Card doesn't open the call's class for the tool, so KIFF
//     refuses it (category_closed);
//   - asks: KIFF asks the owner each call: money, a call that may hand out
//     access, or an irreversible call the Card's count can't answer (no
//     count, or no review or signed kind proves what it does);
//   - limits: it runs on its own within a count of all the Card's calls;
//   - open: an opened delete on a Card with no such count: it runs with no
//     limit that counts it, since a sum counts only the calls that carry
//     its parameter;
//   - unknown: it would run within limits or open, but the gateway hasn't
//     said yet whether some call of it hands out access, so KIFF can't say
//     it doesn't ask.
//
// It's for this Card alone: another Card that covers the same call can only
// make KIFF stricter (every covering Card must open and count it). A grant
// whose tool has no class stored has no gate, which the apps draw "not
// known".
const (
	gateNone    = "none"
	gateClosed  = "closed"
	gateAsks    = "asks"
	gateLimits  = "limits"
	gateOpen    = "open"
	gateUnknown = "unknown"
)

// gateView is a drafted grant's gate, and why it asks when it asks only
// because some of its calls may hand out access.
type gateView struct {
	// gate is one of the gate values above.
	gate string
	// class is the class KIFF decides the grant's calls in: the tool's, or
	// the signed kind that replaces it (gateClassOf). Not served.
	class string
	// why is "access" when the calls of the grant's tool that may hand out
	// access (tooloutcome.ToolClass.HandsOut) get another gate than its
	// other calls: gate is then theirs (asks, or closed where the Card
	// doesn't open their class); else "".
	why string
	// otherwise is the gate the tool's other calls get, with why; else "".
	otherwise string
}

// gateClassOf is the class KIFF decides a grant's calls in, as classInto
// gives it: a signed kind replaces the tool's class, except that a kind below
// the class of a tool no rule knows keeps the class (answerable by a count).
// provedBy says whether what the call does is proved: by review, as
// unproved, or by the signed kind.
func gateClassOf(tc tooloutcome.ToolClass, kind string) (class string, provedBy bool) {
	class, provedBy = tc.Class, tc.Known || tc.Unproved
	if kind = strings.TrimSpace(kind); kind != "" {
		switch {
		case tc.Unknown && mandate.ClassRank(kind) < mandate.ClassRank(class):
			provedBy = true
		case kind != class:
			class, provedBy = kind, true
		}
	}
	return class, provedBy
}

// gateOf is a drafted grant's gate on card, against its tool's stored class
// tc, as KIFF decides its calls: the class classInto gives a call
// (gateClassOf), then K4's opening (mandate.Opened), the owner ask and what
// may answer it (mandate.CardsAnswer, mandate.CountedOpening).
func gateOf(card, g map[string]any, tc tooloutcome.ToolClass) gateView {
	class, provedBy := gateClassOf(tc, jsonStr(g["kind"]))
	v := gateView{class: class, gate: baseGate(card, g, class, provedBy, tc.Amount)}
	// A call that hands out access (the gateway's handsOutOnCall) is
	// irreversible at least, whatever its tool's class, and asks its owner
	// each call whatever a count says: closed where the Card doesn't open
	// that class. Where that differs from the tool's other calls, the gate is
	// what the calls that hand out get, gate_why says so and gate_else is
	// what the others get. With no word from the gateway yet, KIFF can't say
	// which, unless both are the same.
	access := accessGate(g, class)
	switch {
	case access == v.gate:
	case tc.HandsOut && tc.HandsOutEvery:
		// Every call hands out: there are no other calls to serve a gate for.
		v.gate, v.why = access, gateWhyAccess
	case tc.HandsOut:
		v.gate, v.why, v.otherwise = access, gateWhyAccess, v.gate
	case !tc.HandsOutRead:
		v.gate = gateUnknown
	}
	return v
}

// baseGate is what KIFF does with a call of class on the Card when the call
// hands out nothing: none for a class K4 doesn't gate, closed where the
// grant doesn't open it, asks for money unless the owner opened it to run
// within the Card's bounds (Opening.Within) and the Card bounds it, and for
// an irreversible call the
// owner's count can't answer (KIFF's own ceiling never does), limits within
// a count of all its calls, open
// for an opened delete nothing on the Card counts. amount is the argument a
// money call carries its amount under (tooloutcome.ToolClass.Amount): a sum
// bounds the call only on it.
func baseGate(card, g map[string]any, class string, provedBy bool, amount string) string {
	switch {
	case !mandate.GatedClass(class):
		return gateNone
	case !opensJSON(g, class):
		return gateClosed
	case class == mandate.ClassMoney && !(opensWithinJSON(g) && perActionSumJSON(g, amount) && ownerTotalJSON(card, amount)):
		return gateAsks
	case class == mandate.ClassMoney:
		return gateLimits
	case class == mandate.ClassIrreversible && !(provedBy && ownerCountsCallsJSON(card)):
		return gateAsks
	case countsCallsJSON(card):
		return gateLimits
	}
	return gateOpen
}

// accessGate is what KIFF does with a call of the grant's tool that hands
// out access: its class is irreversible at least (the gateway's
// CallClassBy), and it asks each call where the grant opens that class.
func accessGate(g map[string]any, class string) string {
	if mandate.ClassRank(class) < mandate.ClassRank(mandate.ClassIrreversible) {
		class = mandate.ClassIrreversible
	}
	if !opensJSON(g, class) {
		return gateClosed
	}
	return gateAsks
}

// gateWhyAccess is gate_why for a grant that asks only for the calls that
// may hand out access: its other calls get gate_else.
const gateWhyAccess = "access"

// gateFromPersonRead is gate_from on a grant whose calls run within the
// Card's limits only because the person said the tool only reads: a tool no
// rule knows (Unknown), whose floor is a read and whose class is above one
// and never money, signed at kind read with kind_from person. Without that
// signed read, gateClassOf would leave its calls unproved, and each would
// ask. The apps draw "you said it only reads" from this mark, never working
// it out from the grant's fields again.
const gateFromPersonRead = "person_read"

// gateFrom is what a grant's limits gate comes from: gateFromPersonRead when
// the person's signed read is what lets its calls run within the Card's
// count, else "". A grant whose calls still ask (no count, an opening that
// doesn't cover its class, or the gateway's word on handing out not yet
// read) carries no mark, since the person's read changes nothing there. Nor
// does a grant whose limits gate is only its gate_else: the calls that may
// hand out access still ask (gate_why access), and a mark on the row would
// say the whole tool runs on the person's read.
// The limits gate is what keeps the rest of "may be said to only read" out:
// a signed read on a tool KIFF knows, or whose class is a read, is decided
// as a read (no gate), and on a money tool it still asks (gateClassOf,
// baseGate), so only an unknown tool's read reaches limits. The floor is
// checked here because a write floor's tool would reach limits too, though
// KIFF refuses to issue that kind (kindBelowFloor).
func gateFrom(g map[string]any, tc tooloutcome.ToolClass, v gateView) string {
	signedRead := strings.TrimSpace(jsonStr(g["kind"])) == mandate.ClassRead &&
		strings.TrimSpace(jsonStr(g["kind_from"])) == "person"
	if tc.KindFloor() == mandate.ClassRead && signedRead && v.gate == gateLimits {
		return gateFromPersonRead
	}
	return ""
}

// opensJSON says whether a drafted grant opens class for its calls (an
// opening of that class, for every call or for one argument's value: the
// calls it opens are decided as the gate says, and the opening's own line
// names the value).
// opensWithinJSON says whether g opens money with within: signed under the
// words that a money call runs within the Card's bounds.
func opensWithinJSON(g map[string]any) bool {
	for _, o := range jsonObjects(g["opens"]) {
		if jsonStr(o["class"]) == mandate.ClassMoney && o["within"] == true {
			return true
		}
	}
	return false
}

// perActionSumJSON says whether g caps, on each call, the amount the call
// carries under amount.
func perActionSumJSON(g map[string]any, amount string) bool {
	for _, p := range jsonObjects(g["per_action_max"]) {
		if sumsAmountJSON(p, amount) {
			return true
		}
	}
	return false
}

// sumsAmountJSON says whether a drafted limit's quantity is a sum of amount,
// the argument the call carries its amount under: "sum(amount)", or "sum"
// with parameter amount. None when amount is "", so a tool whose amount
// argument isn't stored is never bounded by a sum.
func sumsAmountJSON(q map[string]any, amount string) bool {
	if amount == "" {
		return false
	}
	quantity := strings.TrimSpace(jsonStr(q["quantity"]))
	if strings.EqualFold(quantity, "sum") {
		return strings.EqualFold(strings.TrimSpace(jsonStr(q["parameter"])), amount)
	}
	parsed, err := mandate.ParseQuantity(quantity)
	return err == nil && parsed.Kind == mandate.KindSum && strings.EqualFold(parsed.Parameter, amount)
}

// ownerTotalJSON says whether the Card holds a total of the owner's above 0
// over all its calls: a sum of the call's amount, or a count of all calls
// (count × the per-action amount bounds the day), never KIFF's own
// ceiling. With a per-action cap on the same Card or on another the taf
// holds for the call (mandate.BoundedMoney reads them together), the
// money call runs within both. The gate is served per Card and fails closed:
// it says limits only where this Card holds both bounds itself.
func ownerTotalJSON(card map[string]any, amount string) bool {
	for _, a := range jsonObjects(card["aggregates"]) {
		if jsonStr(a["origin"]) == string(mandate.OriginGuard) || jsonStr(a["per"]) != "" {
			continue
		}
		if countsAllCallsJSON(a) || (sumsAmountJSON(a, amount) && jsonLimit(a) > 0) {
			return true
		}
	}
	return false
}

// jsonLimit is a drafted aggregate's limit, 0 when it has none.
func jsonLimit(a map[string]any) float64 {
	switch v := a["limit"].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	case json.Number:
		f, _ := v.Float64()
		return f
	}
	return 0
}

func opensJSON(g map[string]any, class string) bool {
	for _, o := range jsonObjects(g["opens"]) {
		if jsonStr(o["class"]) == class {
			return true
		}
	}
	return false
}

// withGateWhen puts gate_when on each drafted grant whose gate comes from
// openings scoped to one argument's values ("only when livemode is false"),
// in w's language and in the words the Card's own opening line ends with
// (cardwords' scope words: OnlyWhen, OnlyOneOf, OnlyTo), so a row says when
// its gate holds and never reads as a whole opening. A grant opened for
// every call, one closed or ungated, and one whose openings name more than
// one argument carry none. An app never builds these words.
func withGateWhen(card map[string]any, w *words.Words) {
	for _, g := range jsonObjects(card["grants"]) {
		delete(g, "gate_when")
		switch jsonStr(g["gate"]) {
		case gateAsks, gateLimits, gateOpen, gateUnknown:
		default:
			continue
		}
		// The class the gate was decided in, from what withKindFloors put
		// on the grant: its tool's class, and whether no rule knows the tool.
		unknown, _ := g["kind_unknown"].(bool)
		class, _ := gateClassOf(tooloutcome.ToolClass{Class: jsonStr(g["tool_class"]), Unknown: unknown}, jsonStr(g["kind"]))
		if class == "" {
			continue
		}
		// An access gate is decided in irreversible at least (accessGate):
		// its openings are read in that class, not the tool's own.
		if jsonStr(g["gate_why"]) == gateWhyAccess && mandate.ClassRank(class) < mandate.ClassRank(mandate.ClassIrreversible) {
			class = mandate.ClassIrreversible
		}
		arg, values, scoped := "", []string{}, true
		for _, o := range jsonObjects(g["opens"]) {
			if jsonStr(o["class"]) != class {
				continue
			}
			a := jsonStr(o["argument"])
			if a == "" || (arg != "" && a != arg) {
				scoped = false
				break
			}
			arg = a
			values = append(values, jsonStr(o["value"]))
		}
		if !scoped || arg == "" {
			continue
		}
		if when, err := cardwords.ScopeWords(arg, values, w); err == nil {
			g["gate_when"] = when
		}
	}
}
