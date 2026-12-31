package handlers

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// A drafted grant's gate is what KIFF does with its calls on this Card, so
// each app's "What this taf may do" row draws it instead of working it out
// again from the class:
//   - none: the call isn't of a gated class (a read or a change) and no
//     count of 0 on the Card holds it, so no row says closed, asks or
//     limits for it;
//   - closed: the Card doesn't open the call's class for the tool, so KIFF
//     refuses it (category_closed), or the Card's count of 0 holds every
//     call and the Card doesn't come home, so its breach refuses each one;
//   - asks: KIFF asks the owner each call: money, a call that may hand out
//     access, an irreversible call the Card's count can't answer (no
//     count, or no review or signed kind proves what it does), or any call
//     a count of 0 on a Card that comes home holds ("Each call asks you
//     first"), a read's or a change's too;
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
	// access (tooloutcome.ToolClass.HandsOut), or reach or let in somebody by
	// an argument they send (ToolClass.Sheds), get another gate than its
	// other calls: gate is then theirs (asks, or closed where the Card
	// doesn't open their class); else "".
	why string
	// otherwise is the gate the tool's other calls get, with why; else "".
	otherwise string
	// within are the indexes of the grant's money openings whose calls run
	// within the Cards' figures while its gate asks (gate_within); else nil.
	within []int
	// limit is gate_limit with why no_owner_figures: the figure the owner
	// didn't set (gateLimitPerCall, gateLimitTotal or gateLimitBoth); else "".
	limit string
}

// gateClassOf is the class KIFF decides a grant's calls in, as classInto
// gives it: a signed kind replaces the tool's class, except that a kind below
// the class of a tool no rule knows keeps the class (answerable by a count).
// provedBy says whether a Card's count can answer the call, as the
// gateway says of its class (ToolClass.ByItself), or by the signed kind.
func gateClassOf(tc tooloutcome.ToolClass, g mandate.Grant) (class string, provedBy bool) {
	class, provedBy = tc.Class, tc.Known || tc.Unproved
	if tc.ByItself != "" { // the gateway's own answer, where it has written it: a tool can be known and its calls ask all the same
		provedBy = tc.ByItself != contract.ByItselfNever
	}
	if kind := strings.TrimSpace(g.Kind); kind != "" {
		switch {
		case saidAlone(tc, g):
			class, provedBy = kind, true
		case g.LooksByMark():
			provedBy = false // not the look its Card named any more: each call asks, whatever is counted
		case tc.Unknown && mandate.ClassRank(kind) < mandate.ClassRank(class):
			provedBy = true
		case kind != class:
			class, provedBy = kind, true
		}
	}
	return class, provedBy
}

// shownGateClass is gateClassOf on a grant as it's shown (withKindFloorsBeside).
func shownGateClass(g map[string]any) string {
	unknown, _ := g["kind_unknown"].(bool)
	tc, gr := tooloutcome.ToolClass{Class: jsonStr(g["tool_class"]), Unknown: unknown}, mandate.Grant{Kind: strings.TrimSpace(jsonStr(g["kind"]))}
	gr.SaidOf = jsonStr(g["said_of"])
	if g["said_stands"] == true {
		tc.SaidOf = gr.SaidOf
	}
	class, _ := gateClassOf(tc, gr)
	return class
}

// saidAlone says whether g signs its owner's whole word on the tool as it's stored now (mandate.Grant.SaidOf), or names it as the look
// that its app's mark says it is.
func saidAlone(tc tooloutcome.ToolClass, g mandate.Grant) bool {
	return g.SaidOf != "" && g.SaidOf == tc.SaidOf && (g.Kind == mandate.ClassWrite || g.LooksByMark())
}

// gateOf is grant g's gate on Card m, against its tool's stored class tc,
// as KIFF decides its calls: the class classInto gives a call
// (gateClassOf), then K4's opening, the owner ask and what may answer it,
// read by the same predicates the decision runs (mandate's gate.go). m is
// the Card decoded once (shownMandate); a Card that doesn't decode is served
// unknown, never a softer line.
func gateOf(m mandate.Mandate, g mandate.Grant, tc tooloutcome.ToolClass) gateView {
	return gateOfBeside(m, g, tc, nil, time.Time{})
}

