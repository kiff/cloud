package gateway_test

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: a call that nobody waits for only ever does less: it's a look KIFF knows for one, it joins no question and takes no yes, and what it's told is a code
// Category: authority
// Attack: a schedule's check carries the word on a write; on the very look that waits for its owner, by its arguments or by naming its operation; and after the owner's yes to that look
// Refused: the write isn't recorded; the check gets asks_first and the question, and then its yes, stay for the run that asked. A look the Card lets go is made
func TestACallNobodyWaitsForOnlyDoesLess(t *testing.T) {
	r := newRig(t)
	look := refundTool
	look.Name, look.App, look.VendorTool, look.UpstreamTool, look.ReadOnly = "fetch_emails", "gmail", "GMAIL_FETCH_EMAILS", "GMAIL_FETCH_EMAILS", true
	look.AmountArg, look.AmountUnit, look.AmountScale, look.IdempotencyArg, look.ResourceArg = "", "", 0, "", ""
	look.InputSchema = json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`)
	r.gw.Catalog = catalog{look, refundTool}
	args := func(op string) map[string]any {
		a := map[string]any{"query": "late"}
		if op != "" {
			a[gateway.OperationArg] = op
		}
		return a
	}
	call := func(word bool, tool string, a map[string]any) result {
		t.Helper()
		r.headers = nil
		if word {
			r.headers = map[string]string{gateway.NobodyWaitsHeader: "check"}
		}
		return r.trialCall(t, "agent-key", "", tool, a)
	}
	code := func(what string, got result, want string) {
		t.Helper()
		reasons, _ := got.call["reasons"].([]any)
		if got.call["state"] != "refused" || got.call["sent"] != "no" || len(reasons) != 1 || reasons[0] != want || got.call["exception_id"] != nil || got.call["review_url"] != nil {
			t.Errorf("%s: %+v, want %s alone", what, got, want)
		}
	}

	if got := call(true, look.Name, args("")); got.isError || r.tool.count() != 1 {
		t.Fatalf("a look the Card lets go: %+v, sent %d", got, r.tool.count())
	}
	n := r.invocations(t)
	code("a write", call(true, refundTool.Name, amount(500, "op-write")), contract.NotMadeAsksFirst)
	if r.invocations(t) != n || r.tool.count() != 1 {
		t.Fatal("a write that nobody waits for was recorded, or made")
	}

	r.api.holdTools = map[string]bool{look.Name: true}
	held := call(false, look.Name, args("op-run"))
	key, _ := held.call["invocation"].(string)
	if held.call["state"] != "held" || key == "" {
		t.Fatalf("the run's own look: %+v", held)
	}
	for what, op := range map[string]string{"the same look": "", "naming its operation": "op-run", "naming its call": key} {
		code(what, call(true, look.Name, args(op)), contract.NotMadeAsksFirst)
	}
	r.api.mu.Lock()
	r.api.approved[key] = true
	r.api.mu.Unlock()
	code("the same look, once it has its yes", call(true, look.Name, args("op-run")), contract.NotMadeAsksFirst)
	if r.tool.count() != 1 {
		t.Fatalf("a check used the run's yes: sent %d", r.tool.count())
	}
	if got := call(false, look.Name, args("op-run")); got.isError || r.tool.count() != 2 {
		t.Errorf("the run's look on its yes: %+v, sent %d", got, r.tool.count())
	}
}
