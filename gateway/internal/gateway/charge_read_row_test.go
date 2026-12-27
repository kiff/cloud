package gateway

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/contract"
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

// Invariant: Stripe's look at one payment answers who paid, so on each way of joining Stripe it's closed until a Card opens it by
// that, and hands nothing out on planque's grants, which leave its receipt's link out
// Category: authority, money and sends
// Attack: a Card that says "look up a charge" has the payer's name and mail read with nobody asked, by a sign-in, by Stripe's own
// server or by a person's own key; or another spelling, tool or app goes with it
func TestOnePaymentIsALookThatACardOpens(t *testing.T) {
	besidePlanque(t)
	named := asPlanqueGrant(Tool{Name: "STRIPE_RETRIEVE_CHARGE", App: "stripe", ReadOnly: true})
	own := asPlanqueGrant(Tool{Name: "look_up", ReadOnly: true, Calls: &VendorCall{Method: "GET", Address: "api.stripe.com/v1/charges/{}"}})
	for why, tool := range map[string]Tool{"Stripe's own server": pinnedCharge("GetChargesCharge"), "a sign-in": named, "a person's own key": own} {
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || tool.handsOut() || tool.ownerAsk() != "" {
			t.Errorf("%s: %s (%q), hands out %v, asks %q; want it closed, with nothing that asks whatever a Card says", why, c, by, tool.handsOut(), tool.ownerAsk())
		}
		if c, args := tool.CallClass(map[string]any{"id": "ch_1"}); c != ClassIrreversible || len(args) != 1 || args[contract.ClassArgAbout] != contract.AboutPayer {
			t.Errorf("%s: a call is %s %v", why, c, args)
		}
		if p, err := tool.params(map[string]any{"id": "ch_1"}); err != nil || p[ClassReviewedParam] != true || p[OwnerAskParam] != nil {
			t.Errorf("%s: a Card that opens it can't let it run: %v %v", why, p, err)
		}
		if r := tool.ClassRecord(); r.Class != string(ClassIrreversible) || !r.Known || r.Unknown || r.HandsOut == "all" || string(r.Opens) != `[{"argument":"about","value":"payer"}]` {
			t.Errorf("%s: kept as %+v", why, r)
		}
		if c, _ := tool.CallClass(map[string]any{"id": "ch_1", "about": "pay"}); why == "Stripe's own server" && c != ClassMoney {
			t.Errorf("%s: a call with an argument its connection doesn't name: %s", why, c)
		}
		tool.caseRead = true
		if c, args := tool.CallClass(map[string]any{"id": "ch_1"}); why != "a person's own key" && (c != ClassRead || len(args) != 0) {
			t.Errorf("%s: a refund case's own look, whose answer stays with KIFF: %s %v", why, c, args)
		}
	}
	for why, tool := range map[string]Tool{"the list": asPlanqueGrant(Tool{Name: "STRIPE_LIST_CHARGES", App: "stripe", ReadOnly: true}), "the search": pinnedCharge("GetChargesSearch")} {
		if c, args := tool.CallClass(nil); c != ClassRead || len(args) != 0 {
			t.Errorf("%s goes as it did: %s %v", why, c, args)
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

// Invariant: the look at one payment on planque's grant is recorded as one a Card opens only while the planques beside KIFF are known; recorded before them (the gateway's start, before cmd/gateway set them), the same grant is recorded money
// Category: money and sends
// Attack: each gateway start records the charge read money, so the setup's charge lookup gets a Card of its own and an owner ask before every call, and Coach's redraft is refused
func TestOnePaymentIsRecordedAsALookOnlyBesideItsPlanque(t *testing.T) {
	tool := pinnedCharge("GetChargesCharge")
	SetPlanqueURLs(nil)
	if got := tool.ClassRecord().Class; got != string(ClassMoney) {
		t.Fatalf("with no planque known: %s, want money (it's a look only on planque's grant)", got)
	}
	besidePlanque(t)
	if got := tool.ClassRecord(); got.Class != string(ClassIrreversible) || len(got.Opens) == 0 {
		t.Fatalf("beside its planque: %s, opened by %s", got.Class, got.Opens)
	}
}
