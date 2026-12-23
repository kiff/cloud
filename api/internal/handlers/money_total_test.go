package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: with "€200 a week" alone, what they read is what the Card signed does: payments go ahead where the app's
// connection names its currency, and each one asks where it names none
// Category: money
// Attack: a connection that names no currency, whose approval says payments go ahead and whose Card then counts dollars as
// euros; or a draft read as "asks you first" and confirmed once a total became enough, or once the currency was known
// Refused: with no currency the approval says it asks, on both lines, and the Card carries no mark, whatever the connection
// names later; a draft that said it asks issues a Card that asks; a total read in one currency is never signed in another
func TestAWeeksTotalIsSignedInItsCurrency(t *testing.T) {
	for name, row := range map[string]struct {
		unit   string // what the connection names when they read it
		later  string // and when they confirm
		reread bool   // the draft holds the lines it had before a total was enough
		old    bool   // or those from before a line named its tools and their currency
		group  string
		mark   string
	}{
		"in euros":                                 {"EUR", "EUR", false, false, "goes_ahead", "EUR"},
		"no currency known":                        {"", "", false, false, "asks_first", ""},
		"named only after they read it":            {"", "EUR", false, false, "asks_first", ""},
		"another currency once they read it":       {"EUR", "KWD", false, false, "goes_ahead", ""},
		"its currency gone once they read it":      {"EUR", "", false, false, "goes_ahead", ""},
		"a draft from before, that said it asks":   {"EUR", "EUR", true, false, "", ""},
		"a waiting draft's line, another currency": {"EUR", "KWD", false, true, "goes_ahead", ""},
		"a waiting draft's line, the same one":     {"EUR", "EUR", false, true, "goes_ahead", ""},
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
			if row.old {
				stored, err := r.drafts.Get(t.Context(), "t1", id)
				if err != nil {
					t.Fatal(err)
				}
				var lines []map[string]any
				if err := json.Unmarshal(stored.Lines, &lines); err != nil {
					t.Fatal(err)
				}
				for _, l := range lines {
					delete(l, "actions")
					delete(l, "units")
				}
				stored.ID = "drf_waiting"
				stored.Lines, _ = json.Marshal(lines)
				stored.Version = agentdrafts.VersionWithLines(stored.AgentID, stored.Label, stored.Cards, stored.Lines)
				if err := r.drafts.Create(t.Context(), stored); err != nil {
					t.Fatal(err)
				}
				id, version = stored.ID, stored.Version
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

// payoutYAML is refund's contract with a second payment tool like it.
var payoutYAML = strings.Replace(strings.Replace(refundCentsYAML, "permissions:\n", strings.ReplaceAll(refundCentsYAML[strings.Index(refundCentsYAML, "  - name: refund\n"):strings.Index(refundCentsYAML, "permissions:\n")], "refund", "payout")+"permissions:\n", 1), "[tools.refund]\n", "[tools.refund, tools.payout]\n", 1)

// Invariant: a payment runs on its own only if the line they read said so of that payment's own tool
// Category: money
// Attack: two payment tools on one draft; one is read as going ahead, the other as asking, or as one KIFF can't tell yet; the
// other's connection names its currency between the reading and the tap, and its Card is signed so that it pays alone
// Refused: each Card carries the mark only for the tool whose own line, or whose kind's one line, said it goes ahead
func TestAPaymentReadAsAskingIsNeverSignedToRun(t *testing.T) {
	money := tooloutcome.ToolClass{Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents"}
	named := money
	named.AmountUnit = "EUR"
	for name, row := range map[string]struct {
		payout tooloutcome.ToolClass // as KIFF knew it when they read it
		says   string                // what they read of it
		mark   string
	}{
		"both name their currency":           {named, "Money: goes ahead", "EUR"},
		"its currency named after they read": {money, "payout: asks you first", ""},
		"its class known after they read":    {tooloutcome.ToolClass{Class: "irreversible", Unknown: true, HandsOutRead: true}, "If it can't tell what a step would do, it asks you first.", ""},
	} {
		t.Run(name, func(t *testing.T) {
			tools := classedTools{"refund": named, "payout": row.payout}
			r := newDraftRigOn(t, stubDomainSource{yaml: payoutYAML}, WithMandatesToolTitles(tools), WithGuardOnAccept(true))
			card := func(action string) map[string]any {
				c := saidCard(action, "money", map[string]any{"quantity": "sum(amount_cents)", "limit": 20000, "window": "rolling_7d"})
				opens := []map[string]any{{"class": "money", "within": true}}
				if tools[action].Unknown {
					opens = append(opens, map[string]any{"class": "irreversible"})
				}
				c["grants"].([]map[string]any)[0]["opens"] = opens
				return c
			}
			sent := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("refund"), card("payout")}})
			var d map[string]any
			if err := json.Unmarshal(sent.Body.Bytes(), &d); err != nil || sent.Code != http.StatusCreated {
				t.Fatalf("draft: %d %s", sent.Code, sent.Body)
			}
			if _, said := groupsOf(t, d); !slices.Contains(said, row.says) {
				t.Fatalf("they read %q, want %q among them", said, row.says)
			}
			tools["payout"] = named
			if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusOK {
				t.Fatalf("confirm: %d %s", rr.Code, rr.Body)
			}
			for action, want := range map[string]string{"refund": "EUR", "payout": row.mark} {
				m := r.cardTerms("rae-" + action)
				if got := m.Grants[0].Opens[0].Total; got != want {
					t.Errorf("%s issued with %q, want %q", action, got, want)
				}
				gate := gateLimits
				if want == "" {
					gate = gateAsks
				}
				if v := gateOf(m, m.Grants[0], named); v.gate != gate {
					t.Errorf("each %s gets %s, want %s", action, v.gate, gate)
				}
			}
		})
	}
}
