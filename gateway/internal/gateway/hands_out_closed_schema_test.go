package gateway

import (
	"encoding/json"
	"testing"
)

// Invariant: a tool whose app has a hands_out_when rule may hand out access whatever its input schema lists, closed or not: a call may send an argument the schema doesn't list, since a tool is held to its schema on a planque connection alone, and that call asks its owner
// Category: authority
// Attack: a mail read whose schema lists only message_id, closed, is recorded as never handing out, so KIFF serves its gate as within limits; the agent then sends select naming downloadUrl and gets a bearer link the person never saw asked for
// Refused: MayHandOut is true for the closed schema, and the call that sends the unlisted select is classed irreversible at least
func TestAClosedSchemaDoesNotKeepACallFromHandingOut(t *testing.T) {
	closed := Tool{Name: "mail_closed", UpstreamTool: "OUTLOOK_GET_MESSAGE", VendorTool: "OUTLOOK_GET_MESSAGE", App: "outlook",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"message_id":{"type":"string"}},"additionalProperties":false}`)}
	if !closed.MayHandOut() {
		t.Fatal("a closed schema recorded as never handing out")
	}
	c, _, _ := closed.CallClassBy(map[string]any{"message_id": "m1", "select": "id,downloadUrl"})
	if c.rank() < ClassIrreversible.rank() {
		t.Fatalf("the unlisted select naming downloadUrl is classed %s, want irreversible at least", c)
	}
	// A tool of an app with no rule hands out nothing by its arguments.
	if (Tool{Name: "notes", UpstreamTool: "update_note"}).MayHandOut() {
		t.Error("a tool with no app and no hands-out row may hand out")
	}
}
