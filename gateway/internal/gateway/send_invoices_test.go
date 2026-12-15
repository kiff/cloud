package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// The flagship's send step (Qonto's send_invoices): send_client_invoice goes
// by email only. by_einvoice is fixed false by KIFF's reviewed table, so an
// agent can't set it; the call's channel, derived by KIFF, is email, the only
// value the category opens.
func TestSendInvoicesIsEmailOnly(t *testing.T) {
	send := Tool{Name: "send_client_invoice_0nc8", UpstreamTool: "send_client_invoice", App: "qonto",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"send_to":{"type":"array","items":{"type":"string"}},"email_title":{"type":"string"},"email_body":{"type":"string"},"copy_to_self":{"type":"boolean"},"by_einvoice":{"type":"boolean"},"idempotency_key":{"type":"string"}},"required":["id"]}`)}
	// A value that differs from the table's is refused; the same value, or null for false, is taken.
	for _, v := range []any{true, "true", "yes"} {
		if _, err := send.withFixed(map[string]any{"id": "inv_1", "by_einvoice": v}); err == nil || !strings.Contains(err.Error(), "by_einvoice is set by KIFF") {
			t.Errorf("by_einvoice %v: %v", v, err)
		}
	}
	for _, v := range []any{false, nil} {
		if args, err := send.withFixed(map[string]any{"id": "inv_1", "by_einvoice": v}); err != nil || args["by_einvoice"] != false {
			t.Errorf("by_einvoice %v: %v %v", v, args, err)
		}
	}
	if _, err := send.withFixed(map[string]any{"id": "inv_1", "copy_to_self": true}); err == nil {
		t.Error("copy_to_self true was taken")
	}
	// A connection's own fixed argument stays strict: its own value is refused too.
	strict := Tool{Name: "r", UpstreamTool: "refund", FixedArgs: []byte(`{"mode": "x"}`)}
	if _, err := strict.withFixed(map[string]any{"mode": "x"}); err == nil {
		t.Error("a connection's fixed argument took the agent's value")
	}
	args, err := send.withFixed(map[string]any{"id": "inv_1", "send_to": []any{"client@example.com"}})
	if err != nil || args["by_einvoice"] != false {
		t.Fatalf("fixed: %v %v", args, err)
	}
	if c, a := send.CallClass(args); c != ClassIrreversible || a["channel"] != "email" {
		t.Errorf("the call's class: %s %v", c, a)
	}
	// The derived channel holds on its own too: by_einvoice set reads as the network, never email.
	if _, a := send.CallClass(map[string]any{"id": "inv_1", "by_einvoice": true}); a["channel"] != "by_einvoice" {
		t.Errorf("by_einvoice true: %v", a)
	}
	if !strings.Contains(send.fixedNote(), "by_einvoice = false") {
		t.Errorf("note: %q", send.fixedNote())
	}
	// A connection that fixes it otherwise fails closed.
	if _, err := (Tool{Name: "s", UpstreamTool: "send_client_invoice", App: "qonto", FixedArgs: []byte(`{"by_einvoice": true}`)}).fixedArgs(); err == nil {
		t.Error("a differing connection fix was taken")
	}
	// Finalise's opening is unchanged: cancel and unmark_as_paid never open through send_invoices.
	status := Tool{Name: "s", UpstreamTool: "change_client_invoice_status", App: "qonto"}
	for flag, want := range map[string]string{"finalize": "finalize", "cancel": "cancel", "unmark_as_paid": "unmark_as_paid"} {
		if _, a := status.CallClass(map[string]any{"id": "inv_1", flag: true}); a["operation"] != want {
			t.Errorf("%s: %v", flag, a)
		}
	}
	if r := send.ClassRecord(); string(r.Opens) != `[{"argument":"channel","value":"email","category":"send_invoices"}]` {
		t.Errorf("send's opening: %s", r.Opens)
	}
}
