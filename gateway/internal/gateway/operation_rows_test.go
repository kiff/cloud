package gateway

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode"
)

// stripeReference is a vendored copy of Stripe's API reference for each
// reviewed operation row: its method and path. A row must say the same, and
// its operation id must be the one Stripe derives from them (GetRefunds is
// GET /v1/refunds), so a row can't name a POST as a GET.
var stripeReference = map[string][2]string{
	"GetRefunds": {"GET", "/v1/refunds"},
	"GetPayouts": {"GET", "/v1/payouts"},
}

// stripeOperationID is the id Stripe's reference gives method on path: the
// method, then each path part after /v1, capitalised, a {param}'s name
// included.
func stripeOperationID(method, path string) string {
	var b strings.Builder
	b.WriteString(strings.ToUpper(method[:1]) + strings.ToLower(method[1:]))
	for _, part := range strings.Split(strings.TrimPrefix(path, "/v1/"), "/") {
		part = strings.Trim(part, "{}")
		for _, w := range strings.FieldsFunc(part, func(r rune) bool { return r == '_' || r == '-' }) {
			r := []rune(w)
			r[0] = unicode.ToUpper(r[0])
			b.WriteString(string(r))
		}
	}
	return b.String()
}

// referenceFault says how a row differs from the vendored reference, or "".
func referenceFault(o operationRow) string {
	ref, ok := stripeReference[o.Operation]
	switch {
	case !ok:
		return "isn't in the vendored reference"
	case ref[0] != o.Method || ref[1] != o.Path:
		return "says " + o.Method + " " + o.Path + ", the reference " + ref[0] + " " + ref[1]
	case stripeOperationID(o.Method, o.Path) != o.Operation:
		return "is named " + o.Operation + ", the reference's id for " + o.Method + " " + o.Path + " is " + stripeOperationID(o.Method, o.Path)
	}
	return ""
}

// Every reviewed Stripe operation row is a GET the vendored reference holds,
// with the id Stripe gives it, and the table holds a row for each reviewed
// read (dropping one fails here and in the pin test).
func TestStripeOperationRowsAreTheReferencesGets(t *testing.T) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil {
		t.Fatal(tablesErr)
	}
	rows := operations["stripe"]
	if len(rows) != len(stripeReference) {
		t.Fatalf("stripe has %d operation rows, the reference %d", len(rows), len(stripeReference))
	}
	for op := range stripeReference {
		o, ok := rows[operationKey("stripe_api_read", op)]
		if !ok {
			t.Errorf("no row for stripe_api_read %s", op)
			continue
		}
		if msg := referenceFault(o); msg != "" {
			t.Errorf("%s %s", op, msg)
		}
	}
	// A refund row written as a GET isn't the reference's: its id says POST.
	stripeReference["PostRefunds"] = [2]string{"POST", "/v1/refunds"}
	defer delete(stripeReference, "PostRefunds")
	if referenceFault(operationRow{Tool: "stripe_api_read", Operation: "PostRefunds", Method: "GET", Path: "/v1/refunds", Class: ClassRead}) == "" {
		t.Error("a PostRefunds row as GET passes the reference")
	}
}

// A row that isn't one stops the tables loading: one that lowers to
// anything but read, isn't a GET, has no path or why, or sits on a tool whose
// name may write.
func TestAnOperationRowThatIsntOneIsRefused(t *testing.T) {
	ok := operationRow{Tool: "stripe_api_read", Operation: "GetRefunds", Method: "GET", Path: "/v1/refunds", Class: ClassRead, HeldArgs: []string{"expand"}, Why: "a GET"}
	if msg := ok.fault(); msg != "" {
		t.Fatalf("a good row: %s", msg)
	}
	for name, bad := range map[string]func(*operationRow){
		"write class":  func(o *operationRow) { o.Class = ClassWrite },
		"POST":         func(o *operationRow) { o.Method = "POST" },
		"no path":      func(o *operationRow) { o.Path = "" },
		"no why":       func(o *operationRow) { o.Why = " " },
		"write tool":   func(o *operationRow) { o.Tool = "stripe_api_write" },
		"no operation": func(o *operationRow) { o.Operation = "" },
		"held upper":   func(o *operationRow) { o.HeldArgs = []string{"Expand"} },
		"held bracket": func(o *operationRow) { o.HeldArgs = []string{"expand[]"} },
		"held empty":   func(o *operationRow) { o.HeldArgs = []string{""} },
	} {
		o := ok
		bad(&o)
		if o.fault() == "" {
			t.Errorf("%s: no fault", name)
		}
	}
}

