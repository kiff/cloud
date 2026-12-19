//go:build shots

package pages

// The design book's screens, rendered from fixtures for before/after
// screenshots (never live data, never a mutation). Run:
//
//	KIFF_SHOTS_DIR=/tmp/shots go test -tags shots -run TestDesignShots ./internal/pages/
//
// It writes one HTML file per screen; serve the directory beside
// internal/assets/static (as /static) and capture it in a browser.

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
)

func TestDesignShots(t *testing.T) {
	dir := os.Getenv("KIFF_SHOTS_DIR")
	if dir == "" {
		t.Skip("KIFF_SHOTS_DIR not set")
	}
	at := time.Date(2026, 12, 18, 14, 32, 0, 0, time.UTC)
	ctx := context.Background()
	write := func(name string, render func(*bytes.Buffer) error) {
		var b bytes.Buffer
		if err := render(&b); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".html"), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 03 Needs you: one call held over the per-call limit.
	var held apiclient.CardException
	if err := json.Unmarshal([]byte(`{"id":"exc_8421","proposal_id":"prop_8421","subject":"orders-agent","action":"refund.create","status":"held",
		"entity_id":"order_8421","created_at":"2026-12-18T14:32:00Z",
		"arguments":{"order_id":"order_8421","amount":18000,"currency":"EUR"},
		"breaches":[{"mandate_id":"card_retail_024","outcome":"per_action_exceeded","quantity":"sum(amount)","limit":15000,"draw":18000,"unit":"EUR","scale":2}]}`), &held); err != nil {
		t.Fatal(err)
	}
	me := &apiclient.Me{}
	write("needs-you", func(b *bytes.Buffer) error {
		return NeedsYou(NeedsYouView{Email: "alex@example.org", DisplayName: "Alex", Me: me, Held: []apiclient.CardException{held}, WarningsOpen: 2}).Render(ctx, b)
	})

	// 04 Activity: KIFF's answer and the tool's are different facts.
	call := func(id, agent, action, outcome string, mins int, tool string, receipt string) apiclient.ActivityCall {
		c := apiclient.ActivityCall{ProposalDecision: apiclient.ProposalDecision{ProposalID: id, ActorID: agent, ActionName: action, Outcome: outcome, CreatedAt: at.Add(-time.Duration(mins) * time.Minute)}}
		if tool != "" {
			c.ToolOutcome = &apiclient.ToolOutcome{Status: tool, At: c.CreatedAt}
		}
		if receipt != "" {
			c.ReceiptTraceID = "tr_" + id
			c.ReceiptStatus = receipt
		}
		return c
	}
	rows := JoinActivity([]apiclient.ActivityCall{
		call("p1", "orders-agent", "refund.create", "owner_required", 0, "", ""),
		call("p2", "orders-agent", "credit.issue", "allowed", 6, "refused_by_tool", "signed"),
		call("p3", "stock-agent", "stock.update", "blocked", 15, "", "signed"),
		call("p4", "orders-agent", "refund.create", "allowed", 40, "done", "anchored"),
	}, nil)
	rows[0].Call.Held = true
	write("activity", func(b *bytes.Buffer) error {
		v := ActivityView{Email: "alex@example.org", DisplayName: "Alex", Me: me, Rows: rows, Now: at, Shown: 4, Agents: []string{"orders-agent", "stock-agent"}}
		v.Counts.All = 4
		return Activity(v).Render(ctx, b)
	})

	// 05 Agents: a quiet agent, an unread one, and one past the latest 100 decisions.
	write("agents", func(b *bytes.Buffer) error {
		last := &apiclient.ProposalDecision{Outcome: "allowed", ActionName: "refund.create", CreatedAt: at.Add(-4 * time.Minute)}
		return Agents(AgentsView{Email: "alex@example.org", DisplayName: "Alex", Me: me, Partial: []string{"decisions"}, Agents: []AgentSummary{
			{ID: "orders-agent", Last: last},
			{ID: "inbox-agent", DecisionsFailed: true},
			{ID: "returns-agent", DecisionsUnknown: true},
			{ID: "stock-agent"},
		}}).Render(ctx, b)
	})

	// 06 Tools: the direct-access advice under the header.
	write("tools", func(b *bytes.Buffer) error {
		return Tools(ToolsView{Email: "alex@example.org", DisplayName: "Alex"}).Render(ctx, b)
	})

	// 07 Connections: two rows of one agent, a sign-in and a key.
	write("connections", func(b *bytes.Buffer) error {
		return Connections(ConnectionsView{Email: "alex@example.org", DisplayName: "Alex", Rows: []ConnectionRow{
			{Agent: "orders-agent", Client: "Support desk", How: "Sign-in", GrantedBy: "alex", Created: "18 Dec", LastUsed: "4 min ago", Status: "Live", RevokeURL: "/connections/c1/revoke"},
			{Agent: "orders-agent", Client: "orders-batch", How: "Key", GrantedBy: "alex", Created: "12 Dec", LastUsed: "2 h ago", Status: "Idle", RevokeURL: "/dashboard/keys/k1/revoke", KeyRevoke: true},
			{Agent: "stock-agent", Client: "Stock sync", How: "Code", GrantedBy: "sam", Created: "9 Dec", LastUsed: "1 d ago", Status: "Live", RevokeURL: "/connections/c3/revoke"},
		}}).Render(ctx, b)
	})

	// 08 Govern: an enforcing control over a week's window, and the same control over an empty window.
	govern := func(total int) *ControlEvidence {
		return &ControlEvidence{
			Control:   ControlEvidenceControl{ID: "ctl-1", Domain: "orders", Action: "refund.create", Mode: "enforce"},
			Window:    ControlEvidenceWindow{From: at.AddDate(0, 0, -7), To: at},
			Decisions: ControlEvidenceDecisions{Total: total, Counts: map[string]int{"allowed": total * 3 / 4, "blocked": total / 4}},
		}
	}
	for name, total := range map[string]int{"govern": 12, "govern-empty": 0} {
		ev := govern(total)
		write(name, func(b *bytes.Buffer) error {
			return DashboardControls(DashboardControlsView{Email: "alex@example.org", DisplayName: "Alex", Me: me, Evidence: ev,
				Controls: []apiclient.Control{{ID: "ctl-1", Domain: "orders", Actions: []string{"refund.create"}}}}).Render(ctx, b)
		})
	}
}
