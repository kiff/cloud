package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: with "€200 a week" alone, what they read is what the Card signed does: payments go ahead where the app's
// connection names its currency, and each one asks where it names none
// Category: money
// Attack: a connection that names no currency, whose approval says payments go ahead and whose Card then counts dollars as
// euros; or a draft read as "asks you first" and confirmed once a total became enough, or once the currency was known
// Refused: with no currency the approval says it asks, on both lines, and the Card carries no mark, whatever the connection
// names later; a draft that said it asks issues a Card that asks
func TestAWeeksTotalIsSignedInItsCurrency(t *testing.T) {
	for name, row := range map[string]struct {
		unit   string // what the connection names when they read it
		later  string // and when they confirm
		reread bool   // the draft holds the lines it had before a total was enough
		group  string
		mark   string
	}{
		"in euros":                               {"EUR", "EUR", false, "goes_ahead", "EUR"},
		"no currency known":                      {"", "", false, "asks_first", ""},
		"named only after they read it":          {"", "EUR", false, "asks_first", ""},
		"a draft from before, that said it asks": {"EUR", "EUR", true, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			tool := classedTools{"refund": {Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: row.unit}}
			r := newDraftRigOn(t, stubDomainSource{yaml: replyYAML}, WithMandatesToolTitles(tool), WithGuardOnAccept(true))
			c := saidCard("refund", "money", map[string]any{"quantity": "sum(amount_cents)", "limit": 20000, "window": "rolling_7d"})
			c["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money", "within": true}}
			sent := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}})
			var d map[string]any
			if err := json.Unmarshal(sent.Body.Bytes(), &d); err != nil || sent.Code != http.StatusCreated {
				t.Fatalf("draft: %d %s", sent.Code, sent.Body)
			}
			id, version := d["id"].(string), d["version"].(string)
			if row.group != "" {
				if groups, said := groupsOf(t, d); groups["money"] != row.group {
					t.Errorf("they read %v, want money %s", said, row.group)
				}
				lines := fmt.Sprint(d["cards"].([]any)[0].(map[string]any)["lines"])
				if asks := strings.Contains(lines, "Each call asks you first"); asks != (row.group == "asks_first") {
					t.Errorf("the Card's own lines: %s", lines)
				}
			}
			if row.reread {
				stored, err := r.drafts.Get(t.Context(), "t1", id)
				if err != nil {
					t.Fatal(err)
				}
				stored.ID, stored.Lines = "drf_before", json.RawMessage(strings.Replace(string(stored.Lines), `"goes_ahead","category":"money"`, `"asks_first","category":"money"`, 1))
				stored.Version = agentdrafts.VersionWithLines(stored.AgentID, stored.Label, stored.Cards, stored.Lines)
				if err := r.drafts.Create(t.Context(), stored); err != nil {
					t.Fatal(err)
				}
				id, version = stored.ID, stored.Version
			}
			tc := tool["refund"]
			tc.AmountUnit = row.later
			tool["refund"] = tc
			if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": version}); rr.Code != http.StatusOK {
				t.Fatalf("confirm: %d %s", rr.Code, rr.Body)
			}
			m := r.cardTerms("rae-refund")
			if got := m.Grants[0].Opens[0].Total; got != row.mark {
				t.Errorf("issued with %q, want %q", got, row.mark)
			}
			want := gateAsks
			if row.mark != "" {
				want = gateLimits
			}
			if v := gateOf(m, m.Grants[0], tc); v.gate != want {
				t.Errorf("each payment gets %s, want %s", v.gate, want)
			}
		})
	}
}

// Invariant: the currency a total is held to is the gateway's own word for the tool, from a call it signed
// Category: authority
// Attack: an agent's own call says its dollars are euros
// Refused: read only from a call the gateway signed, and never kept with the call's parameters
func TestACallsCurrencyIsTheGatewaysWord(t *testing.T) {
	prop := kiffproposal.ActionProposal{ActionName: "pay", Parameters: map[string]any{GatewayClassParam: mandate.ClassMoney, GatewayAmountCurrencyParam: "EUR", "amount": 5}}
	spec := domain.Spec{Domain: gatewayDomain}
	signed, kept := takeClass(withGatewaySigned(t.Context()), spec, prop)
	if _, left := kept.Parameters[GatewayAmountCurrencyParam]; signed.amountUnit != "EUR" || left {
		t.Errorf("signed: %q, kept %v", signed.amountUnit, kept.Parameters)
	}
	if own, _ := takeClass(t.Context(), spec, prop); own.amountUnit != "" {
		t.Errorf("the agent's own call: %q", own.amountUnit)
	}
}
