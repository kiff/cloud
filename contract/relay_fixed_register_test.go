package contract

import (
	"encoding/json"
	"math/rand"
	"testing"
)

// A relay's fixed arguments, given in place (CheckRelayFixed), are never
// wider than what the same tool could have fixed at registration
// (checkFixed): over generated schemas, governed arguments and fixed
// arguments, anything the relay accepts, registration accepts, with the same
// names and the same values. The relay is narrower on purpose: string
// arguments with string values and yes-or-no ones with true or false only, and an amount or a resource named after
// its path stays reserved.
//
// Fails when the relay stops refusing the operation id (kept), a reserved
// argument, or one its paths start at.
func TestARelaysFixedArgumentsAreNeverWiderThanRegistrations(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	names := []string{"order", "amount", "ref", "params", "note", "currency", OperationArg, "customer", "total"}
	types := []string{"string", "integer", "object", "boolean", ""}
	values := []string{`"x"`, `""`, `1`, `null`, `{"a":1}`, `true`, `"é"`}
	accepted, yesNos := 0, 0
	for i := 0; i < 20000; i++ {
		props := map[string]any{}
		for _, n := range names {
			if rng.Intn(3) == 0 {
				continue
			}
			if ty := types[rng.Intn(len(types))]; ty != "" {
				props[n] = map[string]any{"type": ty}
			} else {
				props[n] = map[string]any{}
			}
		}
		schema := mustJSON(map[string]any{"type": "object", "properties": props})
		pick := func() string {
			if rng.Intn(2) == 0 {
				return ""
			}
			return names[rng.Intn(len(names))]
		}
		r := Registration{IdempotencyArg: pick(), AmountArg: pick(), ResourceArg: pick()}
		if rng.Intn(4) == 0 {
			r.AmountPath, r.AmountArg = "params.amount", "amount"
		}
		if rng.Intn(4) == 0 {
			r.ResourcePath, r.ResourceArg = "params.ref", "ref"
		}
		fixed := map[string]json.RawMessage{}
		for j, n := 0, rng.Intn(4); j < n; j++ {
			fixed[names[rng.Intn(len(names))]] = json.RawMessage(values[rng.Intn(len(values))])
		}
		raw := mustJSON(fixed)

		// Registration, as CheckGoverned calls it: an amount or a resource
		// read from a path isn't a top-level argument.
		reg := r
		reg.FixedArgs = raw
		topAmount, topResource := reg.AmountArg, reg.ResourceArg
		if reg.AmountPath != "" {
			topAmount = ""
		}
		if reg.ResourcePath != "" {
			topResource = ""
		}
		regMsg := checkFixed(&reg, schema, schemaPropNames(schema), topAmount, topResource)

		got, msg := CheckRelayFixed(raw, schema, r.IdempotencyArg, r.AmountArg, r.ResourceArg, r.AmountPath, r.ResourcePath)
		if msg != "" {
			continue
		}
		if regMsg != "" {
			t.Fatalf("a relay fixed what registration refuses (%s): schema %s, governed %+v, fixed %s", regMsg, schema, r, raw)
		}
		accepted++
		var kept map[string]json.RawMessage
		if got != nil {
			if err := json.Unmarshal(got, &kept); err != nil {
				t.Fatal(err)
			}
		}
		if len(kept) != len(fixed) {
			t.Fatalf("%s kept as %s", raw, got)
		}
		for k, v := range fixed {
			var text string
			var yes bool
			isText, isYesNo := json.Unmarshal(v, &text) == nil && string(v) != "null", json.Unmarshal(v, &yes) == nil && string(v) != "null"
			if !isText && !isYesNo || !sameJSON(kept[k], v) {
				t.Fatalf("%s: %s kept as %s", raw, k, kept[k])
			}
			if isYesNo {
				yesNos++
			}
		}
	}
	if accepted < 1000 || yesNos < 100 {
		t.Fatalf("only %d of the generated cases were accepted, %d with a yes or no: the generator no longer reaches the accepting paths", accepted, yesNos)
	}
}
