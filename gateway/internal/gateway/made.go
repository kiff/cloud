package gateway

import (
	"bytes"
	"encoding/json"

	"github.com/kiff/cloud/contract"
)

// madeUnder is where an app's answer carries the record a call made, where it isn't at the answer's top.
var madeUnder = []string{"response_data", "data", "result"}

// made is the id of the record that a call of class made, as its answer names it, or "" where that can't be said: a look and a
// delete make none; an answer that names two, or none, says nothing; and an id that the call was sent with, or that its connection
// fixes, is of a record it changed. A later call's card says what a record it names was made with (contract.MadeRecord).
func (t Tool) made(class string, args, answer json.RawMessage) string {
	if class == "" || changesNothing(class) || class == string(ClassDelete) {
		return ""
	}
	id := ""
	for _, doc := range resultDocs(answer) {
		m, ok := doc.(map[string]any)
		if !ok {
			continue
		}
		at := []any{m["id"]}
		if m["id"] == nil {
			at = nil
			for _, k := range madeUnder {
				if in, ok := m[k].(map[string]any); ok && in["id"] != nil {
					at = append(at, in["id"])
				}
			}
		}
		for _, v := range at {
			one := contract.MadeID(v)
			if one == "" || id != "" && one != id {
				return ""
			}
			id = one
		}
	}
	if id == "" || names(args, id) || names(t.FixedArgs, id) {
		return ""
	}
	for _, p := range t.VendorPins {
		if b, err := json.Marshal(p.Value); err != nil || names(b, id) {
			return ""
		}
	}
	return id
}

// names says whether raw holds id as a value anywhere in it, and that it does where raw can't be read.
func names(raw json.RawMessage, id string) bool {
	if len(raw) == 0 {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return true
	}
	var in func(any) bool
	in = func(v any) bool {
		switch x := v.(type) {
		case map[string]any:
			for _, e := range x {
				if in(e) {
					return true
				}
			}
		case []any:
			for _, e := range x {
				if in(e) {
					return true
				}
			}
		default:
			return contract.MadeID(v) == id
		}
		return false
	}
	return in(v)
}
