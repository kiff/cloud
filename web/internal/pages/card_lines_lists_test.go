package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// listCard is a Card in force with the lines KIFF serves for it, and a
// total the dashboard used to word itself.
func listCard() apiclient.Mandate {
	return apiclient.Mandate{ID: "card-eu", Subject: "refund-agent-eu", Domain: "orders", Environment: "production", Active: true,
		Grants:     []apiclient.MandateGrant{{Action: "ISSUE_REFUND"}},
		Aggregates: []apiclient.MandateAggregate{{Quantity: "sum(amount_cents)", Limit: 200000, Window: "calendar_day"}},
		Lines:      []string{"Refunds up to 2000 euros a day in total, as KIFF words them"}}
}

// The Cards list's Authority column and an agent's Cards tab draw the lines
// KIFF serves, never the dashboard's own wording of a Card's totals.
func TestCardListsDrawKIFFsLines(t *testing.T) {
	c := listCard()
	var list, agent bytes.Buffer
	if err := Cards(CardsView{Cards: []apiclient.Mandate{c}, Status: "active", View: "list", Usage: map[string]CardBalance{}}).Render(context.Background(), &list); err != nil {
		t.Fatal(err)
	}
	if err := AgentDetail(AgentDetailView{Tab: "cards", Agent: AgentSummary{ID: "refund-agent-eu", Cards: []apiclient.Mandate{c}}}).Render(context.Background(), &agent); err != nil {
		t.Fatal(err)
	}
	for name, html := range map[string]string{"the Cards list": list.String(), "the agent's Cards tab": agent.String()} {
		if !strings.Contains(html, ">"+c.Lines[0]+"<") {
			t.Errorf("%s doesn't draw KIFF's line as text", name)
		}
		if strings.Contains(html, "€2,000 per calendar day") {
			t.Errorf("%s words the Card's total itself", name)
		}
	}
}
