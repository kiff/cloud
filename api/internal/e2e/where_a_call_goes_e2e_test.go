package e2e

import (
	"strings"
	"testing"
)

// Invariant: on a person's own key, a call that somebody reviewed runs inside their Card by where it goes, and any other stays closed until they open it
// Category: authority
// Attack: a tool of an app's own server is fixed to a pay, and planque says that it makes a draft; a tool with a reviewed act's name says nothing of where it goes, or goes one part further; a draft whose finalising isn't held off is taken for one that stays a draft
// Refused: each is closed, on planque's grant (permit mode) and on a verified call to the relay, and reaches no tool
func TestACallOnAPersonsKeyRunsByWhereItGoes(t *testing.T) {
	const email, customer = `"email":{"type":"string"}`, `"customer":{"type":"string"},"auto_advance":{"type":"string"}`
	goes := map[string]string{"customer": "/v1/customers", "draft": "/v1/invoices", "draft_unheld": "/v1/invoices", "customer_further": "/v1/customers/{}"}
	runs := map[string][2]string{"signed_draft": {"PostInvoices", "PostInvoices"}, "signed_pay": {"PostInvoicesInvoicePay", "PostInvoices"}} // what's fixed, and what's said
	rig := newCallRig(t, 100, func(l look, tool, _ map[string]any) {
		tool["app"], tool["read_only"] = "stripe", false
		if at := goes[l.action]; at != "" {
			tool["calls"] = map[string]any{"method": "POST", "address": "api.stripe.com" + at}
		}
		if l.action == "draft" {
			tool["fixed_arguments"] = map[string]any{"auto_advance": "false"}
		}
		if op := runs[l.action]; op[0] != "" { // signed in there, its vendor marks that one tool destructive whatever it's fixed to
			tool["destructive_hint"], tool["fixed_arguments"] = true, map[string]any{"stripe_api_operation_id": op[0], "auto_advance": "false"}
			tool["calls"] = map[string]any{"address": "mcp.stripe.com", "tool": "stripe_api_write", "operation": op[1]}
		}
	}, look{"PostCustomers", "customer", email}, look{"PostInvoices", "draft", customer}, look{"PostInvoices", "draft_unheld", customer},
		look{"PostCustomers", "customer_further", email}, look{"PostCustomers", "customer_unsaid", email}, look{"stripe_api_write", "signed_draft", customer + `,"stripe_api_operation_id":{"type":"string"}`}, look{"stripe_api_write", "signed_pay", customer + `,"stripe_api_operation_id":{"type":"string"}`})
	args := func(action string) map[string]any {
		if !strings.HasPrefix(action, "customer") {
			return map[string]any{"customer": "cus_1"}
		}
		return map[string]any{"email": "test.kitchen@example.com"}
	}
	for _, action := range []string{"draft_unheld", "customer_further", "customer_unsaid", "signed_pay"} {
		for _, name := range []string{action, action + "_verify"} {
			if sent, answer := rig.call(name, args(action)); sent || !strings.Contains(answer, "mandate_category_closed") {
				t.Errorf("%s should be closed: %v %s", name, sent, answer)
			}
		}
	}
	if rig.onGrant() != 0 || rig.onRelay() != 0 {
		t.Fatalf("a closed call reached its tool: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
	for _, action := range []string{"customer", "draft", "signed_draft"} {
		for _, name := range []string{action, action + "_verify"} {
			if sent, answer := rig.call(name, args(action)); !sent {
				t.Errorf("%s: %s", name, answer)
			}
		}
	}
	if rig.onGrant() != 3 || rig.onRelay() != 3 {
		t.Errorf("each once each way: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
}
