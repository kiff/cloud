package gateway

import "strings"

// MayHandOut says whether some call of the tool hands out access, so that
// call asks its owner whatever a Card counts: the tool hands out on its own
// (handsOut: its row or its pinned twin's, a spelling no twin matches, a
// draft's mark, an output schema that hands out); a hands_out_unless rule
// names it, which hands out unless a call's own select leaves the link out;
// or its app has a hands_out_when rule. A call reaches handsOutOnCall with
// whatever arguments it sends: the gateway holds only planque's browse tools
// to their input schema (schemaChecked), so a schema that lists none of a
// rule's arguments, closed or not, doesn't keep a call from sending one.
// Written to gateway.tools.class_hands_out for KIFF's served gate.
func (t Tool) MayHandOut() bool {
	if t.handsOut() {
		return true
	}
	tablesOnce.Do(loadTables)
	if tablesErr != nil || t.App == "" {
		return false
	}
	app := strings.ToLower(t.App)
	if _, ok := handsOutUnlessRules[app][t.classedName()]; ok {
		return true
	}
	return len(handsOutRules[app]) > 0
}
