package evidence_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/evidence"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/proposals"
)

const flowYAML = `
domain: refund-flow
entity: Order
events: [ORDER_READY_FOR_REFUND, ORDER_REFUNDED]
states: [READY_FOR_REFUND, REFUNDED]
transitions:
  - on: ORDER_READY_FOR_REFUND
    from: ""
    to: READY_FOR_REFUND
  - on: ORDER_REFUNDED
    from: READY_FOR_REFUND
    to: REFUNDED
actions:
  - name: ISSUE_REFUND
    allowed_states: [READY_FOR_REFUND]
    risk: high
    approval: required
    executor: cloud.proxy
`

// Invariant: the proof pack documents an action by the domain that governs it, also when that domain is in force beside the account's default
// Category: evidence
// Attack: a domain signed beside the default (activate writes by its own id) has its actions documented from the default's YAML, so the pack shows no contract, states or policy for them
// Refused: with the control's domain beside a gateway default, the pack's contract, states and transitions are refund-flow's
func TestCompose_DomainSectionReadsTheControlsDomain(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	src := domain.NewMemorySource()
	gateway := strings.ReplaceAll(flowYAML, "refund-flow", "gateway")
	gateway = strings.ReplaceAll(gateway, "ISSUE_REFUND", "CALL_TOOL")
	if err := src.Save(context.Background(), tenantID, []byte(gateway)); err != nil {
		t.Fatal(err)
	}
	if err := src.Create(context.Background(), tenantID, []byte(flowYAML)); err != nil {
		t.Fatal(err)
	}
	controls := domain.NewMemoryControlStore()
	if err := controls.Create(context.Background(), domain.Control{
		ID: "ctrl-flow", TenantID: tenantID, Domain: "refund-flow", Entity: "Order",
		Actions: []string{"ISSUE_REFUND"}, Environment: "dev", Workflow: "default", Version: 1, Status: "active",
	}); err != nil {
		t.Fatal(err)
	}
	c := evidence.NewComposer(
		evidence.WithControls(controls),
		evidence.WithDecisions(proposals.NewMemoryReader()),
		evidence.WithDomainSource(src, executors.DefaultRegistry()),
		evidence.WithClock(fixedClock(now)),
	)
	ev, err := c.Compose(context.Background(), evidence.Input{
		TenantID: tenantID, Action: "ISSUE_REFUND", Environment: "dev",
		Window:    evidence.Window{From: now.Add(-time.Hour), To: now},
		Decisions: proposals.DecisionQuery{Action: "ISSUE_REFUND", From: now.Add(-time.Hour), To: now, Limit: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Control == nil || ev.Control.Domain != "refund-flow" {
		t.Fatalf("the control didn't resolve: %+v", ev.Control)
	}
	if ev.Domain.Contract == nil || ev.Domain.Contract.Name != "ISSUE_REFUND" || len(ev.Domain.States) != 2 || ev.Domain.States[0] != "READY_FOR_REFUND" {
		t.Errorf("the pack documents ISSUE_REFUND from another domain: contract %+v, states %v", ev.Domain.Contract, ev.Domain.States)
	}
}
