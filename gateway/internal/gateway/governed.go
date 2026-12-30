package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/kiff/cloud/contract"
)

// A generic vendor tool takes the operation as an argument and the amount
// inside a nested object: Stripe's stripe_api_write takes
// stripe_api_operation_id and parameters.amount. A connection can
// pin the operation with fixed arguments and read the amount and resource
// at a path, so one operation of such a tool is its own governed tool.

// MaxPathSegments bounds how deep a governed argument can sit.
const MaxPathSegments = contract.MaxPathSegments

// MaxFixedArgs bounds how many arguments a connection can fix.
const MaxFixedArgs = contract.MaxFixedArgs

// PathSegments splits a dotted argument path ("parameters.amount") and
// reports whether every segment is a valid argument name.
func PathSegments(path string) ([]string, bool) { return contract.PathSegments(path) }

// lookupPath reads the value at a dotted path in the call's arguments.
func lookupPath(args map[string]any, path string) (any, bool) {
	segs, ok := PathSegments(path)
	if !ok {
		return nil, false
	}
	var cur any = args
	for _, s := range segs {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[s]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// amountPath and resourcePath are where the call carries the governed
// arguments: the path when the connection names one, else the argument.
func (t Tool) amountPath() string {
	if t.AmountPath != "" {
		return t.AmountPath
	}
	return t.AmountArg
}

func (t Tool) resourcePath() string {
	if t.ResourcePath != "" {
		return t.ResourcePath
	}
	return t.ResourceArg
}

// fixedArgs decodes the connection's fixed arguments, with the reviewed
// table's for its tool on top (send_client_invoice's by_einvoice false). A
// connection that fixes one of the table's to another value fails closed.
// Numbers stay json.Number, as in the agent's arguments.
func (t Tool) fixedArgs() (map[string]any, error) {
	var m map[string]any
	if len(t.FixedArgs) != 0 && string(t.FixedArgs) != "null" {
		dec := json.NewDecoder(strings.NewReader(string(t.FixedArgs)))
		dec.UseNumber()
		if err := dec.Decode(&m); err != nil {
			return nil, errors.New("the tool's fixed arguments are not a JSON object")
		}
	}
	for k, v := range tableFixed(t.App, t.rowName()) {
		if m == nil {
			m = map[string]any{}
		}
		if cur, ok := m[k]; ok && fmt.Sprint(cur) != fmt.Sprint(v) {
			return nil, errors.New("the tool's fixed argument " + k + " differs from KIFF's reviewed table")
		}
		m[k] = v
	}
	return m, nil
}

// withFixed refuses a call that sets an argument the connection fixes,
// then adds the fixed arguments. The result is what is decided, recorded
// and forwarded, so the permit binds the fixed arguments too.
func (t Tool) withFixed(args map[string]any) (map[string]any, error) {
	fixed, err := t.fixedArgs()
	if err != nil {
		return nil, err
	}
	if at := t.setsPinned(args); at != "" {
		return nil, invalid(at + " is fixed by this tool's connection; leave it out")
	}
	table := tableFixed(t.App, t.rowName())
	// A fixed argument sent by another spelling (LiveMode, livemode[],
	// Stripe_Api_Operation_Id) is refused as the argument itself would be: a
	// vendor that reads it either way must never get a second value beside
	// KIFF's.
	for _, a := range sortedKeys(args) {
		for _, k := range sortedKeys(fixed) {
			if a != k && argName(a) == argName(k) {
				return nil, invalid(a + " is " + k + ", which KIFF sets for this tool; leave it out")
			}
		}
	}
	// A tool KIFF fixes arguments for takes only the arguments its schema
	// names, by their exact key: an allowlist, so no spelling of a fixed
	// argument (encoded, cut, with a character no one sees) is left to guess
	// at, whatever the vendor's server makes of it.
	if len(fixed) > 0 {
		names := t.schemaKeys()
		for _, a := range sortedKeys(args) {
			if _, isFixed := fixed[a]; !isFixed && !names[a] {
				return nil, invalid(strconv.Quote(a) + " isn't an argument of this tool; send only the arguments it lists")
			}
		}
	}
	for _, k := range sortedKeys(fixed) {
		v, set := args[k]
		if !set {
			continue
		}
		// A reviewed table's fixed argument takes the agent's own value when it
		// is that value (by_einvoice false), or null for a false one: the call
		// can't change what's sent. A connection's stays as strict as before.
		if tv, isTable := table[k]; isTable && (fmt.Sprint(v) == fmt.Sprint(tv) || (v == nil && tv == false)) {
			continue
		}
		return nil, invalid(k + " is set by KIFF for this tool; leave it out")
	}
	for k, v := range fixed {
		args[k] = v
	}
	return args, nil
}

// schemaKeys are the top-level arguments a call to t may send, by their
// exact keys: those its input schema names (none for a schema that doesn't
// parse or names none), and the request id KIFF listed for a refund case,
// which it keeps and never forwards (forwardArgs).
func (t Tool) schemaKeys() map[string]bool {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	out := map[string]bool{}
	if t.Case != nil {
		out[RequestArg] = true
	}
	if json.Unmarshal(t.InputSchema, &schema) != nil {
		return out
	}
	for k := range schema.Properties {
		out[k] = true
	}
	return out
}

// fixedNote tells the agent which arguments KIFF sends for it.
func (t Tool) fixedNote() string {
	fixed, err := t.fixedArgs()
	if err != nil || len(fixed) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fixed))
	for _, k := range sortedKeys(fixed) {
		v, _ := json.Marshal(fixed[k])
		parts = append(parts, fmt.Sprintf("%s = %s", k, v))
	}
	return "KIFF always sends " + strings.Join(parts, ", ") + " for this tool; don't pass them."
}

// dropArg removes an argument from a tool's input schema: from its
// properties and from required.
func dropArg(schema map[string]any, props map[string]any, name string) {
	delete(props, name)
	if req, ok := schema["required"].([]any); ok {
		kept := req[:0]
		for _, r := range req {
			if r != name {
				kept = append(kept, r)
			}
		}
		schema["required"] = kept
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
