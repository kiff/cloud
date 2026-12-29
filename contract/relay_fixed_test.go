package contract

import (
	"encoding/json"
	"strconv"
	"strings"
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
	// A yes or no is one, where the schema lists it as that and nothing else.
	yesNo := json.RawMessage(`{"type":"object","properties":{"room":{"type":"boolean"},"maybe":{"type":["boolean","null"]},"either":{"type":["boolean","integer"]},"text":{"type":["string","boolean"]},"on":{"type":"boolean","const":true}}}`)
	if got, msg := CheckRelayFixed(json.RawMessage(`{"room":false,"maybe":true,"text":"no"}`), yesNo); msg != "" || string(got) != `{"maybe":true,"room":false,"text":"no"}` {
		t.Errorf("a yes or no: %s %q", got, msg)
	}
	for _, raw := range []string{`{"room":"false"}`, `{"room":0}`, `{"room":null}`, `{"room":[false]}`, `{"either":false}`, `{"text":false}`, `{"on":false}`} {
		if got, msg := CheckRelayFixed(json.RawMessage(raw), yesNo); msg == "" {
			t.Errorf("%s accepted: %s", raw, got)
		}
	}
	// The operation id is never fixed, even when the tool's schema lists it
	// as a string (above, the schema doesn't, so another rule refuses it).
	withOp := json.RawMessage(`{"type":"object","properties":{"kiff_operation_id":{"type":"string"},"b":{"type":"string"}}}`)
	if got, msg := CheckRelayFixed(json.RawMessage(`{"kiff_operation_id":"x"}`), withOp); msg == "" {
		t.Errorf("the operation id was fixed: %s", got)
	}
	// Reserved paths count by their top-level argument.
	if _, msg := CheckRelayFixed(json.RawMessage(`{"b":"x"}`), schema, "b.amount"); msg == "" {
		t.Error("an argument a governed path is nested in was fixed")
	}
	// At most MaxFixedArgs arguments, in at most MaxFixedArgsBytes.
	props, many := map[string]any{}, map[string]string{}
	for i := 0; i <= MaxFixedArgs; i++ {
		k := "p" + strconv.Itoa(i)
		props[k] = map[string]string{"type": "string"}
		many[k] = "v"
	}
	wide, _ := json.Marshal(map[string]any{"type": "object", "properties": props})
	tooMany, _ := json.Marshal(many)
	if _, msg := CheckRelayFixed(tooMany, wide); !strings.Contains(msg, "at most") {
		t.Errorf("%d arguments: %q", len(many), msg)
	}
	delete(many, "p0")
	if _, msg := CheckRelayFixed(mustJSON(many), wide); msg != "" {
		t.Errorf("%d arguments refused: %q", len(many), msg)
	}
	long := mustJSON(map[string]string{"b": strings.Repeat("x", MaxFixedArgsBytes)})
	if _, msg := CheckRelayFixed(long, schema); msg != "fixed_arguments is too long" {
		t.Errorf("%d bytes: %q", len(long), msg)
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
