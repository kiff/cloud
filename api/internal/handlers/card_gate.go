package handlers

import (
	"strings"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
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

// gateOf is a drafted grant's gate on card, against its tool's stored class
// tc, as KIFF decides its calls: the class classInto gives a call (a signed
// kind replaces the tool's class, except that one below the class of a tool
// no rule knows keeps the class, answerable by a count), then K4's opening
// (mandate.Opened), the owner ask and what may answer it
// (mandate.CardsAnswer, mandate.CountedOpening).
func gateOf(card, g map[string]any, tc tooloutcome.ToolClass) string {
	class, provedBy := tc.Class, tc.Known || tc.Unproved
	if kind := strings.TrimSpace(jsonStr(g["kind"])); kind != "" {
		switch {
		case tc.Unknown && mandate.ClassRank(kind) < mandate.ClassRank(class):
			provedBy = true
		case kind != class:
			class, provedBy = kind, true
		}
	}
	if !mandate.GatedClass(class) {
		return gateNone
	}
	if !opensJSON(g, class) {
		return gateClosed
	}
	var gate string
	switch {
	case class == mandate.ClassMoney:
		return gateAsks
	case class == mandate.ClassIrreversible && !(provedBy && countsCallsJSON(card)):
		return gateAsks
	case countsCallsJSON(card):
		gate = gateLimits
	default:
		gate = gateOpen
	}
	// A call that hands out access asks its owner whatever a count says;
	// with no word from the gateway yet, KIFF can't say it doesn't.
	switch {
	case tc.HandsOut:
		return gateAsks
	case !tc.HandsOutRead:
		return gateUnknown
	}
	return gate
}

// opensJSON says whether a drafted grant opens class for its calls (an
// opening of that class, for every call or for one argument's value: the
// calls it opens are decided as the gate says, and the opening's own line
// names the value).
func opensJSON(g map[string]any, class string) bool {
	for _, o := range jsonObjects(g["opens"]) {
		if jsonStr(o["class"]) == class {
			return true
		}
	}
	return false
}
