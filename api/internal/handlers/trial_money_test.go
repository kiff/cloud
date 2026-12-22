package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a version that's tried pays on its own only as the lines its owner read said
// Category: money
// Attack: a version's payment is read as asking, or in one currency; its connection names a currency, or another, before the
// tap; "try it" issues a trial Card that pays alone, where the confirmation of the same version would ask; or the replay before their yes counts that payment as one that goes ahead
// Refused: a trial's Cards take the marks the version's lines said, as a confirmation's do, and so do the replay's
func TestATriedVersionPaysAloneOnlyAsItWasRead(t *testing.T) {
	money := func(unit string) tooloutcome.ToolClass {
		return tooloutcome.ToolClass{Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: unit}
	}
	for name, row := range map[string]struct{ read, tapped, mark string }{
		"the same currency":         {"EUR", "EUR", "EUR"},
		"named after they read it":  {"", "EUR", ""},
		"another once they read it": {"EUR", "KWD", ""},
	} {
		t.Run(name, func(t *testing.T) {
			tools := classedTools{"refund": money("EUR"), "payout": money(row.read)}
			r := newDraftRigOn(t, stubDomainSource{yaml: payoutYAML}, WithMandatesToolTitles(tools), WithGuardOnAccept(true))
			submit := func(actions ...string) map[string]any {
				var cards []any
				for _, a := range actions {
					c := saidCard(a, "money", map[string]any{"quantity": "sum(amount_cents)", "limit": 20000, "window": "rolling_7d"})
					c["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money", "within": true}}
					cards = append(cards, c)
				}
				sent := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "cards": cards})
				var d map[string]any
				if err := json.Unmarshal(sent.Body.Bytes(), &d); err != nil || sent.Code != http.StatusCreated {
					t.Fatalf("draft: %d %s", sent.Code, sent.Body)
				}
				return d
			}
			d := submit("refund")
			if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusOK {
				t.Fatalf("confirm: %d %s", rr.Code, rr.Body)
			}
			d = submit("refund", "payout")
			tools["payout"] = money(row.tapped)
			// The replay before their yes says what each Card would do as it will be signed.
			stored, err := r.drafts.Get(t.Context(), "t1", d["id"].(string))
			if err != nil {
				t.Fatal(err)
			}
			over, err := r.h.draftOverInForce(httptest.NewRequest(http.MethodPost, "/", nil), "t1", stored)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range over {
				if m.ID == "rae-payout" && m.Grants[0].Opens[0].Total != row.mark {
					t.Errorf("replayed with %q, want %q", m.Grants[0].Opens[0].Total, row.mark)
				}
			}
			if code, out := r.tryDraft(d["id"].(string), d["version"].(string)); code != http.StatusOK {
				t.Fatalf("try: %d %v", code, out)
			}
			cards := r.trialCardsOf("rae")
			i := slices.IndexFunc(cards, func(m mandate.Mandate) bool { return strings.HasPrefix(m.ID, "rae-payout") })
			if i < 0 {
				t.Fatalf("no trial Card for the payout in %+v", cards)
			}
			if got := cards[i].Grants[0].Opens[0].Total; got != row.mark {
				t.Errorf("tried with %q, want %q", got, row.mark)
			}
		})
	}
}