// gateOfBeside is gateOf with the Cards read beside m on a call (the account's
// Cards in force, as listed): a money call is bounded as the decision bounds
// it (mandate.MoneyBounded), its cap and its total possibly on different
// Cards. A money grant that asks only because a Card covering it was signed
// before the words that a money call runs within its bounds serves gate_why
// signed_before_within: signed again under them, it would run within its
// figures. beside nil reads m alone.
func gateOfBeside(m mandate.Mandate, g mandate.Grant, tc tooloutcome.ToolClass, beside []mandate.Mandate, now time.Time) gateView {
	v := toolGate(m, g, tc, beside, now)
	// What its purchases need on the shop's pages goes under their yes (mandate.ToBuy), and the purchase's line says so, and
	// what still asks. Only where every Card read for the call holds it so.
	if v.gate == gateAsks && v.why == "" && m.FillsToBuy(g.Action) &&
		!slices.ContainsFunc(mandate.CoveringBeside(m, g, beside, now), func(b mandate.Mandate) bool { return !b.FillsToBuy(g.Action) }) {
		v.gate = gateLimits
	}
	return v
}

// toolGate is gateOfBeside by the tool's class alone.
func toolGate(m mandate.Mandate, g mandate.Grant, tc tooloutcome.ToolClass, beside []mandate.Mandate, now time.Time) gateView {
	// Signed before KIFF could tell this tool's plain calls, on this Card or one read beside it: each call is what it was then
	// (mandate's askedWhenSigned). A draft is signed by nobody yet, and has no date.
	if before := func(b mandate.Mandate) bool { return !b.SignedAt.IsZero() && b.SignedAt.Before(tc.PlainSince) }; !tc.PlainSince.IsZero() &&
		(before(m) || slices.ContainsFunc(mandate.CoveringBeside(m, g, beside, now), before)) {
		tc.Class, tc.Sheds, tc.PlainSince = mandate.ClassIrreversible, false, time.Time{}
	}
	class, provedBy := gateClassOf(tc, g)
	v := gateView{class: class, gate: baseGate(m, g, class, provedBy, tc)}
	// A look at somebody else's record asks until its own opening is signed, and runs then like any look (mandate.Opened).
	if about := tc.About(); about != "" {
		v.gate = gateAsks
		if g.OpensLook(about) {
			v.gate = gateNone
		}
	}
	pay := mandate.Amount{Arg: tc.Amount, Unit: tc.AmountUnit}
	if class == mandate.ClassMoney && (v.gate == gateAsks || v.gate == gateLimits) {
		switch {
		case g.Purchase.DecidesAlone():
			// Its purchase rule decides, and not the opening: inside its
			// figures a purchase goes by itself, and its line says when one asks.
			v.gate = gateLimits
		case mandate.MoneyBounded(m, g, pay, beside, now, false):
			v.gate = gateLimits
		case mandate.MoneyBounded(m, g, pay, beside, now, true):
			v.gate, v.why = gateAsks, gateWhySignedBeforeWithin
		default:
			v.gate = gateAsks
			// Asks because the owner set no figure that bounds it: which
			// one is missing, from the same read, for a tool that carries an
			// amount (a lookup has none to bound). Where nobody knows the
			// currency, no figure would bound it, so none is named as missing.
			if b := mandate.MoneyBoundsOf(m, g, pay, beside, now, true); tc.Amount != "" && tc.AmountUnit != "" && b.Opens {
				v.why, v.limit = gateWhyNoOwnerFigures, missingFigures(b)
			}
		}
		// The grant asks, yet the calls one of its money openings names run
		// within the Cards' figures (one value opened within, another not):
		// those openings' lines don't say each call asks.
		if v.gate == gateAsks {
			for i, o := range g.Opens {
				if o.Class == mandate.ClassMoney && mandate.MoneyOpeningBounded(m, g, o, pay, beside, now) {
					v.within = append(v.within, i)
				}
			}
		}
	}
	// A write only because the person said so asks until they give it a number,
	// on this Card or one beside it (mandate.Request.ReachUnsaid).
	if v.gate == gateNone && class == mandate.ClassWrite && mandate.ClassRank(class) < mandate.ClassRank(tc.Class) && !saidAlone(tc, g) && !m.NumberedFor(g.Action) &&
		!slices.ContainsFunc(mandate.CoveringBeside(m, g, beside, now), func(b mandate.Mandate) bool { return b.NumberedFor(g.Action) }) {
		v.gate = gateAsks
	}
	// A call that can reach somebody nothing binds asks whatever its class and whatever a Card counts, unless every Card read for it
	// lists who (mandate's reachBound): so the grant asks too, and its line never says that such a send goes ahead.
	if tc.Reaches != nil && tc.Reaches.Anyone && (v.gate == gateNone || v.gate == gateLimits || v.gate == gateOpen) &&
		slices.ContainsFunc(append(mandate.CoveringBeside(m, g, beside, now), m), func(b mandate.Mandate) bool { return !b.ListsWho(g.Action, tc.Reaches.By) }) {
		v.gate, v.within, v.why, v.limit = gateAsks, nil, "", ""
	}
	// A Card whose count of 0 holds every call of the action (StopsCallsOf,
	// in any window, or per an item the tool declares; "Each call asks you
	// first" for no item on a calendar day) stops each
	// one before it runs, whatever its class: where it comes home, KIFF holds it for the owner
	// (askEachCall), so the grant asks, a read or a change too. Where the
	// class is closed, K4 refuses before anything is counted. No opening
	// then runs within the figures: every call asks.
	zero := m.StopsCallsOf(g.Action, tc.Declares)
	if zero && m.ComesHome() && v.gate != gateClosed {
		v.gate, v.within = gateAsks, nil
	}
	// A Card in force beside it whose count of 0 stops the calls (the
	// decision reads every Card covering a call): they ask or are refused as
	// that Card says, whatever m's own figures leave.
	stopper, stoppedBeside := mandate.StoppedBeside(m, g, tc.Declares, beside, now)
	if !zero && stoppedBeside && stopper.ComesHome() && v.gate != gateClosed {
		v.gate, v.within, v.why, v.limit = gateAsks, nil, "", ""
	}
	// A call that hands out access (the gateway's handsOutOnCall) is
	// irreversible at least, whatever its tool's class, and asks its owner
	// each call whatever a count says: closed where the Card doesn't open
	// that class. Where that differs from the tool's other calls, the gate is
	// what the calls that hand out get, gate_why says so and gate_else is
	// what the others get. With no word from the gateway yet, KIFF can't say
	// which, unless both are the same.
	access := accessGate(g, class)
	if tc.About() != "" {
		access = v.gate // it hands out nothing
	}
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
	// Where the Card with that count of 0 doesn't come home, the count's
	// breach refuses every call, a hands-out one too: closed, as
	// draft_lines' lines say (shut). A Card beside it that comes home
	// doesn't lift the Card's own count of 0, and the Card's own count of 0
	// coming home doesn't lift one beside that refuses.
	if zero && !m.ComesHome() || stoppedBeside && !stopper.ComesHome() {
		v = gateView{class: v.class, gate: gateClosed}
	}
	// A count of 0 per item, on m or a Card beside it, where what the tool
	// declares wasn't read: it stops every call or none, so KIFF can't say
	// which, unless K4 refuses them first, or every Card with that count of 0
	// comes home and the calls ask either way. Never asks otherwise: a call it
	// doesn't count would run unasked. Beside a count of 0 for no item (zero),
	// the gate is already asks or closed.
	perItem := []mandate.Mandate{}
	if m.StopsPerItemOf(g.Action) {
		perItem = append(perItem, m)
	}
	for _, b := range mandate.CoveringBeside(m, g, beside, now) {
		if b.StopsPerItemOf(g.Action) {
			perItem = append(perItem, b)
		}
	}
	unsure := []mandate.Mandate{}
	if tc.Declares == nil {
		unsure = append(unsure, perItem...)
	}
	// A Card in force beside it whose count of 0 stops the calls in some
	// states but not all of these (its grant scoped to some of their
	// states): those ask or are refused as it says, and the others run as m
	// says, so KIFF can't say which, unless every such Card comes home and
	// the calls ask either way. Never none.
	for _, b := range mandate.PartlyBeside(m, g, beside, now) {
		if b.StopsCallsOf(g.Action, tc.Declares) || tc.Declares == nil && b.StopsPerItemOf(g.Action) {
			unsure = append(unsure, b)
		}
	}
	allHome := !slices.ContainsFunc(unsure, func(b mandate.Mandate) bool { return !b.ComesHome() })
	if len(unsure) > 0 && v.gate != gateClosed && !(allHome && v.gate == gateAsks && (v.otherwise == "" || v.otherwise == gateAsks)) {
		v = gateView{class: v.class, gate: gateUnknown}
	}
	// Only some calls of the tool do what its class is for: an event with a
	// guest reaches them, a file made in a shared folder is seen by everyone on
	// it. The others are a plain change, which K4 doesn't gate: they run where
	// no count of 0 stops every call. So the gate is what the first get, said
	// as the calls that would give someone access, and gate_else the others'.
	stops := zero || stoppedBeside || len(perItem) > 0 || len(unsure) > 0
	if tc.Sheds && class == tc.Class && class == mandate.ClassIrreversible && v.why == "" && !stops && (v.gate == gateAsks || v.gate == gateClosed) {
		v.why, v.otherwise = gateWhyAccess, gateNone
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
// for an opened delete nothing on the Card counts. One that the Card opened as what KIFF took its tool for when it was signed, and
// that's known better since, asks (mandate.Grant.AsksOfNewer). tc.Amount is the argument a
// money call carries its amount under (tooloutcome.ToolClass.Amount): a sum
// bounds the call only on it.
func baseGate(m mandate.Mandate, g mandate.Grant, class string, provedBy bool, tc tooloutcome.ToolClass) string {
	amount := tc.Amount
	switch {
	case !mandate.GatedClass(class):
		return gateNone
	case g.AsksOfNewer(class, tc.Was, m.SignedAt) && class == mandate.ClassMoney && (tc.Amount == "" || tc.AmountUnit == ""):
		return gateUnknown // a call whose figure KIFF reads by a reviewed row asks, and any other is refused: the tool alone doesn't say which
	case g.AsksOfNewer(class, tc.Was, m.SignedAt):
		return gateAsks
	case !g.OpensClass(class):
		return gateClosed
	case class == mandate.ClassMoney && !(g.OpensWithin() && g.CapsAmount(amount) && m.OwnerTotalFor(g.Action, amount)):
		return gateAsks
	case class == mandate.ClassMoney:
		return gateLimits
	case class == mandate.ClassIrreversible && !(provedBy && m.OwnerCountsFor(g.Action)):
		return gateAsks
	case m.CountsCallsOf(g.Action):
		return gateLimits
	}
	return gateOpen
}

// accessGate is what KIFF does with a call of the grant's tool that hands
// out access: its class is irreversible at least (the gateway's
// CallClassBy), and it asks each call where the grant opens that class.
func accessGate(g mandate.Grant, class string) string {
	if mandate.ClassRank(class) < mandate.ClassRank(mandate.ClassIrreversible) {
		class = mandate.ClassIrreversible
	}
	// Of a page's opener they're those whose address carries a value from the person's records, which ask on any Card that grants it
	// (mandate.Request.RecordLeaves).
	if !g.OpensClass(class) && !contract.OpensPages(g.Action) {
		return gateClosed
	}
	return gateAsks
}

// gateWhySignedBeforeWithin is gate_why for a money grant that asks only
// because a Card covering it was signed before the words that a money call
// runs within its bounds (Opening.Within): its figures bound the call, and
// signed again under those words, it would run within them. It changes no
// gate.
const gateWhySignedBeforeWithin = "signed_before_within"

// gateWhyNoOwnerFigures is gate_why for a money grant, on a tool that
// carries an amount, that asks because no Card covering it holds the owner's
// figures: a cap on each call's amount, an owner's total of its calls, or
// both (gate_limit names which). Set, it would run within them.
const gateWhyNoOwnerFigures = "no_owner_figures"

// The gate_limit values beside no_owner_figures.
const (
	gateLimitPerCall = "per_call"
	gateLimitTotal   = "total"
	gateLimitBoth    = "both"
)

// missingFigures is gate_limit for bounds b that miss one or both figures.
func missingFigures(b mandate.MoneyBounds) string {
	switch {
	case !b.PerCall && !b.Total:
		return gateLimitBoth
	case !b.PerCall:
		return gateLimitPerCall
	case !b.Total:
		return gateLimitTotal
	}
	return ""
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

// jsonNumber is a drafted number, 0 when it's none.
func jsonNumber(v any) float64 {
	switch v := v.(type) {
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
		class := shownGateClass(g)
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

// shownMandate is a drafted or shown Card's terms decoded once, for its
// gate: each grant (in order, as jsonObjects reads them) with its kind,
// openings and per-action limits, and the Card's totals. The served display
// keys are ignored. A quantity KIFF can't read means the Card doesn't decode
// (false), and every grant on it is served unknown.
func shownMandate(card map[string]any) (mandate.Mandate, bool) {
	var m mandate.Mandate
	for _, g := range jsonObjects(card["grants"]) {
		gr := mandate.Grant{Action: jsonStr(g["action"]), Kind: strings.TrimSpace(jsonStr(g["kind"])), KindFrom: strings.TrimSpace(jsonStr(g["kind_from"])), SaidOf: jsonStr(g["said_of"])}
		for _, o := range jsonObjects(g["opens"]) {
			gr.Opens = append(gr.Opens, mandate.Opening{Class: jsonStr(o["class"]), Argument: jsonStr(o["argument"]), Value: jsonStr(o["value"]), Within: o["within"] == true})
		}
		for _, p := range jsonObjects(g["per_action_max"]) {
			q, err := mandate.ParseQuantity(jsonStr(p["quantity"]))
			if err != nil {
				return mandate.Mandate{}, false
			}
			gr.PerAction = append(gr.PerAction, mandate.PerActionLimit{Quantity: q, Max: int64(jsonNumber(p["max"]))})
		}
		if p, ok := g["purchase"].(map[string]any); ok {
			gr.Purchase = &mandate.PurchaseRule{Mode: jsonStr(p["mode"])} // who decides its calls
		}
		m.Grants = append(m.Grants, gr)
	}
	for _, a := range jsonObjects(card["aggregates"]) {
		q, err := mandate.ParseQuantity(jsonStr(a["quantity"]))
		if err != nil {
			return mandate.Mandate{}, false
		}
		q.Per = jsonStr(a["per"])
		q.Actions = jsonStrings(a["actions"])
		m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: q, Limit: int64(jsonNumber(a["limit"])),
			Window: mandate.Window(jsonStr(a["window"])), Origin: mandate.Origin(jsonStr(a["origin"]))})
	}
	// What the Card does past its limits, as policyView reads it: owner, or
	// refuse for any other value. A draft that names none (OnExceedKeep) is a
	// new Card's default, owner; the draft view sets the policy it would be
	// issued with first, and a Card in force is read with its own
	// (withKindFloorsBeside's self).
	m.OnExceed = mandate.OnExceedOwner
	if p := jsonStr(card["on_exceed"]); p != "" && p != mandate.OnExceedKeep {
		m.OnExceed = policyView(p)
	}
	return m, true
}
