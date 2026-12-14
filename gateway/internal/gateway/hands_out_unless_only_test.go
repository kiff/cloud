package gateway

import "testing"

// A tool a hands_out_unless rule names may hand out access even where its
// app has no hands_out_when rule: its calls hand out unless their own select
// leaves the link out, so it's recorded as some. Another tool of that app,
// named by no rule, hands nothing out; a row that hands out does on every
// call.
// Refused: MayHandOut reading only an app's hands_out_when rules
func TestAnUnlessRuleAloneMakesAToolMayHandOut(t *testing.T) {
	err := withTables(t, map[string]string{"acme.json": `{"app": "acme", "tools": [
		{"name": "ACME_GET_FILE", "class": "read", "kind": "read"},
		{"name": "ACME_GET_NOTE", "class": "read", "kind": "read"},
		{"name": "ACME_SHARE_FILE", "class": "irreversible", "kind": "hands_out", "hands_out": "link"}],
		"hands_out_unless": [{"tools": ["ACME_GET_FILE"], "select": ["select"], "expand": ["expand"], "names": ["downloadUrl"], "hands_out": "link",
			"why": "Its answer carries a link that needs no sign-in unless the call's own select leaves it out."}]}`})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(handsOutRules["acme"]); n != 0 {
		t.Fatalf("acme has %d hands_out_when rules, want none", n)
	}
	for name, want := range map[string]string{"ACME_GET_FILE": HandsOutSome, "ACME_GET_NOTE": HandsOutNone, "ACME_SHARE_FILE": HandsOutEvery} {
		tl := Tool{Name: name, UpstreamTool: name, VendorTool: name, App: "acme"}
		if got := tl.HandsOutCalls(); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
		if tl.MayHandOut() != (want != HandsOutNone) {
			t.Errorf("%s: MayHandOut %v", name, tl.MayHandOut())
		}
	}
}
