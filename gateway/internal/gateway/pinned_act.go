package gateway

import (
	"encoding/json"
	"strings"
)

// pinnedAct is a pinned operation of a broad tool (stripe_api_write pinned to
// PostInvoicesInvoiceFinalize) that does what a reviewed named tool of the
// same table does (STRIPE_FINALIZE_INVOICE): one act, so one class, whichever
// way it's connected. It takes the named tool's class and only raises, so it's
// matched however the operation is spelled (foldedOperation).
//
// UnlessFixed are the flags that make the named tool's class what it is, each
// at the value that takes the reason away: finalising is money because Stripe
// may then charge the customer by itself, and doesn't with auto_advance false.
// A connection that holds every one of them (Tool.heldFlags) is classed by
// the rules alone. A connection that leaves one out isn't: what the
// vendor does then isn't said by the call.
type pinnedAct struct {
	Tool        string          `json:"tool"`
	Operation   string          `json:"operation"`
	As          string          `json:"as"`
	UnlessFixed map[string]bool `json:"unless_fixed"`
	Why         string          `json:"why"`
}

// acts are each app's pinned acts, by tool and folded operation (twinKey).
var acts map[string]map[string]pinnedAct

// fault says what's wrong with the row, given its table's rows, its reviewed
// read operations and its twins, or "".
func (a pinnedAct) fault(rows map[string]tableTool, ops map[string]operationRow, twins map[string]pinnedTwin) string {
	switch {
	case a.Tool == "" || foldedOperation(a.Operation) == "" || a.As == "":
		return "names no tool, operation or named tool"
	case strings.TrimSpace(a.Why) == "":
		return "says no why"
	}
	for k := range ops {
		if tool, op, _ := strings.Cut(k, "\x00"); tool == a.Tool && foldedOperation(op) == foldedOperation(a.Operation) {
			return "also has a reviewed read row"
		}
	}
	if _, twin := twins[twinKey(a.Tool, a.Operation)]; twin {
		return "is also a pinned twin"
	}
	as, ok := rows[a.As]
	if !ok {
		return "names a tool that isn't a reviewed row of its table"
	}
	if as.class.rank() < ClassIrreversible.rank() {
		return "names a tool that raises nothing"
	}
	for k := range a.UnlessFixed {
		if k == "" || k != strings.TrimSpace(k) {
			return "names a flag that isn't one"
		}
	}
	return ""
}

// actClass is the reviewed class of what t's pinned operation does, unless its
// connection holds every flag that class rests on.
func actClass(t ClassedTool) (Class, bool) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil || t.App == "" || t.Name == "" || foldedOperation(t.Operation) == "" {
		return "", false
	}
	a, ok := acts[strings.ToLower(t.App)][twinKey(t.Name, t.Operation)]
	if !ok || len(a.UnlessFixed) > 0 && t.holds(a.UnlessFixed) {
		return "", false
	}
	tt, ok := tableEntry(t.App, a.As)
	return tt.class, ok
}

// holds says whether the connection holds every flag at its value.
func (t ClassedTool) holds(flags map[string]bool) bool {
	for flag, want := range flags {
		if got, ok := t.Held[flag]; !ok || got != want {
			return false
		}
	}
	return true
}

// heldFlags are the yes-or-no arguments t's connection fixes, by name, where
// that value is all the vendor can be sent for them: KIFF sends it on every
// call and refuses a call that names it (withFixed), and nothing else t takes
// names it at any depth, under any spelling. An input that takes arguments it
// doesn't name, or that can't be read, holds none.
func (t Tool) heldFlags() map[string]bool {
	fixed, err := t.fixedArgs()
	if err != nil {
		return nil
	}
	var held map[string]bool
	for name, v := range fixed {
		value, ok := v.(bool)
		if !ok || name != argName(name) {
			continue
		}
		var schema map[string]any
		if json.Unmarshal(t.InputSchema, &schema) != nil {
			return nil
		}
		if props, ok := schema["properties"].(map[string]any); ok {
			delete(props, name) // its own place: the agent isn't shown it, and can't send it
		}
		names := map[string]bool{}
		for k, x := range fixed {
			if k != name {
				names[argName(k)] = true
				keysOf(x, names)
			}
		}
		if !schemaNames(schema, names) || names["*"] || names[name] {
			continue
		}
		if held == nil {
			held = map[string]bool{}
		}
		held[name] = value
	}
	return held
}
