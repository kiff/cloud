package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a total's actions, item parameter and origin travel whole from the body to the Card, to its view, its lines, its gate and back into a draft
// Category: authority
// Attack: a draft made from a Card (an allow from a hold, an agent's redraft) turns a refund count into one of every call, a per-invoice total into the Card's, or KIFF's own ceiling into the owner's count of 10,000 calls a day, which then answers irreversible calls on its own
// Refused: toMandate keeps actions; aggregatesView, shownMandate and shownCard read them back; aggregateBody keeps actions, per and origin; a grant's served gate reads only totals that count its calls
func TestATotalsActionsTravelWithTheCard(t *testing.T) {
	body := mandateBody{ID: "c", Subject: "agent://a", Domain: "gateway",
		Grants: []mandateGrantBody{{Action: "refund", Opens: []mandateOpeningBody{{Class: mandate.ClassIrreversible}}}, {Action: "lookup", Opens: []mandateOpeningBody{{Class: mandate.ClassIrreversible}}}},
		Aggregates: []mandateAggregateBody{
			{Quantity: "count", Limit: 3, Window: string(mandate.WindowCalendarDay), Actions: []string{"refund"}},
			{Quantity: "count", Limit: 1, Window: string(mandate.WindowCalendarDay), Per: "invoice"},
		}}
	m, err := toMandate(body, "t")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Aggregates[0].Quantity.Actions, []string{"refund"}) {
		t.Fatalf("the body's actions are lost: %+v", m.Aggregates[0].Quantity)
	}
	// As sent: a padded action reaches validation as it came, which refuses it, never trimmed into another.
	padded := body
	padded.Aggregates = []mandateAggregateBody{{Quantity: "count", Limit: 3, Window: string(mandate.WindowCalendarDay), Actions: []string{" refund"}}}
	if pm, err := toMandate(padded, "t"); err != nil || pm.Aggregates[0].Quantity.Actions[0] != " refund" {
		t.Errorf("a padded action came through as %q (%v)", pm.Aggregates[0].Quantity.Actions, err)
	} else if err := mandate.Validate(pm, []domain.ActionSpec{{Name: "refund"}, {Name: "lookup"}}); err == nil || !strings.Contains(err.Error(), "blank or padded") {
		t.Errorf("a padded action passed validation: %v", err)
	}
	m.Aggregates = append(m.Aggregates, mandate.KIFFGuard())

	raw, _ := json.Marshal(map[string]any{"grants": []map[string]any{{"action": "refund"}, {"action": "lookup"}}, "aggregates": aggregatesView(m.Aggregates)})
	var shown map[string]any
	_ = json.Unmarshal(raw, &shown)
	back, ok := shownMandate(shown)
	if !ok || !back.Aggregates[0].Quantity.Same(m.Aggregates[0].Quantity) || back.Aggregates[1].Quantity.Actions != nil {
		t.Errorf("the view reads back otherwise: %+v", back.Aggregates)
	}
	if c := shownCard(shown, cardTools{}); !slices.Equal(c.Aggregates[0].Actions, []string{"refund"}) || c.Aggregates[2].Actions != nil {
		t.Errorf("the lines read otherwise: %+v", c.Aggregates)
	}

	for i, a := range m.Aggregates {
		b := aggregateBody(a)
		if !slices.Equal(b.Actions, a.Quantity.Actions) || b.Per != a.Quantity.Per || (b.Origin == string(mandate.OriginGuard)) != a.Guard() {
			t.Errorf("total %d drafted otherwise: %+v from %+v", i, b, a)
		}
	}

	irreversible := tooloutcome.ToolClass{Class: mandate.ClassIrreversible}
	m.Aggregates = m.Aggregates[:1]
	m.Grants[0].Opens, m.Grants[1].Opens = []mandate.Opening{{Class: mandate.ClassIrreversible}}, []mandate.Opening{{Class: mandate.ClassIrreversible}}
	if got := baseGate(m, m.Grants[0], irreversible.Class, true, irreversible); got != gateLimits {
		t.Errorf("a refund under its own count: %s", got)
	}
	if got := baseGate(m, m.Grants[1], irreversible.Class, true, irreversible); got != gateAsks {
		t.Errorf("a lookup under a refund count: %s", got)
	}
}

// Invariant: KIFF takes a total for some actions only with its switch on, so none is in force while a reader of Cards still reads every total as one of every call
// Category: authority
// Attack: a Card with a refund count of 3 issued before tafs reads actions, which tafs then reads as 3 calls a day of every tool, and a count of 0 for refunds as every call held
// Refused: prepareCard answers 400 for it with the switch off, and passes it on with the switch on
func TestATotalForSomeActionsIsTakenOnlyWithItsSwitch(t *testing.T) {
	body := mandateBody{ID: "c", Subject: "agent://a", Domain: "gateway", Location: "UTC",
		Grants:     []mandateGrantBody{{Action: "refund"}, {Action: "lookup"}},
		Aggregates: []mandateAggregateBody{{Quantity: "count", Limit: 3, Window: string(mandate.WindowCalendarDay), Actions: []string{"refund"}}}}
	r := httptest.NewRequest(http.MethodPost, "/v1/mandates", nil)
	off := &MandatesHandler{}
	if _, status, msg := off.prepareCard(r, "t", body); status != http.StatusBadRequest || !strings.Contains(msg, "a total for some actions") {
		t.Errorf("switch off: %d %s", status, msg)
	}
	on := &MandatesHandler{}
	WithTotalsForActions(true)(on)
	func() {
		defer func() { _ = recover() }() // the rig has no domain store past this point
		if _, _, msg := on.prepareCard(r, "t", body); strings.Contains(msg, "a total for some actions") {
			t.Errorf("switch on, still refused: %s", msg)
		}
	}()
	body.Aggregates[0].Actions = nil
	func() {
		defer func() { _ = recover() }()
		if _, _, msg := off.prepareCard(r, "t", body); strings.Contains(msg, "a total for some actions") {
			t.Errorf("a total of every call refused: %s", msg)
		}
	}()
}
