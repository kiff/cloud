package gateway

import (
	"slices"
	"strings"
)

// MayHandOut says whether some call of the tool hands out access, so that
// call asks its owner whatever a Card counts: the tool hands out on its own
// (handsOut: its row or its pinned twin's, a spelling no twin matches, a
// draft's mark, an output schema that hands out); a hands_out_unless rule
// names it, which hands out unless a call's own select leaves the link out;
// or its app has a hands_out_when rule (either only where the rule holds it,
// ruleHolds: never one about a link on a look whose links are left out); or it is a browser tool whose call
// can carry a value from the person's records out (mayCarryARecord). A call reaches handsOutOnCall with
// whatever arguments it sends: the gateway holds a tool to its input schema on
// a planque connection alone (schemaChecked), so a schema that lists none of a
// rule's arguments, closed or not, isn't taken to keep a call from sending one. Where
// the gateway does hold it to one, on an account known, ClassRecordFor says so.
func (t Tool) MayHandOut() bool {
	if t.handsOut() || t.mayCarryARecord() {
		return true
	}
	tablesOnce.Do(loadTables)
	app := strings.ToLower(t.raiseApp())
	if tablesErr != nil || app == "" {
		return false
	}
	if u, ok := handsOutUnlessRules[app][t.classedName()]; ok && t.ruleHolds(u.HandsOut) {
		return true
	}
	return slices.ContainsFunc(handsOutRules[app], func(r handsOutWhen) bool { return t.ruleHolds(r.HandsOut) })
}

// The values of gateway.tools.class_hands_out (HandsOutCalls).
const (
	HandsOutNone  = "none"
	HandsOutSome  = "some"
	HandsOutEvery = "every"
)

// HandsOutCalls says which of the tool's calls hand out access, for KIFF's
// served gate (gateway.tools.class_hands_out): every call where the tool
// hands out on its own (handsOut), some where only a call's arguments can
// make it (MayHandOut's rules), none otherwise. A tool whose every call
// hands out has no other calls, so KIFF serves no gate for them.
func (t Tool) HandsOutCalls() string {
	switch {
	case t.neverCarriesItsFact(), t.onlyReaches() != nil && !t.handsOut():
		// A mail whose every call goes to the addresses its person signed takes nothing that lets anybody in, and a call that sends
		// more asks for that.
		return HandsOutNone
	case t.handsOut() && t.sheds():
		return HandsOutSome
	case t.handsOut():
		return HandsOutEvery
	case t.MayHandOut():
		return HandsOutSome
	}
	return HandsOutNone
}
