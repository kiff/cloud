package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// browserPayYAML is the gateway domain of a browser grant's checkout read and
// pay, as the gateway writes it: the pay declares no amount (KIFF counts its
// checkout's signed total), only the page it acts on.
const browserPayYAML = `domain: gateway
entity: ToolCall
events: [TOOL_CALL_REQUESTED]
states: [requested]
transitions:
  - on: TOOL_CALL_REQUESTED
    from: ""
    to: requested
actions:
  - name: browse_checkout_vqdf
    allowed_states: [requested]
    parameters:
      - name: url
        type: string
    required_permissions: [tools.browse_checkout_vqdf]
    risk: medium
    approval: never
    executor: cloud.proxy
  - name: browse_pay_vqdf
    allowed_states: [requested]
    parameters:
      - name: url
        type: string
    required_permissions: [tools.browse_pay_vqdf]
    risk: medium
    approval: never
    executor: cloud.proxy
permissions:
  roles:
    gateway_agent: [tools.browse_checkout_vqdf, tools.browse_pay_vqdf]
`

// A taf that buys drafts its pay's grant with money opened and a purchase rule
// (asked each time, at most 5.00 EUR and 3 a day, in one category), its total a
// count: KIFF's mandate check takes it from a runtime's draft as from an owner.
// A pay limited by a sum of an amount it doesn't declare is refused, as is a
// purchase rule without money opened, each with KIFF's words.
func TestAgentDraftBuysUnderItsPurchaseRule(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: browserPayYAML})
	const run1 = `{"id":"shop-buys","subject":"agt_shop","domain":"gateway",` +
		`"grants":[{"action":"browse_checkout_vqdf"},{"action":"browse_pay_vqdf","opens":[{"class":"money"}],` +
		`"purchase":{"mode":"ask_each_time","currency":"EUR","per_purchase":500,"purchases_per_day":3,"categories":["stationery_stores_office_and_school_supply_stores"]}}],` +
		`"aggregates":[{"quantity":"count","limit":20,"window":"calendar_day"}]}`
	submit := func(card string) (int, string) {
		var c any
		if err := json.Unmarshal([]byte(card), &c); err != nil {
			t.Fatal(err)
		}
		code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "agt_shop", "label": "Shop", "cards": []any{c}})
		msg, _ := out["error"].(string)
		return code, msg
	}
	if code, msg := submit(run1); code != http.StatusCreated {
		t.Fatalf("run 1's Card: %d %s", code, msg)
	}
	for _, c := range []struct{ name, card, says string }{
		{"a sum on the pay", strings.Replace(run1, `"quantity":"count"`, `"quantity":"sum(amount)"`, 1), `sum(amount) sums "amount", which action browse_checkout_vqdf does not declare`},
		{"money not opened", strings.Replace(run1, `"opens":[{"class":"money"}],`, "", 1), "buying moves money, so the grant must open money"},
		{"within limits with no day's limit", strings.Replace(run1, `"ask_each_time"`, `"within_limits"`, 1), "buying within limits needs a per-purchase limit, a day's limit at least that, and a count"},
	} {
		if code, msg := submit(c.card); code != http.StatusBadRequest || !strings.Contains(msg, c.says) {
			t.Errorf("%s: %d %s", c.name, code, msg)
		}
	}
}
