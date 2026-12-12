package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// Invariant: a call whose own steps have a saved step (or name v1's sealed handle) tells KIFF kiff_owner_ask sealed_fill, whatever the tool's own code, so every sealed fill waits for the owner and no Card's room lets one through without the phone's release.
// Category: authority
// Attack: fill the owner's saved password into a page through a browser tool the Card allows, with no one asked
// Refused: the call's parameters carry kiff_owner_ask sealed_fill, even on a tool whose own code is each_call or none; a call with no saved step or sealed handle asks as before
func TestASealedFillAsksItsOwnerWhateverTheTool(t *testing.T) {
	args := func(s string) map[string]any {
		var m map[string]any
		d := json.NewDecoder(strings.NewReader(s))
		d.UseNumber()
		if err := d.Decode(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	for name, tool := range map[string]Tool{
		"plain":    {Name: "browse_act"},
		"each":     {Name: "browse_act", AskEachCall: true},
		"readonly": {Name: "browse_act", ReadOnly: true},
	} {
		for _, call := range []string{`{"steps":[{"saved":[{"ref":"f3","part":"password"}]}],"read":"r1"}`, `{"steps":[{"fill":"f3","sealed":"sec_abc:password"}],"read":"r1"}`} {
			p, err := tool.params(args(call))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if p[OwnerAskParam] != OwnerAskSealedFill {
				t.Fatalf("%s: a sealed fill told KIFF %v", name, p[OwnerAskParam])
			}
		}
	}

	// No sealed handle: the tool's own code, or none.
	if p, _ := (Tool{Name: "browse_act", AskEachCall: true}).params(args(`{"steps":[{"fill":"f3","value":"hi"}]}`)); p[OwnerAskParam] != OwnerAskEachCall {
		t.Fatalf("a plain fill on an each_call tool told KIFF %v", p[OwnerAskParam])
	}
	if p, _ := (Tool{Name: "browse_act"}).params(args(`{"steps":[{"fill":"f3","value":"sec_abc:password"}]}`)); p[OwnerAskParam] != nil {
		t.Fatalf("a handle's shape under another key asked %v", p[OwnerAskParam])
	}
}

// namesSealed is apps/api's: a step of the call's own with a saved key, or
// a "sealed" key with a sec_ value and a part, at any depth, in a map or a
// list; nothing else. Another tool's own "saved" argument isn't one.
func TestNamesSealedFindsASavedStepOrAHandleAndNothingElse(t *testing.T) {
	for in, want := range map[string]bool{
		`{"steps":[{"saved":[{"ref":"f1","part":"password"}]}]}`:       true,
		`{"steps":[{"click":"c1"},{"saved":null}]}`:                    true,
		`{"saved":[{"ref":"f1","part":"password"}]}`:                   false,
		`{"a":{"steps":[{"saved":[{"ref":"f1","part":"password"}]}]}}`: false,
		`{"steps":{"saved":[]}}`:                                       false,
		`{"steps":["saved"]}`:                                          false,
		`{"sealed":"sec_a:password"}`:                                  true,
		`{"steps":[{"x":1},{"sealed":"sec_a:username"}]}`:              true,
		`{"a":{"b":[{"c":{"sealed":"sec_z:password"}}]}}`:              true,
		`{"sealed":"sec_a"}`:                                           false, // no part
		`{"sealed":"abc:password"}`:                                    false,
		`{"sealed":7}`:                                                 false,
		`{"value":"sec_a:password"}`:                                   false,
		`{"steps":[]}`:                                                 false,
	} {
		var v any
		if err := json.Unmarshal([]byte(in), &v); err != nil {
			t.Fatal(err)
		}
		if got := namesSealed(v); got != want {
			t.Fatalf("namesSealed(%s) = %v", in, got)
		}
	}
}

// A sealed fill's call is described only as its page, its read and one
// step {saved: [{ref, part}]}, one or two fields, a username and a password
// at most, each ref once, and no other key: anything else is refused before
// planque is asked, v1's handle among them.
func TestASavedStepIsReadOnlyInItsOwnShape(t *testing.T) {
	url, read, fields, ok := savedStep(json.RawMessage(`{"url":"https://shop.example/","read":"r1","op":"x","steps":[{"saved":[{"ref":"f1","part":"username"},{"ref":"f2","part":"password"}]}]}`))
	if !ok || url != "https://shop.example/" || read != "r1" || len(fields) != 2 || fields[1] != (savedField{Ref: "f2", Part: "password"}) {
		t.Fatalf("a good saved step: %v %q %q %v", ok, url, read, fields)
	}
	for name, steps := range map[string]string{
		"v1's handle":   `[{"fill":"f1","sealed":"sec_a1:password"}]`,
		"two steps":     `[{"click":"c1"},{"saved":[{"ref":"f1","part":"password"}]}]`,
		"no field":      `[{"saved":[]}]`,
		"three fields":  `[{"saved":[{"ref":"f1","part":"username"},{"ref":"f2","part":"password"},{"ref":"f3","part":"otp"}]}]`,
		"another part":  `[{"saved":[{"ref":"f1","part":"card_number"}]}]`,
		"a part twice":  `[{"saved":[{"ref":"f1","part":"password"},{"ref":"f2","part":"password"}]}]`,
		"a ref twice":   `[{"saved":[{"ref":"f1","part":"username"},{"ref":"f1","part":"password"}]}]`,
		"no ref":        `[{"saved":[{"ref":"","part":"password"}]}]`,
		"a long ref":    `[{"saved":[{"ref":"` + strings.Repeat("f", 65) + `","part":"password"}]}]`,
		"a value too":   `[{"saved":[{"ref":"f1","part":"password"}],"value":"hunter2"}]`,
		"saved, a list": `[{"saved":{"ref":"f1","part":"password"}}]`,
	} {
		if _, _, _, ok := savedStep(json.RawMessage(`{"url":"https://shop.example/","read":"r1","steps":` + steps + `}`)); ok {
			t.Errorf("%s: read as a saved step", name)
		}
	}
	for name, args := range map[string]string{
		"no url":  `{"read":"r1","steps":[{"saved":[{"ref":"f1","part":"password"}]}]}`,
		"no read": `{"url":"https://shop.example/","steps":[{"saved":[{"ref":"f1","part":"password"}]}]}`,
	} {
		if _, _, _, ok := savedStep(json.RawMessage(args)); ok {
			t.Errorf("%s: read as a saved step", name)
		}
	}
}
