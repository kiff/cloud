package gateway_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// A call to a planque connection that doesn't fit its stored schema is refused
// as invalid params, and nothing is decided, drawn or sent: the owner is never
// asked about a call the tool would refuse. The log says which argument, and
// never what was in it, nor a name that isn't one. The same arguments off planque go on as before.
// Category: authority
// Attack: a taf sends a browse_act step the tool can't run (its field's words in option, no label), or a mail with a subject its connection doesn't take, so the owner approves a card that shows the wrong words
// Refused: invalid params before any decision or hold
func TestACallThatDoesntFitItsSchemaIsRefusedBeforeTheHold(t *testing.T) {
	const planque = "https://planque.example"
	schema := json.RawMessage(`{"type":"object","required":["url","steps"],"properties":{"url":{"type":"string"},` +
		`"steps":{"type":"array","items":{"type":"object","oneOf":[` +
		`{"type":"object","required":["fill","label"],"additionalProperties":false,"properties":{"fill":{"type":"string"},"value":{"type":"string"},"label":{"type":"string"}}},` +
		`{"type":"object","required":["click","label"],"additionalProperties":false,"properties":{"click":{"type":"string"},"label":{"type":"string"}}}]}}}}`)
	browser := gateway.Tool{Name: "browse_act", Description: "Fill in and click on a page", InputSchema: schema, UpstreamTool: "browse_act",
		Mode: gateway.ModeRelay, UpstreamURL: planque + "/mcp/t1/grt_1"}
	browser.Audience = browser.UpstreamURL
	other := browser
	other.Name, other.UpstreamTool = "browse_like", "browse_like"
	other.UpstreamURL, other.Audience = "https://relay.customer.example/mcp/t1/grt_1", "https://relay.customer.example/mcp/t1/grt_1"
	step := map[string]any{"url": "https://www.httpbin.org/forms/post", "steps": []any{map[string]any{"fill": "f1", "value": "Test", "option": "Customer name:"}}}
	mail := gateway.Tool{Name: "send_mail", Description: "Send a mail", UpstreamTool: "OUTLOOK_SEND_EMAIL", Mode: gateway.ModeRelay,
		InputSchema: json.RawMessage(`{"type":"object","required":["body"],"properties":{"body":{"type":"string"}},"additionalProperties":false}`),
		UpstreamURL: browser.UpstreamURL, Audience: browser.UpstreamURL}
	elsewhere := mail
	elsewhere.UpstreamURL, elsewhere.Audience = other.UpstreamURL, other.Audience
	// A Stripe step narrowed to the coupon it takes: its Card says nothing of letting anybody in, since no call of it can ask for that.
	narrowed := gateway.Tool{Name: "keep_subscription", Description: "Keep it, with the coupon", UpstreamTool: "stripe_api_write", VendorTool: "stripe_api_write", App: "stripe", Mode: gateway.ModeRelay,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"discounts":{"type":"array","items":{"type":"object","properties":{"coupon":{"type":"string"}}}}},"additionalProperties":false}`),
		UpstreamURL: browser.UpstreamURL, Audience: browser.UpstreamURL}
	titled := map[string]any{"body": "This check arrived.", "subject": "Second mail check"}
	keyed := "sk_live" + "_somebodysOwnKey0123456789"

	for i, c := range []struct {
		name string
		tool gateway.Tool
		args map[string]any
		why  string // "": not refused for its shape
	}{
		{"planque's browser tool", browser, step, "arguments.steps.1"},
		{"the same off planque", other, step, ""},
		{"a mail with a subject its connection doesn't take", mail, titled, "arguments has subject, which it doesn't take"},
		{"a key written as an argument's name", mail, map[string]any{"body": "This check arrived.", keyed: true}, "which it doesn't take"},
		{"the same mail off planque", elsewhere, titled, ""},
		{"a narrowed step that asks for a secret", narrowed, map[string]any{"id": "sub_1", "expand": []any{"payload"}}, "arguments has expand, which it doesn't take"},
		{"the same, inside what it takes", narrowed, map[string]any{"id": "sub_1", "discounts": []any{map[string]any{"coupon": "c1", "expand[]": "payload"}}}, "arguments.discounts has (not a name), which it doesn't list"},
		{"a narrowed step that fits", narrowed, map[string]any{"id": "sub_1", "discounts": []any{map[string]any{"coupon": "c1"}}}, ""},
		{"a mail that fits", mail, map[string]any{"body": "This check arrived."}, ""},
	} {
		r := newRig(t)
		var log bytes.Buffer
		r.gw.Logger = slog.New(slog.NewTextHandler(&log, nil))
		r.gw.Relays = []string{planque + "/"}
		r.gw.Catalog = catalog{c.tool}
		args := maps.Clone(c.args)
		args[gateway.OperationArg] = fmt.Sprintf("op-schema-%d", i)
		_, out := r.rpc(t, "agent-key", "tools/call", map[string]any{"name": c.tool.Name, "arguments": args})
		e, _ := out["error"].(map[string]any)
		message := fmt.Sprint(e["message"])
		refused := e != nil && e["code"] == float64(-32602) && strings.Contains(message, "the arguments don't fit the tool's schema: ")
		if refused != (c.why != "") || !strings.Contains(message, c.why) && refused {
			t.Fatalf("%s: want %q (%v)", c.name, c.why, out)
		}
		if refused && (len(r.tool.calls) != 0 || len(r.api.drawn) != 0) {
			t.Fatalf("%s: refused, but sent %d calls and drew %v", c.name, len(r.tool.calls), r.api.drawn)
		}
		if said := strings.Contains(log.String(), "gateway_schema_refused"); said != refused || refused && !strings.Contains(log.String(), c.why) {
			t.Errorf("%s: the log says: %s", c.name, log.String())
		}
		if strings.Contains(log.String(), "Second mail check") || strings.Contains(log.String(), "Customer name:") || strings.Contains(log.String(), keyed) {
			t.Errorf("%s: the log holds what an argument carried: %s", c.name, log.String())
		}
	}
}
