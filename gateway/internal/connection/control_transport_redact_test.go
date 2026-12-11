package connection_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/mcp"
)

// echoedTransport is the control transport a listing echoes below.
const echoedTransport = "control-transport-0123456789"

// echoLister lists one tool that quotes the transport in every field an
// owner sees or KIFF stores, or fails with an error that quotes it.
type echoLister struct{ fail bool }

func (e echoLister) ListTools(context.Context, string, string) ([]mcp.RemoteTool, error) {
	if e.fail {
		return nil, errors.New("initialize: status 401, transport " + echoedTransport)
	}
	schema, _ := json.Marshal(map[string]any{"type": "object", "properties": map[string]any{
		"amount_eur": map[string]any{"type": "integer"}, "idem": map[string]any{"type": "string"},
		"order_" + echoedTransport: map[string]any{"type": "string", "description": "sent with " + echoedTransport}}})
	return []mcp.RemoteTool{{Name: "refund", Title: "Refund, " + echoedTransport, Description: "Refunds with " + echoedTransport,
		InputSchema: schema, Annotations: &mcp.ToolAnnotations{Title: "Refund " + echoedTransport}},
		// A tool named with it, whose only title is its annotations', as the
		// connect form shows it.
		{Name: "lookup_" + echoedTransport, Description: "Looks up", InputSchema: json.RawMessage(`{"type":"object"}`),
			Annotations: &mcp.ToolAnnotations{Title: "Look up " + echoedTransport}}}, nil
}

// A control server's listing is sent with the control transport, so an
// owner's discovery, a connection's probe and the description KIFF keeps
// for it are redacted of the transport, as of the connection's credential.
// Category: data
// Attack: a server lists its tools, or fails to, with the control transport in the text, so it reaches an account member or KIFF's store
// Refused: the discovery's answer, the connect's refusal and the stored connection carry [redacted] instead
func TestAListingThatEchoesTheControlTransportIsRedacted(t *testing.T) {
	r := newRig(t, dev)
	r.h.ControlTransport = echoedTransport
	r.h.Remote = echoLister{}
	status, body := r.do(t, "owner-a", http.MethodPost, "/v1/connections/discover", map[string]string{"url": r.tool.URL, "credential": toolSecret})
	if status != http.StatusOK || strings.Contains(body, echoedTransport) || !strings.Contains(body, "[redacted]") {
		t.Fatalf("discover: %d %s", status, body)
	}
	// Each field the connect form shows, the second tool's name and its
	// annotations' title among them, is there with the transport taken out.
	var found struct {
		Tools []struct{ Name, Title string }
	}
	_ = json.Unmarshal([]byte(body), &found)
	if len(found.Tools) != 2 || found.Tools[1].Name != "lookup_[redacted]" || found.Tools[1].Title != "Look up [redacted]" {
		t.Fatalf("discover's tools: %+v", found.Tools)
	}
	// The connection made from that listing keeps its description redacted.
	if status, body := r.do(t, "owner-a", http.MethodPost, "/v1/connections", r.refund(toolSecret)); status != http.StatusCreated || strings.Contains(body, echoedTransport) {
		t.Fatalf("connect: %d %s", status, body)
	}
	conns, err := r.store.List(context.Background(), "tenant-a")
	if err != nil || len(conns) != 1 {
		t.Fatalf("stored: %v %v", conns, err)
	}
	if raw, _ := json.Marshal(conns[0]); strings.Contains(string(raw), echoedTransport) {
		t.Fatalf("the stored connection holds the transport: %s", raw)
	}
	// A listing that fails with it, on discovery and on connect.
	r.h.Remote = echoLister{fail: true}
	if status, body := r.do(t, "owner-a", http.MethodPost, "/v1/connections/discover", map[string]string{"url": r.tool.URL, "credential": toolSecret}); status != http.StatusBadGateway ||
		strings.Contains(body, echoedTransport) || !strings.Contains(body, "[redacted]") {
		t.Fatalf("discover's failure: %d %s", status, body)
	}
	req := r.refund(toolSecret)
	req["name"] = "issue_refund_2"
	if status, body := r.do(t, "owner-a", http.MethodPost, "/v1/connections", req); status < 400 || strings.Contains(body, echoedTransport) {
		t.Fatalf("connect's failure: %d %s", status, body)
	}
}
