package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// A verbless tool narrowed to one read operation by its fixed arguments
// (stripe_api_read pinned to GetCustomers) is a read on the universal
// classes, and only then: every other case stays as step 6 leaves it. A
// pinned operation whose reviewed twin hands out a link (GetInvoices, as
// STRIPE_LIST_INVOICES) is its twin's class instead (pinnedTwin).
func TestAPinnedReadOpensAVerblessReadOnlyTool(t *testing.T) {
	for _, tc := range []struct {
		why         string
		name, op    string
		readOnly    bool
		destructive bool
		control     bool
		money       bool
		want        Class
		by          string
	}{
		{"a pinned read on a read-only tool", "stripe_api_read", "GetCustomers", true, false, false, false, ClassRead, ""},
		{"a pinned read whose twin hands out a link", "stripe_api_read", "GetInvoices", true, false, false, false, ClassIrreversible, ""},
		{"a pinned SetupIntent list, whose twin answers each client secret", "stripe_api_read", "GetSetupIntents", true, false, false, false, ClassIrreversible, ""},
		{"a pinned SetupIntent read, whose twin answers its client secret", "stripe_api_read", "GetSetupIntentsIntent", true, false, false, false, ClassIrreversible, ""},
		{"a pinned Financial Connections Session read, whose twin answers its client secret", "stripe_api_read", "GetFinancialConnectionsSessionsSession", true, false, false, false, ClassIrreversible, ""},
		{"a pinned list read", "stripe_api_read", "ListCustomers", true, false, false, false, ClassRead, ""},
		{"no pin", "stripe_api_read", "", true, false, false, false, ClassIrreversible, ClassByUnknown},
		{"no pin, search", "stripe_api_search", "", true, false, false, false, ClassIrreversible, ClassByUnknown},
		{"a pinned write", "stripe_api_read", "PostRefunds", true, false, false, false, ClassMoney, ""},
		{"a pinned write without a money word", "stripe_api_read", "PostCustomers", true, false, false, false, ClassIrreversible, ClassByUnknown},
		{"a read verb with an irreversible word", "stripe_api_read", "GetInvoicesInvoiceVoid", true, false, false, false, ClassIrreversible, ""},
		{"a read verb with a later verb", "stripe_api_read", "GetInvoicesAndSendReminder", true, false, false, false, ClassIrreversible, ""},
		{"a read verb with a later write verb", "stripe_api_read", "GetInvoicesThenUpdateLines", true, false, false, false, ClassIrreversible, ClassByUnknown},
		{"a read verb with a money word", "stripe_api_read", "GetPayouts", true, false, false, false, ClassMoney, ""},
		{"a read verb with an access noun", "stripe_api_read", "GetWebhookEndpoints", true, false, false, false, ClassIrreversible, ""},
		{"the vendor marks it destructive", "stripe_api_read", "GetInvoices", true, true, false, false, ClassIrreversible, ""},
		{"not read-only", "stripe_api_read", "GetCustomers", false, false, false, false, ClassIrreversible, ClassByUnknown},
		{"a write word in the name", "stripe_api_write", "GetInvoices", true, false, false, false, ClassIrreversible, ClassByUnknown},
		{"an execute word in the name", "vendor_api_execute", "GetInvoices", true, false, false, false, ClassIrreversible, ClassByUnknown},
		{"a post word in the name", "vendor_api_post", "GetInvoices", true, false, false, false, ClassIrreversible, ClassByUnknown},
		{"on the control server", "stripe_api_read", "GetCustomers", true, false, true, false, ClassIrreversible, ClassByUnknown},
		{"the profile's money mark", "stripe_api_read", "GetInvoices", true, false, false, true, ClassMoney, ""},
	} {
		c, by := ClassifyBy(ClassedTool{App: "stripe", Name: tc.name, Operation: tc.op, ReadOnly: tc.readOnly, Destructive: tc.destructive, Control: tc.control, Money: tc.money, Universal: true})
		if c != tc.want || by != tc.by {
			t.Errorf("%s: %s pinned to %q = %s (%q), want %s (%q)", tc.why, tc.name, tc.op, c, by, tc.want, tc.by)
		}
	}
}

// Off the universal classes, nothing changes: a verbless tool is a write.
func TestAPinnedReadChangesNothingOffTheUniversalClasses(t *testing.T) {
	if c := Classify(ClassedTool{App: "stripe", Name: "stripe_api_read", Operation: "GetCustomers", ReadOnly: true}); c != ClassWrite {
		t.Fatalf("got %s, want write", c)
	}
}

