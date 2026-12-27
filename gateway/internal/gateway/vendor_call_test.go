package gateway

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Invariant: what a tool on a person's own key does is known by where its calls go, and by nothing that anybody calls it
// Category: authority
// Attack: a tool named for a reviewed act goes elsewhere; its address is one part off; its vendor marks it destructive, or a profile says money; the draft's own finalising is left out, fixed at true, or left to the taf; a tool's name is a row's
// Refused: each is as unknown as before, so it asks
func TestACallOnAPersonsKeyIsKnownByWhereItGoes(t *testing.T) {
	at := func(method, address string) *VendorCall { return &VendorCall{Method: method, Address: address} }
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"customer":{"type":"string"},"days_until_due":{"type":"integer"}}}`)
	loose := json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"customer":{"type":"string"},"more":{"type":"object","properties":{"auto_advance":{"type":"boolean"}}}}}`)
	held := json.RawMessage(`{"auto_advance":"false"}`)
	customer := Tool{Name: "made_a1b2", VendorTool: "PostCustomers", App: "", Mode: ModeRelay, InputSchema: schema, Calls: at("POST", "api.stripe.com/v1/customers")}
	draft := Tool{Name: "draft_a1b2", VendorTool: "PostInvoices", App: "stripe", Mode: ModeRelay, InputSchema: schema, FixedArgs: held, Calls: at("POST", "api.stripe.com/v1/invoices")}
	with := func(t Tool, change func(*Tool)) Tool { change(&t); return t }
	for name, c := range map[string]struct {
		tool  Tool
		known bool
	}{
		"makes a customer":                          {customer, true},
		"makes a customer, by any name":             {with(customer, func(t *Tool) { t.VendorTool = "xyzzy" }), true},
		"makes a draft that stays one":              {draft, true},
		"says nothing of where it goes":             {with(customer, func(t *Tool) { t.Calls = nil }), false},
		"goes one part further":                     {with(customer, func(t *Tool) { t.Calls = at("POST", "api.stripe.com/v1/customers/{}") }), false},
		"goes one part less":                        {with(customer, func(t *Tool) { t.Calls = at("POST", "api.stripe.com/v1") }), false},
		"another method":                            {with(customer, func(t *Tool) { t.Calls = at("DELETE", "api.stripe.com/v1/customers") }), false},
		"another host":                              {with(customer, func(t *Tool) { t.Calls = at("POST", "api.stripe.com.example.com/v1/customers") }), false},
		"in capitals":                               {with(customer, func(t *Tool) { t.Calls = at("POST", "api.stripe.com/v1/Customers") }), false},
		"its vendor marks it destructive":           {with(customer, func(t *Tool) { t.DestructiveHint = true }), false},
		"its profile says money":                    {with(customer, func(t *Tool) { t.Money = true }), false},
		"finalising left out":                       {with(draft, func(t *Tool) { t.FixedArgs = nil }), false},
		"finalising by itself":                      {with(draft, func(t *Tool) { t.FixedArgs = json.RawMessage(`{"auto_advance":"true"}`) }), false},
		"finalising held, and sent another way too": {with(draft, func(t *Tool) { t.InputSchema = loose }), false},
		"finalising the draft":                      {with(draft, func(t *Tool) { t.Calls = at("POST", "api.stripe.com/v1/invoices/{}/finalize") }), false},
		"named as a row is":                         {Tool{Name: "x", VendorTool: byCall + "POST api.stripe.com/v1/customers", App: "stripe", Mode: ModeRelay, InputSchema: schema}, false},
	} {
		r := c.tool.ClassRecord()
		if known := r.Class == string(ClassWrite) && r.Known && !r.Unknown && !r.Unproved && r.Floor == string(ClassWrite); known != c.known {
			t.Errorf("%s: %+v", name, r)
		}
		if cl, _, _ := c.tool.CallClassBy(map[string]any{"customer": "cus_1"}); (cl == ClassWrite) != c.known {
			t.Errorf("%s: a call is %s", name, cl)
		}
	}
}

