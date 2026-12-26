package gateway

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/kiff/cloud/gateway/internal/invocation"
)

// setupDetails is Setup's own read of an operation's fields, as planque's grant serves it: Stripe's
// stripe_api_details, taking the operation it describes, the account and the mode, with op fixed when op isn't "".
func setupDetails(op string) Tool {
	fixed := `{"livemode":false}`
	if op != "" {
		fixed = `{"stripe_api_operation_id":"` + op + `","livemode":false}`
	}
	return asPlanqueGrant(Tool{Name: "stripe_api_details", App: "stripe", UpstreamTool: "stripe_api_details", ReadOnly: true,
		FixedArgs: json.RawMessage(fixed),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},` +
			`"stripe_context":{"type":"string"},"livemode":{"type":"boolean"}},"required":["stripe_api_operation_id"],"additionalProperties":false}`)})
}

// Invariant: a vendor's describing tool a reviewed row names (stripe_api_details, on Stripe's server) is a read
// whatever operation it names, pinned or asked on the call: it answers the operation's parameters, never its data, so
// the operation's words (a charge, a refund) never raise it, and it asks nothing. Only that exact tool on that app,
// read-only, with nothing settable outside the row's arguments
// Category: money and sends
// Attack: Setup's own read of a charge's fields is refused as closed (irreversible unpinned, money pinned to a
// charge), so Coach asks for the app's connection again and the owner approves the app twice (Setup Eval run 13);
// or the row lowers a renamed tool, another app's, or a grant that can send more than the operation, account and mode
func TestTheDetailsReadIsAReadWhateverOperationItNames(t *testing.T) {
	besidePlanque(t)
	for _, op := range []string{"", "GetChargesCharge", "PostRefunds", "GetRefunds"} {
		tool := setupDetails(op)
		if c, by := tool.ClassBy(); c != ClassRead || by != "" {
			t.Errorf("details of %q: %s (%q), want read", op, c, by)
		}
		if tool.handsOut() || tool.ownerAsk() != "" {
			t.Errorf("details of %q: hands out %v, asks %q; want neither", op, tool.handsOut(), tool.ownerAsk())
		}
		// A call that names the operation, the account and the mode stays the read.
		if c, _, _ := tool.callClassMarkedBy(map[string]any{"stripe_api_operation_id": "GetChargesCharge", "stripe_context": "acct_1", "livemode": false}, nil); c != ClassRead {
			t.Errorf("details of %q, a call with its own arguments: %s, want read", op, c)
		}
		// A call that sends anything else is classed as if there were no row.
		if c, _, _ := tool.callClassMarkedBy(map[string]any{"stripe_api_operation_id": "GetChargesCharge", "expand": []any{"balance_transaction"}}, nil); c == ClassRead {
			t.Errorf("details of %q, a call that sends expand: read, want it classed as without the row", op)
		}
	}

	off := func(change func(*Tool)) Tool {
		tool := setupDetails("GetChargesCharge")
		change(&tool)
		return tool
	}
	for name, tool := range map[string]Tool{
		"another app":   off(func(t *Tool) { t.App = "kiff-eval-desk" }),
		"renamed":       off(func(t *Tool) { t.UpstreamTool, t.Name = "stripe_api_describe", "stripe_api_describe" }),
		"not read-only": off(func(t *Tool) { t.ReadOnly = false }),
		"money marked":  off(func(t *Tool) { t.Money = true }),
		"destructive":   off(func(t *Tool) { t.DestructiveHint = true }),
		"another argument": off(func(t *Tool) {
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},"parameters":{"type":"object"}},"additionalProperties":false}`)
		}),
		"an input that can't be read whole": off(func(t *Tool) {
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"}},"$ref":"#/other"}`)
		}),
		"a fixed argument outside the row": off(func(t *Tool) {
			t.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":"GetChargesCharge","parameters":{"id":"ch_1"}}`)
		}),
	} {
		if c, _ := tool.ClassBy(); c == ClassRead {
			t.Errorf("%s: read, want it classed as without the row", name)
		}
	}

	// The control server's tool of the same name is never the vendor's describer, read-only or not: the row is
	// checked on the classed tool, where Control means on the account's own control server.
	described := setupDetails("GetChargesCharge").classedTool()
	if !reviewedDescriber(described) {
		t.Fatal("the details read isn't its app's describer")
	}
	described.Control = true
	if reviewedDescriber(described) {
		t.Error("the control server's tool is its app's describer, want never")
	}

	// The broad read beside it keeps its own rows: pinned to a charge on planque's grant it's a read by its
	// reviewed operation row, and pinned to an operation nobody read as a look (the Checkout Sessions) it isn't lowered
	// by the describer's.
	if c, _ := pinnedCharge("GetChargesCharge").ClassBy(); c != ClassRead {
		t.Errorf("the pinned charge read: %s, want read", c)
	}
	if c, _ := pinnedCharge("GetCheckoutSessions").ClassBy(); c == ClassRead {
		t.Error("stripe_api_read pinned to GetCheckoutSessions: read, want it classed as without a row")
	}
}

