package gateway

import (
	"encoding/json"
	"testing"
)

// A pinned operation with a letter outside ASCII is no reviewed operation's
// spelling, but a vendor that folds Unicode case or applies NFKC may run it
// as one. The read path never lowers it to a read with no ask: it is
// unknown, or it asks as its twin does.
func pinnedNeverLowered(t *testing.T, op string) {
	t.Helper()
	pin := Tool{Name: "r_x1", App: "stripe", UpstreamTool: "stripe_api_read", ReadOnly: true, Universal: true,
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":` + func() string { b, _ := json.Marshal(op); return string(b) }() + `,"livemode":false}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":false}`)}
	if c, _ := pin.ClassBy(); c == ClassRead && pin.ownerAsk() == "" {
		t.Errorf("stripe_api_read pinned to %q reads with no ask", op)
	}
}

func TestAPinnedReadWithADotlessIIsNeverLowered(t *testing.T) { pinnedNeverLowered(t, "GetInvoıces") }

func TestAPinnedReadWithALongSIsNeverLowered(t *testing.T) { pinnedNeverLowered(t, "GetInvoiceſ") }

func TestAPinnedReadWithAFullwidthLetterIsNeverLowered(t *testing.T) {
	pinnedNeverLowered(t, "GetＩnvoices")
}

func TestAPinnedReadWithACyrillicLetterIsNeverLowered(t *testing.T) {
	pinnedNeverLowered(t, "GetInvoicеs")
}
