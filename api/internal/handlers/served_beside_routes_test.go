package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: both routes that serve a Card in force (the owner's list and an agent's own Card) read it beside the account's other Cards with its own identity, as the decision reads a call
// Category: authority
// Attack: a route serves the Card read alone, so a cap on one Card and the day's total on another serve "asks", and the agent and the owner are told every call asks while KIFF runs it within both Cards' figures
// Refused: nothing; each route serves what KIFF decides
func TestBothRoutesServeACardInForceBesideTheOtherCards(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	store := mandate.NewMemoryStore()
	store.SetClock(func() time.Time { return now.Add(-time.Hour) })
	h := NewMandatesHandler(store, nil, WithMandatesClock(func() time.Time { return now }),
		WithMandatesToolTitles(classedTools{"payout": {Class: mandate.ClassMoney, Known: true, Amount: "amount_cents", AmountUnit: "EUR", HandsOutRead: true}}))
	mux := http.NewServeMux()
	h.Register(mux)
	within := []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}
	cap500 := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	daySum := []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 5000, Window: mandate.WindowCalendarDay}}
	for _, m := range []mandate.Mandate{
		{ID: "mdt-cap", Grants: []mandate.Grant{{Action: "payout", Opens: within, PerAction: cap500}}},
		{ID: "mdt-day", Grants: []mandate.Grant{{Action: "payout", Opens: within}}, Aggregates: daySum},
	} {
		m.TenantID, m.Subject, m.Domain, m.OnExceed = "t1", "claude", "gateway", mandate.OnExceedOwner
		m.ValidFrom, m.ValidUntil = now.Add(-2*time.Hour), now.Add(time.Hour)
		if err := store.Issue(context.Background(), m, "tester"); err != nil {
			t.Fatalf("seed %s: %v", m.ID, err)
		}
	}

	rr := do(t, mux, owner(), http.MethodGet, "/v1/me/mandates", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rr.Code, rr.Body.String())
	}
	var list struct {
		Mandates []struct {
			ID     string           `json:"id"`
			Grants []map[string]any `json:"grants"`
		} `json:"mandates"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, m := range list.Mandates {
		seen++
		if g := m.Grants[0]["gate"]; g != gateLimits {
			t.Errorf("list: %s serves gate %v beside the other Card, want limits", m.ID, g)
		}
	}
	if seen != 2 {
		t.Fatalf("list served %d Cards: %s", seen, rr.Body.String())
	}

	rr = do(t, mux, agentKey("claude", ""), http.MethodGet, "/v1/me/card", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("agent card: %d %s", rr.Code, rr.Body.String())
	}
	var card struct {
		Cards []struct {
			ID    string `json:"id"`
			Lines []any  `json:"lines"`
		} `json:"cards"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &card); err != nil {
		t.Fatal(err)
	}
	if len(card.Cards) != 2 {
		t.Fatalf("agent card served %d Cards: %s", len(card.Cards), rr.Body.String())
	}
	for _, c := range card.Cards {
		b, _ := json.Marshal(c.Lines)
		if len(c.Lines) == 0 || strings.Contains(string(b), wordsIn("en").Cards.EachCallAsks) {
			t.Errorf("agent card: %s's lines %s say each call asks, beside the other Card", c.ID, b)
		}
	}
}