// Invariant: the describing row holds on the tool as a planque grant registers it: Stripe's own input, which doesn't say it takes
// nothing else, with the one argument KIFF sets itself; and a call that sends anything beside the row's three isn't that read
// Category: money and sends
// Attack: the row holds only on an input written for its test, so a person is told that KIFF doesn't know what a look at Stripe's
// fields does, and signs a Card that opens nothing; or, held on an open input, a call sends more through it than the row's three
func TestTheDescriberRowHoldsOnWhatIsRegistered(t *testing.T) {
	besidePlanque(t)
	// Every kept definition of it, keyword for keyword: only its descriptions are ours.
	const input = `{"type":"object","required":["stripe_api_operation_id","stripe_context","livemode","planque_op"],"properties":{` +
		`"livemode":{"type":"boolean","description":"d","x-mcp-header":"LiveMode"},"planque_op":{"type":"string","description":"d"},` +
		`"stripe_api_operation_id":{"type":"string","description":"d"},"stripe_context":{"type":"string","description":"d","x-mcp-header":"StripeContext"}}%s}`
	for name, more := range map[string]string{"as Stripe writes it": "", "closed": `,"additionalProperties":false`} {
		tool := asPlanqueGrant(Tool{Name: "stripe_api_details_abcd", App: "stripe", UpstreamTool: "stripe_api_details_abcd", VendorTool: "stripe_api_details",
			ReadOnly: true, IdempotencyArg: "planque_op", InputSchema: json.RawMessage(fmt.Sprintf(input, more))})
		if r := tool.ClassRecord(); r.Class != string(ClassRead) || r.Floor != string(ClassRead) || r.Unknown {
			t.Errorf("%s: kept as %s, floor %s, unknown %v; want a read that's known", name, r.Class, r.Floor, r.Unknown)
		}
		if tool.ownerAsk() != "" {
			t.Errorf("%s: asks %q", name, tool.ownerAsk())
		}
		for call, c := range map[string]struct {
			args map[string]any
			read bool
		}{
			"its three":              {map[string]any{"stripe_api_operation_id": "PostPaymentLinks", "stripe_context": "acct_1", "livemode": false}, true},
			"expand":                 {map[string]any{"stripe_api_operation_id": "PostPaymentLinks", "expand": []any{"x"}}, false},
			"the operation's fields": {map[string]any{"stripe_api_operation_id": "PostRefunds", "parameters": map[string]any{"charge": "ch_1"}}, false},
			"the one KIFF sets":      {map[string]any{"stripe_api_operation_id": "PostRefunds", "planque_op": "op_1"}, false},
			"one spelled otherwise":  {map[string]any{"stripe_api_operation_id": "PostRefunds", "Livemode": true}, false},
			"one inside an object":   {map[string]any{"stripe_api_operation_id": "PostRefunds", "stripe_context": map[string]any{"livemode": true}}, false},
			"one inside a list":      {map[string]any{"stripe_api_operation_id": []any{"PostRefunds", map[string]any{"expand": "x"}}}, false},
			"one deep inside":        {map[string]any{"stripe_api_operation_id": "PostRefunds", "stripe_context": []any{map[string]any{"a": map[string]any{"expand": "x"}}}}, false},
		} {
			if got, _, _ := tool.callClassMarkedBy(c.args, nil); (got == ClassRead) != c.read {
				t.Errorf("%s, a call with %s: %s, want a read: %v", name, call, got, c.read)
			}
		}
		// What a taf writes in KIFF's own argument goes nowhere: KIFF's value takes its place.
		sent := forwardArgs(tool, invocation.Invocation{Key: "inv_1", Arguments: json.RawMessage(`{"stripe_api_operation_id":"PostRefunds","planque_op":"op_theirs"}`)})
		if string(sent) != `{"planque_op":"inv_1","stripe_api_operation_id":"PostRefunds"}` {
			t.Errorf("%s: %s went out", name, sent)
		}
	}
}

