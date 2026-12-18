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

// Invariant: stripe_api_read pinned to GetChargesCharge is a read by its reviewed row: planque answers only the
// charge's own fields from an allow-list, never its receipt_url, so it hands nothing out and asks nothing on its own;
// the money word in its operation doesn't raise it back, and no twin raises it either
// Category: money and sends
// Attack: the refund job's lookup waits for the owner on every call (its answer no longer holds a link), or the row
// lowers a spelling, a tool or an app it doesn't name
func TestThePinnedChargeReadIsARead(t *testing.T) {
	besidePlanque(t)
	pin := pinnedCharge("GetChargesCharge")
	if c, by := pin.ClassBy(); c != ClassRead || by != "" {
		t.Errorf("the pinned charge read: %s (%q), want read", c, by)
	}
	if pin.handsOut() || pin.ownerAsk() != "" {
		t.Errorf("the pinned charge read: hands out %v, asks %q; want neither", pin.handsOut(), pin.ownerAsk())
	}
	p, err := pin.params(map[string]any{"id": "ch_1"})
	if err != nil {
		t.Fatal(err)
	}
	if p[OwnerAskParam] != nil || p[ClassParam] != string(ClassRead) {
		t.Errorf("the pinned charge read's parameters: asks %v, class %v", p[OwnerAskParam], p[ClassParam])
	}

	// Stripe's named charge read reaches planque by a managed connector, whose answer planque doesn't cut: it
	// keeps its receipt_url, so it stays money and asks each call.
	named := Tool{Name: "STRIPE_RETRIEVE_CHARGE", App: "stripe", ReadOnly: true}
	if c, _ := named.ClassBy(); c != ClassMoney || named.ownerAsk() != OwnerAskEachCall {
		t.Errorf("STRIPE_RETRIEVE_CHARGE: %s, asks %q; want money, each call", c, named.ownerAsk())
	}
	// The charges list and search answer whole charges, receipt_url included: they still ask as their twins do.
	for op, twin := range map[string]string{"GetCharges": "STRIPE_LIST_CHARGES", "GetChargesSearch": "STRIPE_SEARCH_CHARGES"} {
		pinnedLinkAsks(t, op, twin)
	}

	// The row is that exact pair: any other spelling, tool or app is classed as without it.
	for name, tool := range map[string]Tool{
		"another spelling": pinnedCharge("getchargescharge"),
		"spaced":           pinnedCharge("GetChargesCharge "),
		"another tool":     func() Tool { t := pinnedCharge("GetChargesCharge"); t.UpstreamTool = "stripe_api_get"; return t }(),
		"another app":      func() Tool { t := pinnedCharge("GetChargesCharge"); t.App = "processor"; return t }(),
		"not read-only":    func() Tool { t := pinnedCharge("GetChargesCharge"); t.ReadOnly = false; return t }(),
		"money marked":     func() Tool { t := pinnedCharge("GetChargesCharge"); t.Money = true; return t }(),
		"expand open": func() Tool {
			t := pinnedCharge("GetChargesCharge")
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"expand":{"type":"array"}},"additionalProperties":false}`)
			return t
		}(),
	} {
		if c, _ := tool.ClassBy(); c == ClassRead {
			t.Errorf("%s: read, want it classed as without the row", name)
		}
	}
}

// Invariant: the charge read's row lowers it only on one of planque's grants, the one place its answer is cut to an
// allow-list. The same pinned read anywhere else (a verify-mode or sealed connection on planque's host, a relay that
// isn't planque, a path that isn't a grant's, an audience that isn't the grant, or KIFF beside no planque) or with
// expand open answers the charge whole, receipt_url included: it hands out a link and asks on every call, as the
// charge read did before the row
// Category: money and sends
// Attack: a server that isn't planque's grant, given app stripe, reads a charge unasked and hands its receipt link to
// the agent
func TestTheChargeReadLowersOnlyOnPlanquesGrant(t *testing.T) {
	besidePlanque(t)
	if !reviewedRead(pinnedCharge("GetChargesCharge").classedTool()) {
		t.Fatal("the charge read on planque's grant: not a reviewed read")
	}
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
	if tool := pinnedCharge("GetChargesCharge"); reviewedRead(tool.classedTool()) || tool.ownerAsk() != OwnerAskEachCall {
		t.Error("beside no planque: still a reviewed read, or it doesn't ask each call")
	}
	// The refunds list's row needs no cut: it's a read on any connection that keeps its app.
	if c := stripeRead("GetRefunds").Class(); c != ClassRead {
		t.Errorf("GetRefunds off planque: %s, want read", c)
	}
}

// Invariant: the Eval's fake payments server (app kiff-eval-payments, Stripe's stand-in, which planque names only for
// its own test accounts' sign-in and cuts as Stripe's) reads a charge and lists refunds by the same reviewed rows as
// Stripe's server: a read on one of planque's grants, money anywhere else or with expand open; any other app is
// classed as without them
// Category: money and sends
// Attack: the Eval's refund job's charge read asks every call and Setup's own read is refused, so Setup connects the
// app twice (Setup Eval run 10); or another app takes the stand-in's rows
func TestTheEvalsPaymentsServerReadsAChargeAsStripesDoes(t *testing.T) {
	besidePlanque(t)
	eval := func(op string) Tool {
		tool := pinnedCharge(op)
		tool.App = "kiff-eval-payments"
		return tool
	}
	if c, by := eval("GetChargesCharge").ClassBy(); c != ClassRead || by != "" {
		t.Errorf("the Eval's charge read: %s (%q), want read", c, by)
	}
	if c, _ := eval("GetRefunds").ClassBy(); c != ClassRead {
		t.Errorf("the Eval's refunds list: %s, want read", c)
	}
	off := eval("GetChargesCharge")
	off.UpstreamURL, off.Audience = "https://relay.example/mcp/ten_1/grt_refunds", "https://relay.example/mcp/ten_1/grt_refunds"
	if c, _ := off.ClassBy(); c == ClassRead {
		t.Error("the Eval's charge read off planque's grant: read, want it classed as without the row")
	}
	open := eval("GetChargesCharge")
	open.InputSchema = json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"expand":{"type":"array"}},"additionalProperties":false}`)
	if c, _ := open.ClassBy(); c == ClassRead {
		t.Error("the Eval's charge read with expand open: read")
	}
	other := pinnedCharge("GetChargesCharge")
	other.App = "kiff-eval-desk"
	if c, _ := other.ClassBy(); c == ClassRead {
		t.Error("another Eval app with the charge pin: read")
	}
}

// Invariant: the charge read on planque's grant is recorded read only while the planques beside KIFF are known; recorded before them (the gateway's start, before cmd/gateway set them), the same grant is recorded money
// Category: money and sends
// Attack: each gateway start records the charge read money, so the setup's charge lookup gets a Card of its own and an owner ask before every call, and Coach's redraft is refused
func TestTheChargeReadIsRecordedReadOnlyBesideItsPlanque(t *testing.T) {
	tool := pinnedCharge("GetChargesCharge")
	tool.App = "kiff-eval-payments"
	SetPlanqueURLs(nil)
	if got := tool.ClassRecord().Class; got != string(ClassMoney) {
		t.Fatalf("with no planque known: %s, want money (the row holds only on planque's grant)", got)
	}
	besidePlanque(t)
	if got := tool.ClassRecord().Class; got != string(ClassRead) {
		t.Fatalf("beside its planque: %s, want read", got)
	}
}
