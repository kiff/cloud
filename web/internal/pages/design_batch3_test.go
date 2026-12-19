package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
)

func renderBook(t *testing.T, render func(*bytes.Buffer) error) string {
	t.Helper()
	var b bytes.Buffer
	if err := render(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Design book page 05: quiet isn't unknown. A row whose decisions couldn't be read carries its own cue, under the
// global warning; a row past the latest 100 decisions keeps its own words with no cue; and a decision's time sits on
// its own line under it. No status text changes.
func TestAgentsTellsAnUnreadRowFromAQuietOne(t *testing.T) {
	last := &apiclient.ProposalDecision{Outcome: "allowed", ActionName: "refund.create", CreatedAt: time.Now().Add(-3 * time.Minute)}
	body := renderBook(t, func(b *bytes.Buffer) error {
		return Agents(AgentsView{Email: "alex@example.org", Partial: []string{"decisions"}, Agents: []AgentSummary{
			{ID: "orders-agent", Last: last},
			{ID: "inbox-agent", DecisionsFailed: true},
			{ID: "returns-agent", DecisionsUnknown: true},
			{ID: "stock-agent"},
		}}).Render(context.Background(), b)
	})
	if !strings.Contains(body, "Some details could not be read (decisions)") {
		t.Error("the page's own partial-data warning is gone")
	}
	if !before(body, `<span class="ag-last-decision">`, `<span class="ag-last-time">`) || strings.Contains(body, "refund.create ·") {
		t.Error("the decision's time isn't on its own line under it")
	}
	if strings.Count(body, `class="ag-last-unread"`) != 1 || strings.Count(body, `class="ag-cue" aria-hidden="true">!</span>Recent decisions could not be read`) != 1 {
		t.Error("the unread row doesn't carry its own cue with its words, once")
	}
	if !strings.Contains(body, "Not in the latest 100 decisions") || !strings.Contains(body, "No recent decisions") {
		t.Error("the other two cases lost their words")
	}
	if i := strings.Index(body, "Not in the latest 100 decisions"); i < 0 || strings.Contains(body[max(0, i-200):i], "ag-cue") {
		t.Error("the row past the latest 100 decisions took the unread cue")
	}
}

// Design book page 06: the direct-access advice is a standing note under the header, not a sentence lost in the
// intro and not a warning, so it never reads as a bypass found. It goes where nothing can be connected.
func TestToolsKeepsTheDirectAccessAdviceInView(t *testing.T) {
	const advice = "Remove the agent's direct access to the same tool."
	body := renderBook(t, func(b *bytes.Buffer) error {
		return Tools(ToolsView{Email: "alex@example.org"}).Render(context.Background(), b)
	})
	if strings.Count(body, advice) != 1 || !strings.Contains(body, `<p class="tl-advisory" role="note">`) {
		t.Error("the advice isn't one standing note")
	}
	if before(body, advice, `class="tl-advisory"`) {
		t.Error("the advice is still in the intro")
	}
	if i := strings.Index(body, `class="tl-advisory"`); i >= 0 && strings.Contains(body[i:i+120], "warn") {
		t.Error("the advice is styled as a warning")
	}
	off := renderBook(t, func(b *bytes.Buffer) error {
		return Tools(ToolsView{Email: "alex@example.org", NotConfigured: true}).Render(context.Background(), b)
	})
	if strings.Contains(off, `class="tl-advisory"`) {
		t.Error("the advice shows where no tool can be connected")
	}
}

// Design book page 07: a connection's client and how it connects read together, and each Revoke is named for what
// it closes, escaped. The form, its next field and its action are as they were.
func TestConnectionsNamesEachRevoke(t *testing.T) {
	rows := []ConnectionRow{
		{Agent: "orders-agent", Client: "Support desk", How: "Sign-in", Status: "Live", RevokeURL: "/connections/c1/revoke"},
		{Agent: "orders-agent", Client: `ops "key"<b>`, How: "Key", Status: "Idle", RevokeURL: "/dashboard/keys/k1/revoke", KeyRevoke: true},
	}
	body := renderBook(t, func(b *bytes.Buffer) error {
		return Connections(ConnectionsView{Email: "alex@example.org", Rows: rows}).Render(context.Background(), b)
	})
	if !strings.Contains(body, `aria-label="Revoke Support desk for orders-agent"`) {
		t.Error("Revoke isn't named for the connection it closes")
	}
	if strings.Contains(body, `<b>`) || !strings.Contains(body, `aria-label="Revoke ops &#34;key&#34;&lt;b&gt; for orders-agent"`) {
		t.Error("a client's name isn't escaped in Revoke's name")
	}
	if !before(body, `<span class="cn-client-name">Support desk</span>`, `<span class="sr-only">How it connects: </span>Sign-in</span>`) {
		t.Error("the client and how it connects aren't one cell, client first")
	}
	if strings.Contains(body, `<th scope="col">How it connects</th>`) {
		t.Error("how it connects still has its own column")
	}
	for _, want := range []string{`<form method="post" action="/connections/c1/revoke">`, `<form method="post" action="/dashboard/keys/k1/revoke">`,
		`<input type="hidden" name="next" value="/connections">`} {
		if !strings.Contains(body, want) {
			t.Errorf("the revoke form changed: missing %q", want)
		}
	}
}
