package gateway

import (
	"encoding/json"
	"strings"
)

// MayHandOut says whether some call of the tool hands out access, so that
// call asks its owner whatever a Card counts: the tool hands out on its own
// (handsOut: its row or its pinned twin's, a spelling no twin matches, a
// draft's mark, an output schema that hands out); a hands_out_unless rule
// names it, which hands out unless a call's own select leaves the link out;
// or a hands_out_when rule of its app is over an argument it may take. An
// input schema that doesn't close its properties (additionalProperties
// false) may take any argument, so every such rule may apply: unknown is
// closed. Written to gateway.tools.class_hands_out for KIFF's served gate,
// which reads an opened tool that may hand out as asking.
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
	rules := handsOutRules[app]
	if len(rules) == 0 {
		return false
	}
	takes, closed := schemaArguments(t.InputSchema)
	if !closed {
		return true
	}
	for _, r := range rules {
		for _, a := range r.Arguments {
			if takes[a] {
				return true
			}
		}
	}
	return false
}

// schemaArguments is the lowercased names of the properties an input schema
// lists, and whether it closes them (additionalProperties false, no
// patternProperties): only then is no other argument taken. A schema that
// can't be read closes nothing.
func schemaArguments(raw json.RawMessage) (map[string]bool, bool) {
	var s map[string]any
	if err := json.Unmarshal(raw, &s); err != nil || s == nil {
		return nil, false
	}
	props, _ := s["properties"].(map[string]any)
	out := make(map[string]bool, len(props))
	for k := range props {
		out[strings.ToLower(k)] = true
	}
	return out, s["additionalProperties"] == false && s["patternProperties"] == nil
}