// Invariant: a keyword on an argument is passed over only where its specification says that it lets nothing more be set: MCP's
// x-mcp-header, a header's name on one text, whole number, or yes or no. Any other keeps the row closed
// Category: money and sends
// Attack: a keyword nobody has read lets a call set an argument the row doesn't name; or something else hides under a name that
// was read
func TestAKeywordNobodyReadKeepsTheRowClosed(t *testing.T) {
	besidePlanque(t)
	for name, c := range map[string]struct {
		field string
		read  bool
	}{
		"a copy to a header":        {`{"type":"string","x-mcp-header":"StripeContext"}`, true},
		"no keyword":                {`{"type":"string"}`, true},
		"one nobody knows":          {`{"type":"string","x-stripe-header":"StripeContext"}`, false},
		"the same, spelled apart":   {`{"type":"string","X-MCP-Header":"StripeContext"}`, false},
		"a reference":               {`{"$ref":"#/$defs/a"}`, false},
		"a header with no name":     {`{"type":"string","x-mcp-header":""}`, false},
		"a header's name and more":  {`{"type":"string","x-mcp-header":"A: b"}`, false},
		"fields under that name":    {`{"type":"string","x-mcp-header":{"properties":{"expand":{}}}}`, false},
		"on an argument with parts": {`{"type":"object","additionalProperties":false,"x-mcp-header":"StripeContext"}`, false},
		"on a list":                 {`{"type":"array","x-mcp-header":"StripeContext"}`, false},
		"on one of no said type":    {`{"x-mcp-header":"StripeContext"}`, false},
	} {
		tool := setupDetails("")
		tool.InputSchema = json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},"stripe_context":` + c.field + `}}`)
		if r := tool.ClassRecord(); (r.Class == string(ClassRead) && !r.Unknown) != c.read {
			t.Errorf("%s: kept as %s, unknown %v; want a known read: %v", name, r.Class, r.Unknown, c.read)
		}
	}
}

// Invariant: a reviewed read of one operation stays a read when its agent sends the argument KIFF sets itself: that value goes
// nowhere, KIFF's takes its place
// Category: money and sends
// Attack: a taf that writes something there has its list of refunds closed as money, and its person is asked to open what only reads
func TestAReviewedReadStandsWithKIFFsOwnArgumentSent(t *testing.T) {
	besidePlanque(t)
	tool := pinnedCharge("GetChargesCharge")
	tool.IdempotencyArg = "planque_op"
	tool.InputSchema = json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"planque_op":{"type":"string"}},"required":["id"],"additionalProperties":false}`)
	for name, args := range map[string]map[string]any{
		"as a taf calls it":     {"id": "ch_1"},
		"with KIFF's own there": {"id": "ch_1", "planque_op": "op_theirs"},
	} {
		p, err := tool.params(args)
		if err != nil || p[ClassParam] != string(ClassRead) {
			t.Errorf("%s: %v %v, want a read", name, p[ClassParam], err)
		}
	}
}

// Invariant: a describing row that isn't one stops the gateway: no tool, no arguments, an argument that isn't a
// plain lower-case name, no why, or a tool whose name may write
// Category: money and sends
// Attack: a table lowers a writing tool to read by calling it a describer
func TestADescriberRowThatIsntOneIsRefused(t *testing.T) {
	good := describerRow{Tool: "stripe_api_details", Arguments: []string{"stripe_api_operation_id"}, Why: "answers parameters"}
	if msg := good.fault(); msg != "" {
		t.Fatalf("a good row: %s", msg)
	}
	for name, d := range map[string]describerRow{
		"no tool":         {Arguments: good.Arguments, Why: good.Why},
		"no arguments":    {Tool: good.Tool, Why: good.Why},
		"no why":          {Tool: good.Tool, Arguments: good.Arguments},
		"a dotted arg":    {Tool: good.Tool, Arguments: []string{"parameters.id"}, Why: good.Why},
		"an upper arg":    {Tool: good.Tool, Arguments: []string{"Livemode"}, Why: good.Why},
		"a writing tool":  {Tool: "stripe_api_write", Arguments: good.Arguments, Why: good.Why},
		"a creating tool": {Tool: "create_details", Arguments: good.Arguments, Why: good.Why},
	} {
		if d.fault() == "" {
			t.Errorf("%s: no fault", name)
		}
	}
}

// A reviewed row that holds on none of the connected tools it names is told by its name; one that holds on any, and one that
// names none that's connected, say nothing.
func TestARowThatHoldsOnNothingSaysSo(t *testing.T) {
	besidePlanque(t)
	unread := setupDetails("")
	unread.InputSchema = json.RawMessage(`{"$ref":"#/other"}`)
	other := unread
	other.UpstreamTool, other.Name, other.App = "list_things", "list_things", "acme"
	for name, c := range map[string]struct {
		tools []Tool
		want  string
	}{
		"holds on none":           {[]Tool{unread, unread, pinnedCharge("GetChargesCharge")}, "[stripe stripe_api_details]"},
		"holds on one of two":     {[]Tool{unread, setupDetails("")}, "[]"},
		"names nothing connected": {[]Tool{other}, "[]"},
	} {
		r := rowsHeld{}
		r.count(c.tools)
		if got := fmt.Sprint(r.nowhere()); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
