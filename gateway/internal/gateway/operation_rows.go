package gateway

import (
	"encoding/json"
	"strings"
)

// operationRow is a reviewed operation of a broad tool (stripe_api_read
// pinned to GetRefunds), as its app's class table lists it: the
// method and path the vendor's own API reference gives it. It is data about
// that exact tool and operation, never a reading of their words, and the one
// place a table lowers a class: to read, for a GET, under reviewedRead's
// conditions. A tool and operation with no row are classed by the rules,
// unchanged.
type operationRow struct {
	Tool      string `json:"tool"`
	Operation string `json:"operation"`
	// Method and Path are the operation's in the vendor's API reference
	// (GET /v1/refunds).
	Method string `json:"method"`
	Path   string `json:"path"`
	// Class is what the row says the pinned tool is: read, the only one.
	Class Class `json:"class"`
	// HeldArgs are arguments that make the call more than the reviewed read
	// (Stripe's expand returns a linked object whole: a refund's charge, with
	// its receipt_url): a grant that fixes one or lets the agent set it gets no
	// lowering, and a call that sends one is classed as if there were no row.
	HeldArgs []string `json:"held_arguments"`
	Why      string   `json:"why"`
}

// fault says what's wrong with the row, or "".
func (o operationRow) fault() string {
	switch {
	case o.Tool == "" || o.Operation == "":
		return "names no tool or no operation"
	case o.Class != ClassRead:
		return "lowers to " + string(o.Class) + ": a row only says read"
	case o.Method != "GET":
		return "is " + o.Method + " in the vendor's reference: only a GET is a read"
	case !strings.HasPrefix(o.Path, "/"):
		return "has no path from the vendor's reference"
	case strings.TrimSpace(o.Why) == "":
		return "says no why"
	}
	// A tool whose name says it may write is never a read by a row, even
	// fixed to a GET (stripe_api_write).
	for _, w := range strings.Split(strings.ToLower(o.Tool), "_") {
		if w != "" && (contains(nameWriteWords, w) || hasPrefix(w+"_", writeLikeVerbs())) {
			return "is on a tool whose name may write"
		}
	}
	for _, a := range o.HeldArgs {
		if strings.TrimSpace(a) == "" || a != strings.ToLower(a) {
			return "holds an argument that isn't a lower-case name"
		}
	}
	return ""
}

func contains(ws []string, w string) bool {
	for _, x := range ws {
		if x == w {
			return true
		}
	}
	return false
}

func operationKey(tool, op string) string { return tool + "\x00" + op }

// operationEntry is the reviewed row for tool pinned to op on app, matched
// exactly: the same tool fixed to another operation, or renamed, has none.
func operationEntry(app, tool, op string) (operationRow, bool) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil || app == "" || tool == "" || op == "" {
		return operationRow{}, false
	}
	o, ok := operations[strings.ToLower(app)][operationKey(tool, op)]
	return o, ok
}

// reviewedRead says whether t's pinned operation is a read by its reviewed
// row. It holds only when all of these do:
//   - the row names t's tool and its pinned operation exactly;
//   - planque marks the tool read-only, its vendor marks it neither
//     destructive nor money, and it isn't on the control server;
//   - the grant's settable arguments are known, and none of the row's held
//     arguments (expand) is among them, nor does any object of its input take
//     arguments it doesn't name.
func reviewedRead(t ClassedTool) bool {
	if !t.ReadOnly || t.Destructive || t.Money || t.Control || t.Settable == nil || t.Settable["*"] {
		return false
	}
	o, ok := operationEntry(t.App, t.Name, t.Operation)
	if !ok {
		return false
	}
	for _, a := range o.HeldArgs {
		if t.Settable[a] {
			return false
		}
	}
	return true
}

// operationRow is t's reviewed operation row, if it has one.
func (t Tool) operationRow() (operationRow, bool) {
	return operationEntry(t.App, t.classedName(), t.pinnedOperation())
}

// settable are the arguments t's grant fixes or lets the agent set, at any
// depth, lower-cased: its fixed arguments' keys and every property its input
// schema names, with "*" when an object in it takes arguments it doesn't
// name. nil when either can't be read.
func (t Tool) settable() map[string]bool {
	fixed, err := t.fixedArgs()
	if err != nil {
		return nil
	}
	var schema any
	if len(t.InputSchema) == 0 || json.Unmarshal(t.InputSchema, &schema) != nil {
		return nil
	}
	out := map[string]bool{}
	keysOf(fixed, out)
	if !schemaNames(schema, out) {
		return nil
	}
	return out
}

// keysOf adds every key in v, at any depth, lower-cased.
func keysOf(v any, out map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			out[strings.ToLower(k)] = true
			keysOf(e, out)
		}
	case []any:
		for _, e := range x {
			keysOf(e, out)
		}
	}
}

// schemaNames adds every property a JSON schema names, at any depth, and
// "*" for an object that takes properties it doesn't name (no
// additionalProperties: false, or patternProperties). It answers false for a
// schema it can't read.
func schemaNames(v any, out map[string]bool) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return v == nil || v == true
	}
	props, hasProps := m["properties"].(map[string]any)
	if m["properties"] != nil && !hasProps {
		return false
	}
	if hasProps || m["type"] == "object" {
		if m["additionalProperties"] != false || m["patternProperties"] != nil {
			out["*"] = true
		}
	}
	for k, p := range props {
		out[strings.ToLower(k)] = true
		if !schemaNames(p, out) {
			return false
		}
	}
	for _, k := range []string{"items", "additionalProperties"} {
		if sub, ok := m[k].(map[string]any); ok && !schemaNames(sub, out) {
			return false
		}
	}
	for _, k := range []string{"anyOf", "oneOf", "allOf"} {
		if subs, ok := m[k].([]any); ok {
			for _, sub := range subs {
				if !schemaNames(sub, out) {
					return false
				}
			}
		}
	}
	return true
}

// sendsAny says whether the call's arguments name any of args, at any depth,
// with a value set.
func sendsAny(v any, args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if e != nil && contains(args, strings.ToLower(k)) {
				return true
			}
			if sendsAny(e, args) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if sendsAny(e, args) {
				return true
			}
		}
	}
	return false
}