// Invariant: signed in at an app, what a tool of its server's does is known by the operation that KIFF fixes on it, and by no word of its relay's alone
// Category: authority
// Attack: planque says one operation and fixes another, or none, or leaves it to the taf; the tool is another of that server's, or its server is another; the draft's own finalising isn't held
// Refused: each is as closed as the vendor's mark on that tool makes it
func TestASignInsOperationIsKnownByWhatKIFFFixes(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"customer":{"type":"string"}}}`)
	taken := json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"customer":{"type":"string"},"more":{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"}}}}}`)
	says := func(tool, op string) *VendorCall {
		return &VendorCall{Address: "mcp.stripe.com", Tool: tool, Operation: op}
	}
	customer := Tool{Name: "made_a1b2", VendorTool: "stripe_api_write", App: "stripe", Mode: ModeRelay, DestructiveHint: true, InputSchema: schema,
		FixedArgs: json.RawMessage(`{"stripe_api_operation_id":"PostCustomers"}`), Calls: says("stripe_api_write", "PostCustomers")}
	draft := customer
	draft.FixedArgs, draft.Calls = json.RawMessage(`{"stripe_api_operation_id":"PostInvoices","auto_advance":"false"}`), says("stripe_api_write", "PostInvoices")
	with := func(t Tool, change func(*Tool)) Tool { change(&t); return t }
	for name, c := range map[string]struct {
		tool  Tool
		known bool
	}{
		"makes a customer":             {customer, true},
		"makes a draft":                {draft, true},
		"says nothing of what it runs": {with(customer, func(t *Tool) { t.Calls = nil }), false},
		"another operation is fixed": {with(draft, func(t *Tool) {
			t.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":"PostInvoicesInvoicePay","auto_advance":"false"}`)
		}), false},
		"no operation is fixed":       {with(customer, func(t *Tool) { t.FixedArgs = nil }), false},
		"the taf could name another":  {with(customer, func(t *Tool) { t.InputSchema = taken }), false},
		"another tool of that server": {with(customer, func(t *Tool) { t.VendorTool = "stripe_api_execute" }), false},
		"another server": {with(customer, func(t *Tool) {
			t.Calls = &VendorCall{Address: "mcp.example.com", Tool: "stripe_api_write", Operation: "PostCustomers"}
		}), false},
		"said as an address":     {with(customer, func(t *Tool) { t.Calls = &VendorCall{Method: "POST", Address: "api.stripe.com/v1/customers"} }), false},
		"finalising isn't held":  {with(draft, func(t *Tool) { t.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":"PostInvoices"}`) }), false},
		"its profile says money": {with(customer, func(t *Tool) { t.Money = true }), false},
		"finalising the draft": {with(draft, func(t *Tool) {
			t.FixedArgs, t.Calls = json.RawMessage(`{"stripe_api_operation_id":"PostInvoicesInvoiceFinalize","auto_advance":"false"}`), says("stripe_api_write", "PostInvoicesInvoiceFinalize")
		}), false},
	} {
		r := c.tool.ClassRecord()
		if known := r.Class == string(ClassWrite) && r.Known && !r.Unknown && r.Floor == string(ClassWrite); known != c.known {
			t.Errorf("%s: %+v", name, r)
		}
		if cl, _, _ := c.tool.CallClassBy(map[string]any{"customer": "cus_1"}); (cl == ClassWrite) != c.known {
			t.Errorf("%s: a call is %s", name, cl)
		}
	}
}

// The addresses are planque's: this is the file it keeps, to the byte, and each that it says is one that KIFF takes.
func TestEveryAddressPlanqueSaysIsOneKIFFReads(t *testing.T) {
	raw, err := os.ReadFile("testdata/where-a-call-goes.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct {
			Name  string
			Calls *VendorCall
		}
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	said, known := 0, 0
	for _, c := range f.Cases {
		if c.Calls == nil {
			continue
		}
		said++
		if why := c.Calls.Fault(); why != "" {
			t.Errorf("%s: %s", c.Name, why)
		}
		if (Tool{Mode: ModeRelay, Calls: c.Calls}).calledName() != "" {
			known++
		}
	}
	if said != 5 || known != 2 {
		t.Errorf("%d addresses said and %d with a row, want 5, the customer's and the one payment's", said, known)
	}
	for _, bad := range []VendorCall{{}, {Method: "post", Address: "a.example/v1"}, {Method: "POST", Address: "a.example"}, {Method: "POST", Address: "A.example/v1"}, {Method: "POST", Address: "a.example/v1/"}, {Method: "POST", Address: "a.example/../v1"},
		{Method: "POST", Address: "a.example/v1?x=1"}, {Method: "POST", Address: "a.example/n%6F"}, {Method: "POST", Address: "a.example/{id}"}, {Method: "POST", Address: "https://a.example/v1"}, {Method: "POST", Address: "a.example/" + strings.Repeat("a", 512)},
		{Method: "POST", Address: "a.example/v1", Tool: "write", Operation: "Make"}, {Address: "a.example", Tool: "write"}, {Address: "a.example", Operation: "Make"}, {Address: "a.example", Tool: "write", Operation: "Make it"},
		{Address: "A.example", Tool: "write", Operation: "Make"}, {Address: "a.example/", Tool: "write", Operation: "Make"}, {Address: "a.example/../b", Tool: "write", Operation: "Make"}} {
		if bad.Fault() == "" {
			t.Errorf("%+v was taken", bad)
		}
	}
}

// A table whose row by address is no row isn't read, and the gateway doesn't start.
func TestARowByAddressIsReadWhole(t *testing.T) {
	table := func(rows string) string { return `{"app": "acme", "tools": [], "called": [` + rows + `]}` }
	const one = `{"method": "POST", "address": "api.acme.example/v1/notes", "class": "write", "kind": "write", "why": "makes a note"}`
	for why, rows := range map[string]string{
		"no address":                             `{"method": "POST", "class": "write", "kind": "write", "why": "x"}`,
		"no why":                                 strings.Replace(one, "makes a note", " ", 1),
		"another kind":                           strings.Replace(one, `"kind": "write"`, `"kind": "read"`, 1),
		"two rows":                               one + "," + one,
		"an operation that isn't a plain change": `{"address": "mcp.acme.example", "tool": "run", "operation": "Read", "class": "read", "kind": "read", "why": "x"}`,
		"an operation and a method":              strings.Replace(one, `"class"`, `"tool": "run", "operation": "Make", "class"`, 1),
		"no argument's name":                     strings.Replace(one, `"why"`, `"only_fixed": {"Auto": "no"}, "why"`, 1),
		"fixed at nothing":                       strings.Replace(one, `"why"`, `"only_fixed": {"a": ""}, "why"`, 1),
		"an address by parts":                    strings.Replace(one, "/notes", "/{note}", 1),
	} {
		if err := withTables(t, map[string]string{"acme.json": table(rows)}); err == nil {
			t.Errorf("%s: the table was read", why)
		}
	}
	if err := withTables(t, map[string]string{"acme.json": table(one)}); err != nil {
		t.Error(err)
	}
}
