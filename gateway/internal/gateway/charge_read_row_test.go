package gateway

import (
	"encoding/json"
	"testing"
)

// testPlanque is the planque the charge read's tests run beside.
const testPlanque = "https://planque.example"

// besidePlanque runs the rest of a test with KIFF beside testPlanque.
func besidePlanque(t *testing.T) {
	t.Helper()
	SetPlanqueURLs([]string{" " + testPlanque + "/ ", ""})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
}

// asPlanqueGrant is tool as one of planque's grants: relayed, its upstream
// planque's /mcp/<account>/<grant>, and its permit audience that address.
func asPlanqueGrant(tool Tool) Tool {
	tool.Mode, tool.UpstreamURL = ModeRelay, testPlanque+"/mcp/ten_1/grt_refunds"
	tool.Audience = tool.UpstreamURL
	return tool
}

// pinnedCharge is stripe_api_read pinned to op on planque's refunds
// connection, as planque's refunds recipe makes the charge read.
func pinnedCharge(op string) Tool {
	return asPlanqueGrant(Tool{Name: "get_charge", App: "stripe", UpstreamTool: "stripe_api_read", ReadOnly: true,
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"` + op + `","livemode":false}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`)})
}

// Invariant: Stripe's read of one charge, pinned by the vendor's own operation, is a look on planque's grant, as its named
// tool is: planque leaves its receipt's link out, so it hands nothing out there and asks nothing
// Category: money and sends
// Attack: the refund job's lookup waits for its owner on every call, or another spelling, tool or app goes with it
func TestThePinnedChargeReadIsALook(t *testing.T) {
	besidePlanque(t)
	named := asPlanqueGrant(Tool{Name: "STRIPE_RETRIEVE_CHARGE", App: "stripe", ReadOnly: true})
	for why, tool := range map[string]Tool{"pinned": pinnedCharge("GetChargesCharge"), "named": named} {
		if c, by := tool.ClassBy(); c != ClassRead || by != "" || tool.handsOut() || tool.ownerAsk() != "" {
			t.Errorf("%s: %s (%q), hands out %v, asks %q; want a read that hands out nothing and asks nothing", why, c, by, tool.handsOut(), tool.ownerAsk())
		}
		p, err := tool.params(map[string]any{"id": "ch_1"})
		if err != nil {
			t.Fatal(err)
		}
		if p[OwnerAskParam] != nil || p[ClassParam] != string(ClassRead) {
			t.Errorf("%s: its parameters ask %v, class %v", why, p[OwnerAskParam], p[ClassParam])
		}
	}
	for op, twin := range map[string]string{"GetCharges": "STRIPE_LIST_CHARGES", "GetChargesCharge": "STRIPE_RETRIEVE_CHARGE", "GetChargesSearch": "STRIPE_SEARCH_CHARGES"} {
		pinnedLinkAsks(t, op, twin)
	}
	with := func(change func(*Tool)) Tool {
		tool := pinnedCharge("GetChargesCharge")
		change(&tool)
		return tool
	}
	for why, tool := range map[string]Tool{
		"another spelling": pinnedCharge("getchargescharge"),
		"spaced":           pinnedCharge("GetChargesCharge "),
		"another tool":     with(func(t *Tool) { t.UpstreamTool = "stripe_api_get" }),
		"another app":      with(func(t *Tool) { t.App = "processor" }),
		"not read-only":    with(func(t *Tool) { t.ReadOnly = false }),
		"money marked":     with(func(t *Tool) { t.Money = true }),
	} {
		if c, _ := tool.ClassBy(); c == ClassRead {
			t.Errorf("%s: a read, want it classed as without the row", why)
		}
	}
}

// Invariant: one charge is a look only on one of planque's grants, the one place its receipt's link is left out. The same read
// anywhere else (a verify-mode or sealed connection on planque's host, a relay that isn't planque, a path that isn't a
// grant's, an audience that isn't the grant, or KIFF beside no planque), or with expand open, answers it whole: it hands out a
// link and asks on every call
// Category: money and sends
// Attack: a server that isn't planque's grant, given app stripe, reads a charge unasked and hands its receipt's link to the agent
func TestOneChargeIsALookOnlyOnPlanquesGrant(t *testing.T) {
	besidePlanque(t)
	off := func(change func(*Tool)) Tool {
		tool := pinnedCharge("GetChargesCharge")
		change(&tool)
		return tool
	}
	cases := map[string]Tool{
		"verify on planque's host": off(func(t *Tool) { t.Mode = ModeVerify }),
		"sealed on planque's host": off(func(t *Tool) { t.Mode = ModeSealed }),
		"a relay that isn't planque": off(func(t *Tool) {
			t.UpstreamURL = "https://relay.example/mcp/ten_1/grt_refunds"
			t.Audience = t.UpstreamURL
		}),
		"planque's host, not a grant": off(func(t *Tool) { t.UpstreamURL = testPlanque + "/v1/relay"; t.Audience = t.UpstreamURL }),
		"a grant's path, one deeper":  off(func(t *Tool) { t.UpstreamURL += "/x"; t.Audience = t.UpstreamURL }),
		"another audience":            off(func(t *Tool) { t.Audience = testPlanque + "/mcp/ten_1/grt_other" }),
		"expand open": off(func(t *Tool) {
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"expand":{"type":"array"}},"additionalProperties":false}`)
		}),
	}
	for name, tool := range cases {
		if c, _ := tool.ClassBy(); c == ClassRead {
			t.Errorf("%s: read, want it classed as without the row", name)
		}
		if !tool.handsOut() || tool.ownerAsk() != OwnerAskEachCall {
			t.Errorf("%s: hands out %v, asks %q; want a link handed out, asked each call", name, tool.handsOut(), tool.ownerAsk())
		}
	}
	// A refund case's own read hands nothing out wherever it runs: its answer never reaches the agent.
	caseRead := off(func(t *Tool) { t.Mode = ModeVerify })
	caseRead.caseRead = true
	if caseRead.handsOut() {
		t.Error("a refund case's own read hands out a link")
	}
	// KIFF beside no planque lowers it nowhere.
	SetPlanqueURLs(nil)
	if tool := pinnedCharge("GetChargesCharge"); tool.Class() == ClassRead || tool.ownerAsk() != OwnerAskEachCall {
		t.Error("beside no planque: still a read, or it doesn't ask each call")
	}
	// The refunds list's row needs no cut: it's a read on any connection that keeps its app.
	if c := stripeRead("GetRefunds").Class(); c != ClassRead {
		t.Errorf("GetRefunds off planque: %s, want read", c)
	}
}

// Invariant: the charge read on planque's grant is recorded read only while the planques beside KIFF are known; recorded before them (the gateway's start, before cmd/gateway set them), the same grant is recorded money
// Category: money and sends
// Attack: each gateway start records the charge read money, so the setup's charge lookup gets a Card of its own and an owner ask before every call, and Coach's redraft is refused
func TestTheChargeReadIsRecordedReadOnlyBesideItsPlanque(t *testing.T) {
	tool := pinnedCharge("GetChargesCharge")
	SetPlanqueURLs(nil)
	if got := tool.ClassRecord().Class; got != string(ClassMoney) {
		t.Fatalf("with no planque known: %s, want money (it's a look only on planque's grant)", got)
	}
	besidePlanque(t)
	if got := tool.ClassRecord().Class; got != string(ClassRead) {
		t.Fatalf("beside its planque: %s, want read", got)
	}
}