// stripeRead is stripe_api_read on Stripe's own server as planque registers
// it: pinned to op in the connection's account and test mode, its narrowed
// input closed to the charge alone.
func stripeRead(op string) Tool {
	return Tool{Name: "read_charge_x1", App: "stripe", UpstreamTool: "stripe_api_read", ReadOnly: true, Universal: true,
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"` + op + `","livemode":false,"stripe_context":"acct_test"}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"charge":{"type":"string"}},"required":["charge"],"additionalProperties":false}`)}
}

// withInput is stripeRead("GetRefunds") with its narrowed input as schema.
func withInput(schema string) Tool {
	t := stripeRead("GetRefunds")
	t.InputSchema = json.RawMessage(schema)
	return t
}

// A reviewed GET pinned on stripe_api_read is a read; the refund stays
// money; an operation with no row, a grant that can send expand (by any
// spelling, or behind a schema keyword the walk doesn't read), a tool not
// marked read-only, a renamed tool, another app and the rest of
// reviewedRead's conditions are classed as without the rows.
func TestAReviewedStripeGetIsARead(t *testing.T) {
	SetControlHosts([]string{"https://control.example"})
	t.Cleanup(func() { SetControlHosts(nil) })
	for _, op := range []string{"GetRefunds", "GetPayouts"} {
		if c := stripeRead(op).Class(); c != ClassRead {
			t.Errorf("%s: %s, want read", op, c)
		}
	}
	// A charge answers its receipt_url, the hosted receipt page that opens
	// with no sign-in (STRIPE_RETRIEVE_CHARGE hands out a link): no row
	// makes it a read, so it stays money.
	if c := stripeRead("GetChargesCharge").Class(); c != ClassMoney {
		t.Errorf("GetChargesCharge: %s, want money", c)
	}
	refund := stripeRead("PostRefunds")
	refund.UpstreamTool, refund.ReadOnly = "stripe_api_write", false
	if c := refund.Class(); c != ClassMoney {
		t.Errorf("PostRefunds: %s, want money", c)
	}
	for name, c := range map[string]struct {
		tool Tool
		want Class
	}{
		"no row, money words":  {stripeRead("GetPaymentIntents"), ClassMoney},
		"no row, a plain read": {stripeRead("GetCustomers"), ClassRead},
		"expand in the input": {func() Tool {
			t := stripeRead("GetRefunds")
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"charge":{"type":"string"},"expand":{"type":"array"}},"additionalProperties":false}`)
			return t
		}(), ClassMoney},
		"expand nested in the input": {func() Tool {
			t := stripeRead("GetRefunds")
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"params":{"type":"object","properties":{"expand":{"type":"array"}},"additionalProperties":false}},"additionalProperties":false}`)
			return t
		}(), ClassMoney},
		"expand fixed": {func() Tool {
			t := stripeRead("GetRefunds")
			t.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":"GetRefunds","params":{"expand":["customer"]}}`)
			return t
		}(), ClassMoney},
		"an open input": {func() Tool {
			t := stripeRead("GetRefunds")
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"charge":{"type":"string"}}}`)
			return t
		}(), ClassMoney},
		"no input":               {func() Tool { t := stripeRead("GetRefunds"); t.InputSchema = nil; return t }(), ClassMoney},
		"expand[] in the input":  {withInput(`{"type":"object","properties":{"charge":{"type":"string"},"expand[]":{"type":"array"}},"additionalProperties":false}`), ClassMoney},
		"expand[0] in the input": {withInput(`{"type":"object","properties":{"charge":{"type":"string"},"Expand[0]":{"type":"string"}},"additionalProperties":false}`), ClassMoney},
		"expand[] fixed": {func() Tool {
			t := stripeRead("GetRefunds")
			t.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":"GetRefunds","params":{"expand[]":["charge"]}}`)
			return t
		}(), ClassMoney},
		"expand behind $ref":        {withInput(`{"type":"object","properties":{"params":{"$ref":"#/$defs/p"}},"additionalProperties":false,"$defs":{"p":{"type":"object","properties":{"expand":{"type":"array"}},"additionalProperties":false}}}`), ClassMoney},
		"expand behind if/then":     {withInput(`{"type":"object","properties":{"charge":{"type":"string"}},"additionalProperties":false,"if":{"required":["charge"]},"then":{"properties":{"expand":{"type":"array"}}}}`), ClassMoney},
		"expand in prefixItems":     {withInput(`{"type":"object","properties":{"rows":{"type":"array","prefixItems":[{"type":"object","properties":{"expand":{"type":"array"}}}]}},"additionalProperties":false}`), ClassMoney},
		"expand in a tuple's items": {withInput(`{"type":"object","properties":{"rows":{"type":"array","items":[{"type":"object","properties":{"expand":{"type":"array"}},"additionalProperties":false}]}},"additionalProperties":false}`), ClassMoney},
		"expand in a default":       {withInput(`{"type":"object","properties":{"params":{"type":"object","properties":{},"additionalProperties":false,"default":{"expand":["charge"]}}},"additionalProperties":false}`), ClassMoney},
		"anyOf not a list":          {withInput(`{"type":"object","properties":{"charge":{"type":"string"}},"additionalProperties":false,"anyOf":{"properties":{"expand":{}}}}`), ClassMoney},
		"described and bounded":     {withInput(`{"type":"object","title":"refunds","description":"one charge's refunds","properties":{"charge":{"type":"string","minLength":1,"maxLength":64,"pattern":"^ch_"},"limit":{"type":"integer","minimum":1,"maximum":100,"default":10}},"required":["charge"],"additionalProperties":false}`), ClassRead},
		"not read-only":             {func() Tool { t := stripeRead("GetRefunds"); t.ReadOnly = false; return t }(), ClassMoney},
		"destructive":               {func() Tool { t := stripeRead("GetRefunds"); t.DestructiveHint = true; return t }(), ClassMoney},
		"money marked":              {func() Tool { t := stripeRead("GetRefunds"); t.Money = true; return t }(), ClassMoney},
		"renamed tool": {func() Tool {
			t := stripeRead("GetRefunds")
			t.UpstreamTool = "stripe_api_get"
			return t
		}(), ClassMoney},
		"another app": {func() Tool { t := stripeRead("GetRefunds"); t.App = "kiff-eval-desk"; return t }(), ClassMoney},
		"no app":      {func() Tool { t := stripeRead("GetRefunds"); t.App = ""; return t }(), ClassMoney},
		"control": {func() Tool {
			t := stripeRead("GetRefunds")
			t.Control, t.UpstreamURL = true, "https://control.example/mcp"
			return t
		}(), ClassMoney},
		"case of op": {stripeRead("getRefunds"), ClassMoney},
	} {
		if got := c.tool.Class(); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// A call that sends a held argument (expand), by any spelling, or any
// argument its grant doesn't name, to a reviewed read is classed as if there
// were no row: money for the refunds list, whose charge would come back whole.
func TestAReviewedReadCallThatSendsExpandIsntTheRead(t *testing.T) {
	tl := stripeRead("GetRefunds")
	if c, _ := tl.CallClass(map[string]any{"charge": "ch_1"}); c != ClassRead {
		t.Fatalf("plain call: %s", c)
	}
	for _, args := range []map[string]any{
		{"charge": "ch_1", "expand": []any{"customer"}},
		{"charge": "ch_1", "params": map[string]any{"Expand": []any{"customer"}}},
		{"charge": "ch_1", "expand[]": []any{"charge"}},
		{"charge": "ch_1", "params": map[string]any{"expand[0]": "charge"}},
		{"charge": "ch_1", "include": "charge"},
		{"charge": "ch_1", "Stripe_Api_Operation_Id": "GetChargesCharge"},
		{"charge": "ch_1", "stripe_api_operation_id[]": "GetChargesCharge"},
		{"charge": "ch_1", "LiveMode": true},
		{"charge": "ch_1", "livemode[]": true},
		{"charge": "ch_1", "livemode%5B%5D": true},
		{"charge": "ch_1", "livemode%255B%255D": true},
		{"charge": "ch_1", "+livemode+": true},
		{"charge": "ch_1", "expand%5B%5D": []any{"charge"}},
		{"charge": "ch_1", "params": map[string]any{"%2Bexpand%255B0%255D": "charge"}},
		{"charge": "ch_1", "rows": []any{map[string]any{"customer": "cus_1"}}},
	} {
		if c, _ := tl.CallClass(args); c != ClassMoney {
			t.Errorf("%v: %s, want money", args, c)
		}
	}
	// The fixed operation sent back as the grant fixes it is named.
	if c, _ := tl.CallClass(map[string]any{"charge": "ch_1", "stripe_api_operation_id": "GetRefunds"}); c != ClassRead {
		t.Errorf("the fixed operation: %s", c)
	}
	// Sent empty (null) it asks for nothing more.
	if c, _ := tl.CallClass(map[string]any{"charge": "ch_1", "expand": nil}); c != ClassRead {
		t.Errorf("expand null: %s", c)
	}
}
