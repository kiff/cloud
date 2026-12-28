package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// Invariant: a rule that lets a look at somebody else's record run is drafted with its own opening, read as whose and what; one that asks opens nothing; and it's never the assistant's idea that it runs
// Category: authority, and the yes
// Attack: the look runs with no line that says whose record it is, or reads as a change that can't be undone; the assistant marks it as its suggestion and the yes to the rest opens it
// Refused: the line stands on the draft in its reader's words, and the mark is refused with what to do in its place
func TestALookAtSomebodyElsesRecordIsOpenedByItsOwner(t *testing.T) {
	t.Parallel()
	for about, line := range map[string]string{"pay bank": "Reads other people's pay, bank details",
		contract.AboutPayer: "Reads who paid: their name, contact details, and their card's brand, last four digits and expiry date"} {
		t.Run(about, func(t *testing.T) { aLookIsOpenedByItsOwner(t, about, line) })
	}
}

func aLookIsOpenedByItsOwner(t *testing.T, about, line string) {
	classes := classedTools{
		"read_charge":  tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true, Opens: []tooloutcome.ToolOpening{{Argument: contract.ClassArgAbout, Value: about}}},
		"post_message": tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
	}
	r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: rulesYAML}}, WithMandatesToolTitles(classes))
	draft := func(does string) map[string]any {
		t.Helper()
		rr := do(t, r.mux, agentKey(auth.SetupAgentID, ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae",
			"actions": []any{map[string]any{"tool": "slip", "action": "read_charge"}, map[string]any{"tool": "staff", "action": "post_message"}},
			"rules":   []any{map[string]any{"tool": "slip", "each_call": does}, map[string]any{"tool": "staff", "each_call": "runs"}}})
		var d map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", does, rr.Code, rr.Body)
		}
		return d
	}
	for does, opens := range map[string]bool{"runs": true, "asks": false} {
		d := draft(does)
		cards := mustJSON(t, d["cards"])
		if strings.Contains(cards, `"about"`) != opens || strings.Contains(cards, line) != opens || strings.Contains(cards, "undone") {
			t.Errorf("%s: %s", does, cards)
		}
		if d["asks_anyway"] != nil && strings.Contains(mustJSON(t, d["asks_anyway"]), "read_charge") {
			t.Errorf("%s: it asks for a figure: %v", does, d["asks_anyway"])
		}
		said := mustJSON(t, d["category_lines"])
		if strings.Contains(said, line) != opens || strings.Contains(said, `"category":"change"`) {
			t.Errorf("%s: they read %s", does, said)
		}
	}
	for does, want := range map[string]int{"runs": http.StatusUnprocessableEntity, "asks": http.StatusOK} {
		d := draft(does)
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+fmtAny(d["id"])+"/complete", map[string]any{"version": d["version"], "suggested": []any{map[string]any{"tool": "slip"}}})
		if rr.Code != want || want != http.StatusOK && !strings.Contains(rr.Body.String(), errOpenedByAnother) {
			t.Errorf("%s, marked as the assistant's idea: %d %s", does, rr.Code, rr.Body)
		}
	}
	// A Card written by hand opens nothing of it by itself.
	code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{map[string]any{"id": "rae-1", "subject": "rae", "domain": "gateway", "on_exceed": "owner",
		"aggregates": []any{map[string]any{"quantity": "count", "limit": 5, "window": "calendar_day"}}, "grants": []any{map[string]any{"action": "read_charge"}}}}})
	if code != http.StatusCreated || strings.Contains(mustJSON(t, d["cards"]), `"opens"`) {
		t.Errorf("opened with nobody asking: %d %v", code, d["cards"])
	}
}
