package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// KIFF's safety ceiling (a limit of origin guard) is never on the agent's
// Card line, live or in a tool's description: its count isn't the owner's,
// and an agent that read "10000 of 10000 calls left" told the person the
// taf's lookups left. The owner's own totals beside it read as before; the
// ceiling is decoded from KIFF's own field.
// Refused: a guard limit's numbers on a Card line
func TestCardLineNeverSaysKIFFsSafetyCeiling(t *testing.T) {
	var lim kiffapi.CardLimit
	if err := json.Unmarshal([]byte(`{"origin":"guard","quantity":"count","limit":10000,"window":"calendar_day","remaining":10000,"status":"ok"}`), &lim); err != nil || lim.Origin != "guard" {
		t.Fatalf("origin not read: %+v %v", lim, err)
	}
	tool := Tool{Name: "list_payments"}
	for _, live := range []bool{true, false} {
		guardOnly := kiffapi.AgentCard{AgentID: "a", Cards: []kiffapi.Card{{ID: "mdt-g", Grants: []kiffapi.CardGrant{{Action: "list_payments"}}, Limits: []kiffapi.CardLimit{lim}}}}
		line := cardLine(guardOnly, tool, live)
		if strings.Contains(line, "10000") || strings.Contains(line, "left") || strings.Contains(line, "total") {
			t.Errorf("live %v, guard only: %s", live, line)
		}
		owner := kiffapi.CardLimit{Quantity: "count", Limit: 20, Window: "calendar_day", Remaining: 7, Status: "ok"}
		both := kiffapi.AgentCard{AgentID: "a", Cards: []kiffapi.Card{{ID: "mdt-b", Grants: []kiffapi.CardGrant{{Action: "list_payments"}}, Limits: []kiffapi.CardLimit{lim, owner}}}}
		line = cardLine(both, tool, live)
		if strings.Contains(line, "10000") {
			t.Errorf("live %v, beside the owner's count: %s", live, line)
		}
		if want := map[bool]string{true: "7 of 20 calls left", false: "a total of 20 calls"}[live]; !strings.Contains(line, want) {
			t.Errorf("live %v: the owner's count lost: %s", live, line)
		}
		// Nor in kiff_card's structured Card, which keeps the owner's.
		res := string(withCard(json.RawMessage(`{"content":[]}`), both))
		if strings.Contains(res, "10000") || strings.Contains(res, `"guard"`) || !strings.Contains(res, `"limit":20`) {
			t.Errorf("structured Card: %s", res)
		}
		if len(both.Cards[0].Limits) != 2 {
			t.Error("withCard changed the Card it was given")
		}
	}
}
