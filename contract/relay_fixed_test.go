package contract

import (
	"encoding/json"
	"testing"
)

// A relay's fixed arguments come back in one form, keys sorted, so the same
// arguments compare equal however they were sent; none is nil.
func TestCheckRelayFixedCanonicalForm(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"b":{"type":"string"},"a":{"type":["string","null"]},"n":{"type":"integer"},"idem":{"type":"string"}}}`)
	for _, raw := range []string{``, `null`, `{}`, ` {} `} {
		if got, msg := CheckRelayFixed(json.RawMessage(raw), schema, "idem"); got != nil || msg != "" {
			t.Errorf("%q: %s %q", raw, got, msg)
		}
	}
	got, msg := CheckRelayFixed(json.RawMessage(`{"b":"2","a":"1"}`), schema, "idem")
	if msg != "" || string(got) != `{"a":"1","b":"2"}` {
		t.Fatalf("%s %q", got, msg)
	}
	for _, raw := range []string{`{"n":"1"}`, `{"idem":"k"}`, `{"kiff_operation_id":"x"}`, `{"c":"1"}`, `{"a":1}`, `{"a":null}`, `"a"`, `[]`} {
		if got, msg := CheckRelayFixed(json.RawMessage(raw), schema, "idem"); msg == "" {
			t.Errorf("%s accepted: %s", raw, got)
		}
	}
	// Reserved paths count by their top-level argument.
	if _, msg := CheckRelayFixed(json.RawMessage(`{"b":"x"}`), schema, "b.amount"); msg == "" {
		t.Error("an argument a governed path is nested in was fixed")
	}
}
