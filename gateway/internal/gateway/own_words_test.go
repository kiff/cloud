package gateway_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: a call its person was asked about goes on as it was asked, whatever its tool takes since
// Category: approvals
// Attack: a tool's words change while a call waits for its person, so the call they approve is refused for its shape when it's sent again
// Refused: only a call not begun yet; the one that waits is answered as before
func TestAHeldCallIsntJudgedByLaterWords(t *testing.T) {
	r := newRig(t)
	r.gw.Relays = []string{"https://planque.example"}
	tool := refundTool
	tool.Mode, tool.UpstreamURL = gateway.ModeRelay, "https://planque.example/mcp/t1/grt_1"
	tool.Audience = tool.UpstreamURL
	tool.InputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"amount_eur":{"type":"integer"},"order":{"type":"string"},"note":{"type":"string"},"idempotency_key":{"type":"string"}}}`)
	r.gw.Catalog = catalog{tool}
	with := func(op string) map[string]any {
		args := amount(4000, op)
		args["note"] = "arrived broken"
		return args
	}
	if got := r.call(t, "agent-key", with("op-waits")); got.call["state"] != "held" {
		t.Fatalf("not held: %+v", got)
	}
	tool.InputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"amount_eur":{"type":"integer"},"order":{"type":"string"},"idempotency_key":{"type":"string"}}}`)
	r.gw.Catalog = catalog{tool}
	if got := r.call(t, "agent-key", with("op-waits")); got.call["state"] != "held" {
		t.Errorf("the one that waits: %+v", got)
	}
	_, out := r.rpc(t, "agent-key", "tools/call", map[string]any{"name": tool.Name, "arguments": with("op-new")})
	if e, _ := out["error"].(map[string]any); e == nil || !strings.Contains(e["message"].(string), "has note, which it doesn't take") {
		t.Errorf("a new one: %v", out)
	}
	// Where nobody waits a call gets an id of its own, whatever it names: naming the one that waits lets nothing by.
	r.headers = map[string]string{gateway.NobodyWaitsHeader: "check"}
	_, out = r.rpc(t, "agent-key", "tools/call", map[string]any{"name": tool.Name, "arguments": with("op-waits")})
	if e, _ := out["error"].(map[string]any); e == nil || !strings.Contains(e["message"].(string), "has note, which it doesn't take") {
		t.Errorf("one nobody waits for, naming the one that waits: %v", out)
	}
}
