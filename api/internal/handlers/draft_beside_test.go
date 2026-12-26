package handlers

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: what a change's Cards hold is read together with the Cards that stand, as a call is decided
// Category: truth, and the yes
// Attack: of "never more than €410 a day, and past €100 ask me", one figure is changed: the other's Card stands, and the draft
// is told as one that asks before every call; whoever drafted it then takes the figure back that its person had
// Refused: it runs, as before the change and as KIFF decides it; and both figures are held, the changed one and the other
func TestAChangeOfOneFigureIsReadBesideTheOther(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
	}))
	rules := func(each, day int) map[string]any {
		limit := func(most int, window, past string) any {
			return map[string]any{"of": "sum(amount)", "most": most, "currency": "EUR", "window": window, "past": past}
		}
		return map[string]any{"agent_id": "rae", "label": "Rae", "actions": []any{map[string]any{"tool": "refund_charge", "action": "refund_charge"}},
			"rules": []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{limit(day, "calendar_day", "refused"), limit(each, "each", "asks")}}}}
	}
	shown := func(body map[string]any) map[string]any {
		t.Helper()
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body)
		var out map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("preview: %d %s", rr.Code, rr.Body)
		}
		return out
	}
	first := rules(10000, 41000)
	first["openings_digest"], first["suggested"] = shown(first)["openings_digest"], []any{}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", first); rr.Code != http.StatusCreated {
		t.Fatalf("the first: %d %s", rr.Code, rr.Body)
	}
	for name, c := range map[string][2]int{"the day's": {10000, 20000}, "the one for each": {5000, 41000}, "both": {5000, 20000}} {
		held := jsonObjects(shown(rules(c[0], c[1]))["holds"])
		if len(held) != 1 || held[0]["each_call"] != "runs" {
			t.Errorf("%s changed: held %s", name, mustJSON(t, held))
			continue
		}
		limits := jsonObjects(held[0]["limits"])
		if len(limits) != 2 || limits[0]["most"] != float64(c[1]) || limits[0]["past"] != "refused" || limits[1]["most"] != float64(c[0]) || limits[1]["past"] != "asks" {
			t.Errorf("%s changed: its figures are %s", name, mustJSON(t, limits))
		}
	}
}
