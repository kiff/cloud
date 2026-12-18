package gateway

import (
	"encoding/json"
	"testing"
)

// setupDetails is Setup's own read of an operation's fields, as planque's grant serves it: stripe_api_details on
// app, taking the operation it describes, the account and the mode, with op fixed when op isn't "".
func setupDetails(app, op string) Tool {
	fixed := `{"livemode":false}`
	if op != "" {
		fixed = `{"stripe_api_operation_id":"` + op + `","livemode":false}`
	}
	return asPlanqueGrant(Tool{Name: "stripe_api_details", App: app, UpstreamTool: "stripe_api_details", ReadOnly: true,
		FixedArgs: json.RawMessage(fixed),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},` +
			`"stripe_context":{"type":"string"},"livemode":{"type":"boolean"}},"required":["stripe_api_operation_id"],"additionalProperties":false}`)})
}

// Invariant: a vendor's describing tool a reviewed row names (stripe_api_details, on Stripe's server and on the
// Eval's payments server) is a read whatever operation it names, pinned or asked on the call: it answers the
// operation's parameters, never its data, so the operation's words (a charge, a refund) never raise it, and it
// asks nothing. Only that exact tool on those apps, read-only, with nothing settable outside the row's arguments
// Category: money and sends
// Attack: Setup's own read of a charge's fields is refused as closed (irreversible unpinned, money pinned to a
// charge), so Coach asks for the app's connection again and the owner approves the app twice (Setup Eval run 13);
// or the row lowers a renamed tool, another app's, or a grant that can send more than the operation, account and mode
func TestTheDetailsReadIsAReadWhateverOperationItNames(t *testing.T) {
	besidePlanque(t)
	for _, app := range []string{"stripe", "kiff-eval-payments"} {
		for _, op := range []string{"", "GetChargesCharge", "PostRefunds", "GetRefunds"} {
			tool := setupDetails(app, op)
			if c, by := tool.ClassBy(); c != ClassRead || by != "" {
				t.Errorf("%s, details of %q: %s (%q), want read", app, op, c, by)
			}
			if tool.handsOut() || tool.ownerAsk() != "" {
				t.Errorf("%s, details of %q: hands out %v, asks %q; want neither", app, op, tool.handsOut(), tool.ownerAsk())
			}
			// A call that names the operation, the account and the mode stays the read.
			if c, _, _ := tool.callClassMarkedBy(map[string]any{"stripe_api_operation_id": "GetChargesCharge", "stripe_context": "acct_1", "livemode": false}, nil); c != ClassRead {
				t.Errorf("%s, details of %q, a call with its own arguments: %s, want read", app, op, c)
			}
			// A call that sends anything else is classed as if there were no row.
			if c, _, _ := tool.callClassMarkedBy(map[string]any{"stripe_api_operation_id": "GetChargesCharge", "expand": []any{"balance_transaction"}}, nil); c == ClassRead {
				t.Errorf("%s, details of %q, a call that sends expand: read, want it classed as without the row", app, op)
			}
		}
	}

	off := func(change func(*Tool)) Tool {
		tool := setupDetails("kiff-eval-payments", "GetChargesCharge")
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
		"open input": off(func(t *Tool) {
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"}}}`)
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
	described := setupDetails("kiff-eval-payments", "GetChargesCharge").classedTool()
	if !reviewedDescriber(described) {
		t.Fatal("the details read isn't its app's describer")
	}
	described.Control = true
	if reviewedDescriber(described) {
		t.Error("the control server's tool is its app's describer, want never")
	}

	// The broad read beside it keeps its own rows: pinned to a charge on planque's grant it's a read by its
	// reviewed operation row, and pinned to an operation no row names (the charges list) it isn't lowered by the
	// describer's.
	if c, _ := pinnedCharge("GetChargesCharge").ClassBy(); c != ClassRead {
		t.Errorf("the pinned charge read: %s, want read", c)
	}
	if c, _ := pinnedCharge("GetCharges").ClassBy(); c == ClassRead {
		t.Error("stripe_api_read pinned to GetCharges: read, want it classed as without a row")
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
