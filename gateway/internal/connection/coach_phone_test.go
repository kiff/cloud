package connection

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: a phone line's tool is the one KIFF writes, whole: no field of the request is the caller's to choose
// Category: authority
// Attack: the request changes one field of the claim: its address, who its permits are for, its credits or their unit, its number, its operation, its mode, its read mark, a fixed argument, its title, or a field added
// Refused: each one, and the release sent as the claim; as KIFF writes them, for the account's own host, both are taken
func TestAPhoneToolIsTakenOnlyAsKIFFWritesIt(t *testing.T) {
	const home, at = "https://cloud.example/v1/mcp", "https://cloud.example/v1/doors/phone/mcp"
	claim, _ := contract.PhoneListed("phone_number_claim")
	release, _ := contract.PhoneListed("phone_number_release")
	// As tafs cloud sends them.
	const sent = `{"name":"phone_number_claim","url":"` + at + `","tool":"phone_number_claim","mode":"verify","audience":"` + at + `","control":true,"idempotency_argument":"op","resource_argument":"number","amount_argument":"credits","amount_unit":"credits"}`
	const back = `{"name":"phone_number_release","url":"` + at + `","tool":"phone_number_release","mode":"verify","audience":"` + at + `","control":true,"idempotency_argument":"op","resource_argument":"number"}`
	read := func(raw string, edit map[string]any) createRequest {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		for k, v := range edit {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		var req createRequest
		if err := json.Unmarshal(b, &req); err != nil {
			t.Fatal(err)
		}
		return req
	}
	if !phoneAsWritten(read(sent, nil), claim, home) || !phoneAsWritten(read(back, nil), release, home) {
		t.Fatal("the two tools as tafs cloud sends them aren't taken")
	}
	for k, v := range map[string]any{
		"url": "https://cloud.example/v1/mcp", "audience": "https://other.example/v1/doors/phone/mcp", "amount_argument": "", "amount_unit": "EUR",
		"resource_argument": "", "idempotency_argument": "", "mode": "forward", "control": false, "read_only": true,
		"fixed_arguments": map[string]any{"country": "CO"}, "title": "Free number", "tool": "phone_number_release",
	} {
		if phoneAsWritten(read(sent, map[string]any{k: v}), claim, home) {
			t.Errorf("%s: %v is taken", k, v)
		}
	}
	if phoneAsWritten(read(back, nil), claim, home) || phoneAsWritten(read(sent, nil), claim, "https://other.example/v1/mcp") || phoneAsWritten(read(sent, nil), claim, "") {
		t.Error("another tool, another host, or no host is taken")
	}
}

// Invariant: a phone line's claim and its release are money however they were connected, though tafs cloud names no app
// Category: money
// Attack: either is connected with no app name, so a Card that opens what can't be undone, with a count of calls and no credits, runs it unasked
// Refused: both are read as money on the platform's own host; the same names on another server get no app, and no lower class by it
func TestAPhoneToolIsMoneyThoughItsRequestNamesNoApp(t *testing.T) {
	gateway.SetControlHosts([]string{"https://cloud.example"})
	t.Cleanup(func() { gateway.SetControlHosts(nil) })
	const at = "https://cloud.example/v1/doors/phone/mcp"
	for _, name := range []string{"phone_number_claim", "phone_number_release"} {
		tool := classedToolOf(Connection{Name: name, UpstreamTool: name, URL: at, Control: true, App: phoneApp(true, at, name)})
		if class, _ := tool.CallClass(map[string]any{"number": "+576011234567"}); class != gateway.ClassMoney {
			t.Errorf("%s: %s, want money", name, class)
		}
		if app := phoneApp(true, "https://other.example/mcp", name) + phoneApp(false, at, name); app != "" {
			t.Errorf("%s elsewhere: app %q", name, app)
		}
	}
	if app := phoneApp(true, at, "tafs_state"); app != "" {
		t.Errorf("another tool: app %q", app)
	}
}