// The stored shape of a vendor sign-in tool: the Card's name list_customers,
// the vendor's stripe_api_read, the operation pinned in the connection's
// fixed arguments. KIFF classes it by the vendor's name and the pin. Pinned to
// GetInvoices, whose answer carries each invoice's hosted page, it is
// STRIPE_LIST_INVOICES' class and asks on each call as that tool does.
func TestTheStoredStripeReadIsARead(t *testing.T) {
	tool := Tool{Name: "list_customers", UpstreamTool: "list_customers", VendorTool: "stripe_api_read", App: "stripe", ReadOnly: true, Universal: true,
		FixedArgs: json.RawMessage(`{"stripe_api_operation_id":"GetCustomers"}`)}
	if c, by := tool.ClassBy(); c != ClassRead || by != "" || tool.ownerAsk() != "" {
		t.Fatalf("got %s (%q), ask %q, want read with no ask", c, by, tool.ownerAsk())
	}
	invoices := tool
	invoices.Name, invoices.UpstreamTool, invoices.FixedArgs = "list_invoices", "list_invoices", json.RawMessage(`{"stripe_api_operation_id":"GetInvoices"}`)
	if c, _ := invoices.ClassBy(); c != ClassIrreversible || invoices.ownerAsk() != OwnerAskEachCall {
		t.Fatalf("pinned to GetInvoices: got %s, ask %q, want irreversible asked each call", c, invoices.ownerAsk())
	}
	tool.FixedArgs = nil
	if c, by := tool.ClassBy(); c != ClassIrreversible || by != ClassByUnknown {
		t.Fatalf("with no pin, got %s (%q), want irreversible by unknown", c, by)
	}
}

// The pin is never the agent's: a call that sets the pinned operation, to
// another or to the same value, is refused before anything is decided.
func TestAnAgentCannotSetThePinnedOperation(t *testing.T) {
	tool := Tool{Name: "list_invoices", VendorTool: "stripe_api_read", App: "stripe", ReadOnly: true, Universal: true,
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"GetInvoices"}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},"parameters":{"type":"object"}}}`)}
	for _, op := range []string{"PostRefunds", "GetInvoices"} {
		_, err := tool.withFixed(map[string]any{"stripe_api_operation_id": op})
		if err == nil || !strings.Contains(err.Error(), "stripe_api_operation_id is set by KIFF") {
			t.Fatalf("an agent setting the operation to %s: err %v, want refused", op, err)
		}
	}
	sent, err := tool.withFixed(map[string]any{"parameters": map[string]any{"limit": 10}})
	if err != nil || sent["stripe_api_operation_id"] != "GetInvoices" {
		t.Fatalf("got %v, %v: want the pinned operation sent", sent, err)
	}
}

// pinnedRead holds each of its conditions on its own, not only through step
// 6's other gates: from the one case that opens, each change of one fact
// closes it.
func TestPinnedReadHoldsEachConditionOnItsOwn(t *testing.T) {
	open := ClassedTool{App: "stripe", Name: "stripe_api_read", Operation: "GetInvoices", ReadOnly: true, Universal: true}
	if !pinnedRead(open, "api_read") {
		t.Fatal("the open case doesn't open")
	}
	for why, change := range map[string]func(*ClassedTool, *string){
		"no pin":                        func(c *ClassedTool, _ *string) { c.Operation = "" },
		"not read-only":                 func(c *ClassedTool, _ *string) { c.ReadOnly = false },
		"destructive":                   func(c *ClassedTool, _ *string) { c.Destructive = true },
		"money mark":                    func(c *ClassedTool, _ *string) { c.Money = true },
		"control server":                func(c *ClassedTool, _ *string) { c.Control = true },
		"not a read verb":               func(c *ClassedTool, _ *string) { c.Operation = "PostInvoices" },
		"a bare read verb":              func(c *ClassedTool, _ *string) { c.Operation = "Get" },
		"a read verb and an underscore": func(c *ClassedTool, _ *string) { c.Operation = "Get_" },
		"a read verb and underscores":   func(c *ClassedTool, _ *string) { c.Operation = "Get__" },
		"an irreversible verb after":    func(c *ClassedTool, _ *string) { c.Operation = "GetInvoicesSendAll" },
		"an irreversible word":          func(c *ClassedTool, _ *string) { c.Operation = "GetInvoicesInvoiceVoid" },
		"a delete verb after":           func(c *ClassedTool, _ *string) { c.Operation = "ListInvoicesDeleteOld" },
		"a write verb after":            func(c *ClassedTool, _ *string) { c.Operation = "GetInvoicesUpdateLines" },
		"a money word":                  func(c *ClassedTool, _ *string) { c.Operation = "GetPayouts" },
		"a universal money noun":        func(c *ClassedTool, _ *string) { c.Operation = "GetSepaMandates" },
		"an access noun":                func(c *ClassedTool, _ *string) { c.Operation = "GetWebhookEndpoints" },
		"a write word in the name":      func(_ *ClassedTool, d *string) { *d = "api_write" },
		"a write verb in the name":      func(_ *ClassedTool, d *string) { *d = "api_update" },
		"a write word in the tool":      func(c *ClassedTool, _ *string) { c.Name = "stripe_api_read_post" },
		"a delete verb in the tool":     func(c *ClassedTool, _ *string) { c.Name = "stripe_delete_read" },
		"an irreversible verb, tool":    func(c *ClassedTool, _ *string) { c.Name = "stripe_send_read" },
	} {
		c, d := open, "api_read"
		change(&c, &d)
		if pinnedRead(c, d) {
			t.Errorf("%s: opened %+v (%s)", why, c, d)
		}
	}
}
