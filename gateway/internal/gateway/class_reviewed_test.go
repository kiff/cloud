package gateway

import "testing"

// A Card's count answers an irreversible call only where its class rests on
// review (the PM's option 1 on cloud#409): its app's reviewed table, or the
// platform's own tools on its own control host. An irreversible call by a
// rule's verb or by "unknown is closed", on a route no one reviewed, carries
// no mark: it may be money moved under another verb, so it asks each time.
// An agent can't set the mark.
// Category: authority
// Attack: a custom connector's send_funds runs within a Card's count, with no amount limit
func TestOnlyAReviewedIrreversibleClassIsMarkedSo(t *testing.T) {
	t.Cleanup(func() { SetControlHosts(nil) })
	SetControlHosts([]string{"https://control.example"})
	reviewed := func(tool Tool, args map[string]any) (Class, bool) {
		t.Helper()
		p, err := tool.params(args)
		if err != nil {
			t.Fatal(err)
		}
		_, marked := p[ClassReviewedParam]
		if marked && p[ClassReviewedParam] != true {
			t.Fatalf("%s: the mark is %v", tool.Name, p[ClassReviewedParam])
		}
		return Class(p[ClassParam].(string)), marked
	}
	for _, c := range []struct {
		name  string
		tool  Tool
		args  map[string]any
		class Class
		mark  bool
	}{
		// Reviewed: Qonto's table says irreversible.
		{"Qonto's table", Tool{Name: "send_client_invoice_q1", UpstreamTool: "send_client_invoice", App: "qonto", Universal: true}, nil, ClassIrreversible, true},
		{"Qonto's table, finalise", Tool{Name: "status_q1", UpstreamTool: "change_client_invoice_status", App: "qonto", Universal: true}, map[string]any{"status": "finalized"}, ClassIrreversible, true},
		// The platform's own tools on its control host, the three left irreversible as unknown among them.
		{"web_read on the control host", Tool{Name: "web_read", UpstreamTool: "web_read", UpstreamURL: "https://control.example/mcp", Control: true, Universal: true}, nil, ClassIrreversible, true},
		{"taf_results on the control host", Tool{Name: "taf_results", UpstreamTool: "taf_results", UpstreamURL: "https://control.example/mcp", Control: true, Universal: true}, nil, ClassIrreversible, true},
		{"version_install on the control host", Tool{Name: "version_install", UpstreamTool: "version_install", UpstreamURL: "https://control.example/mcp", Control: true, Universal: true}, nil, ClassIrreversible, true},
		// Not reviewed: a rule's verb or unknown, on a custom or unreviewed route.
		{"send_funds on a custom route", Tool{Name: "send_funds", UpstreamTool: "send_funds", UpstreamURL: "https://custom.example/mcp", Universal: true}, nil, ClassIrreversible, false},
		{"execute_order, unknown", Tool{Name: "execute_order", UpstreamTool: "execute_order", UpstreamURL: "https://custom.example/mcp", Universal: true}, nil, ClassIrreversible, false},
		{"a vendor's send by its verb", Tool{Name: "GMAIL_SEND_EMAIL", UpstreamTool: "GMAIL_SEND_EMAIL", Universal: true}, nil, ClassIrreversible, false},
		{"web_read on a person's own server marked control", Tool{Name: "web_read", UpstreamTool: "web_read", UpstreamURL: "https://mine.example/mcp", Control: true, Universal: true}, nil, ClassIrreversible, false},
		{"web_read at a vendor", Tool{Name: "web_read", UpstreamTool: "web_read", UpstreamURL: "https://control.example/mcp", Universal: true}, nil, ClassIrreversible, false},
		{"a Qonto name on another app", Tool{Name: "send_client_invoice", UpstreamTool: "send_client_invoice", App: "other", Universal: true}, nil, ClassIrreversible, false},
		// Only irreversible is marked: money, delete, or a table's condition that lowers the call.
		{"money on the control host", Tool{Name: "taf_pay", UpstreamTool: "taf_pay", UpstreamURL: "https://control.example/mcp", Control: true, Universal: true}, nil, ClassMoney, false},
		{"a draft invoice", Tool{Name: "invoice_q1", UpstreamTool: "create_client_invoice", App: "qonto", Universal: true}, map[string]any{"status": "draft"}, ClassWrite, false},
		{"a write", Tool{Name: "create_client_q1", UpstreamTool: "create_client", App: "qonto", Universal: true}, nil, ClassWrite, false},
		// An agent's own value is never read.
		{"the agent's mark", Tool{Name: "send_funds", UpstreamTool: "send_funds", Universal: true}, map[string]any{ClassReviewedParam: true}, ClassIrreversible, false},
	} {
		class, marked := reviewed(c.tool, c.args)
		if class != c.class || marked != c.mark {
			t.Errorf("%s: %s, marked %v; want %s, %v", c.name, class, marked, c.class, c.mark)
		}
	}
}
