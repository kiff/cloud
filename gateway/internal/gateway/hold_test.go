package gateway_test

import (
	"net/http"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: a call whose run asks KIFF to hold it (KIFF-Hold) tells KIFF kiff_owner_ask run_record, whatever the header's value and however often it's given, and a call without the header tells KIFF what it did before. The run's code takes the ask's place and the tool's own goes beside it (kiff_owner_ask_tool), so KIFF still refuses it where a Card stops it; a sealed fill keeps its own, which only the phone's release allows.
// Category: authority
// Attack: a run whose refund KIFF refused posts "your refund went" to a door's writer; a misspelt or doubled header, or a tool that already asks, lets the post through or hides why it waits
// Refused: every call carrying the header asks its owner with run_record; one without asks nothing extra
func TestARunsHoldAsksItsOwnerWhateverTheHeaderSays(t *testing.T) {
	asked := func(r *rig, op string) any {
		t.Helper()
		got := r.call(t, "agent-key", amount(500, op))
		key, _ := got.call["invocation"].(string)
		if key == "" {
			t.Fatalf("%s: no call recorded: %+v", op, got)
		}
		r.api.mu.Lock()
		defer r.api.mu.Unlock()
		return r.api.params[key][gateway.OwnerAskParam]
	}
	for _, c := range []struct {
		name    string
		headers map[string]string
		added   [][2]string
	}{
		{"owner", map[string]string{gateway.HoldHeader: "owner"}, nil},
		{"another value", map[string]string{gateway.HoldHeader: "please"}, nil},
		{"empty", nil, [][2]string{{gateway.HoldHeader, ""}}},
		{"twice", nil, [][2]string{{gateway.HoldHeader, "owner"}, {gateway.HoldHeader, "nobody"}}},
		{"lower case name", map[string]string{"kiff-hold": "owner"}, nil},
	} {
		r := newRig(t)
		r.headers, r.added = c.headers, c.added
		if got := asked(r, "op-hold"); got != gateway.OwnerAskRunRecord {
			t.Errorf("%s: told KIFF %v", c.name, got)
		}
	}

	// Without it, nothing extra.
	plain := newRig(t)
	if got := asked(plain, "op-plain"); got != nil {
		t.Fatalf("without the header: told KIFF %v", got)
	}

	// A tool that asks each call reads the run's reason instead.
	each := newRig(t)
	pay := refundTool
	pay.Mode, pay.Money, pay.AskEachCall = gateway.ModeRelay, true, true
	each.gw.Catalog = catalog{pay}
	each.headers = map[string]string{gateway.HoldHeader: "owner"}
	if got := asked(each, "op-each"); got != gateway.OwnerAskRunRecord {
		t.Fatalf("an ask_each_call tool with the header told KIFF %v", got)
	}
	// ...and its own ask goes beside it, so a Card set to stop still stops it.
	each.api.mu.Lock()
	for key, p := range each.api.params {
		if own := p[gateway.OwnerAskToolParam]; own != gateway.OwnerAskEachCall {
			t.Errorf("%s: the tool's own ask beside the hold: %v", key, own)
		}
	}
	each.api.mu.Unlock()
	// A call that asks nothing on its own carries no own ask.
	r := newRig(t)
	r.headers = map[string]string{gateway.HoldHeader: "owner"}
	asked(r, "op-none")
	r.api.mu.Lock()
	for key, p := range r.api.params {
		if own, ok := p[gateway.OwnerAskToolParam]; ok {
			t.Errorf("%s: an own ask from nowhere: %v", key, own)
		}
	}
	r.api.mu.Unlock()

	// A sealed fill keeps its own code: only the phone's release allows it.
	sealed := newRig(t)
	sealed.headers = map[string]string{gateway.HoldHeader: "owner"}
	fill := amount(500, "op-fill")
	fill["steps"] = []any{map[string]any{"saved": []any{map[string]any{"ref": "f1", "part": "username"}, map[string]any{"ref": "f2", "part": "password"}}}}
	got := sealed.call(t, "agent-key", fill)
	key, _ := got.call["invocation"].(string)
	sealed.api.mu.Lock()
	code := sealed.api.params[key][gateway.OwnerAskParam]
	sealed.api.mu.Unlock()
	if key == "" || code != gateway.OwnerAskSealedFill {
		t.Fatalf("a sealed fill with the header told KIFF %v (%+v)", code, got)
	}
}

// Invariant: the gateway says it honours KIFF-Hold (dev.kiff/hold), and lists each tool's worst class under dev.kiff/class, from KIFF's rules, so a runtime keeps calls by what they do and never sends a kept call through a gateway that would ignore the hold.
// Category: authority
// Attack: a runtime ahead of KIFF sends a kept post through a gateway that doesn't know the header, or keeps only the tools a list names
// Refused: initialize declares the capability; tools/list carries every connected tool's class
func TestTheGatewaySaysItHoldsAndListsEachToolsClass(t *testing.T) {
	r := newRig(t)
	status, out := r.rpc(t, "agent-key", "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "1"}})
	if status != http.StatusOK {
		t.Fatalf("initialize: %d %v", status, out)
	}
	caps, _ := out["result"].(map[string]any)["capabilities"].(map[string]any)
	exp, _ := caps["experimental"].(map[string]any)
	if exp[gateway.HoldCapability] != true {
		t.Fatalf("capabilities: %v", caps)
	}
	if exp[gateway.NobodyWaitsCapability] != true {
		t.Fatalf("it doesn't say it honours %s: %v", gateway.NobodyWaitsHeader, caps)
	}
	_, out = r.rpc(t, "agent-key", "tools/list", nil)
	tools := out["result"].(map[string]any)["tools"].([]any)
	first := tools[0].(map[string]any)
	meta, _ := first["_meta"].(map[string]any)
	if first["name"] != refundTool.Name || meta[gateway.MetaClass] != string(refundTool.WorstClass()) || meta[gateway.MetaClass] == "" {
		t.Fatalf("tools/list: %v", first)
	}
}
