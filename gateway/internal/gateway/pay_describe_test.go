package gateway_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

var browsePayTool = gateway.Tool{Name: "browse_pay", Description: "Pay a checkout",
	InputSchema: json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"},"ref":{"type":"string"}},"required":["url","ref"]}`),
	UpstreamURL: "http://planque.test/relay/t1/grt_1", UpstreamTool: "browse_pay", IdempotencyArg: "planque_op", Mode: gateway.ModeVerify, Audience: "planque"}

var checkoutBlock = json.RawMessage(`{"block":{"v":"planque/checkout/v1","op":"x"},"sig":"c2lnbmVkLWJ5LXBsYW5xdWU"}`)

func payRig(t *testing.T, purchases bool) *rig {
	t.Helper()
	r := newRig(t)
	r.gw.Catalog = catalog{browsePayTool}
	r.gw.Purchases = purchases
	answer, _ := json.Marshal(map[string]any{"content": []map[string]any{{"type": "text", "text": "The checkout as read."}},
		"structuredContent": map[string]any{"browser_block": checkoutBlock}})
	r.tool.payDescribed = answer
	return r
}

// Invariant: with purchases on, a relay's pay is decided only with planque's signed read of its checkout, read back by a describe KIFF allowed on its own
// Category: authority
// Attack: a taf's pay is decided with no checkout, or one the taf wrote, so KIFF opens a purchase from the taf's words
// Refused: the describe is decided as a read, "<call>:describe", with its own permit for exactly {url, ref, checkout_describe, op}, sent with the gateway's header naming the pay; the pay's decision carries planque's block byte for byte; a pay planque won't describe is refused and nothing is bought
func TestAPayIsDescribedBeforeItsDecided(t *testing.T) {
	r, api, _ := purchaseRig(t)
	call := r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-pay"})
	key, _ := call["invocation"].(string)
	if key == "" {
		t.Fatalf("no invocation: %v", call)
	}
	pulled(t, api)
	describe := key + ":describe"
	pr, ok := r.api.permits[describe]
	if !ok || pr.Tool != "browse_pay" || pr.Audience != "planque" {
		t.Fatalf("the describe's permit request: %+v", pr)
	}
	var args map[string]any
	_ = json.Unmarshal(pr.Arguments, &args)
	if len(args) != 4 || args["url"] != "https://shop.example/checkout" || args["ref"] != "c7" || args["planque_op"] != describe || args[gateway.CheckoutDescribeArg] != key {
		t.Fatalf("the describe's arguments: %v", args)
	}
	// Decided as a read of planque's kept checkout, never as the pay's money.
	params := r.api.params[describe]
	if params[gateway.ClassParam] != "read" || params[gateway.OwnerAskParam] != nil {
		t.Fatalf("the describe's parameters: %v", params)
	}
	if string(r.api.blocks[key]) != string(checkoutBlock) {
		t.Fatalf("the pay's block: %s", r.api.blocks[key])
	}
	if !slices.Equal(r.tool.tools, []string{"browse_pay", "browse_pay"}) {
		t.Fatalf("sent: %v", r.tool.tools)
	}
	if r.tool.calls[0]["planque_op"] != describe || r.tool.calls[1]["planque_op"] != key+":pay" {
		t.Fatalf("the describe went first, then the case's pay: %v", r.tool.calls)
	}
	if !slices.Equal(r.tool.payDescribes, []string{key, ""}) {
		t.Fatalf("the describe header: %v", r.tool.payDescribes)
	}
}

// Invariant: a relay's pay is described with the relay's transport credential, as its forward is
// Category: authority
// Attack: none: the describe went to planque with no bearer, so planque refused it at its door and no pay on a relay could ever be described (30 Nov, a test purchase: "initialize: status 401", pay_not_described)
// Refused: the describe carries the credential the gateway holds for the tool, read as the forward reads it; a credential that can't be read ends the pay as the forward does, nothing described or sent
func TestARelaysPayIsDescribedWithItsCredential(t *testing.T) {
	relayPay := browsePayTool
	relayPay.Mode = gateway.ModeRelay
	r, api, _ := purchaseRig(t)
	r.gw.Catalog = catalog{relayPay}
	r.gw.Credentials = creds{"t1/browse_pay": "relay-transport"}
	r.tool.wantBearer = "relay-transport"
	call := r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-pay"})
	key, _ := call["invocation"].(string)
	pulled(t, api)
	if call["state"] == "refused" || string(r.api.blocks[key]) != string(checkoutBlock) {
		t.Fatalf("the relay's pay wasn't described: %v", call)
	}
	if len(r.tool.bearers) < 1 || r.tool.bearers[0] != "relay-transport" || r.tool.payDescribes[0] != key {
		t.Fatalf("the describe's bearer: %v, headers %v", r.tool.bearers, r.tool.payDescribes)
	}
	// A describe that fails logs why, never the credential, even when the error echoes it (as the forward's log).
	echo := payRig(t, true)
	echo.gw.Catalog = catalog{relayPay}
	echo.gw.Credentials = creds{"t1/browse_pay": "relay-transport"}
	// The control transport too, which the gateway's client may send beside it.
	echo.gw.ControlTransport = "control-transport-0123456789"
	echo.tool.failWith = "initialize: status 401 for Bearer {bearer}, transport control-transport-0123456789"
	var logged bytes.Buffer
	echo.gw.Logger = slog.New(slog.NewTextHandler(&logged, nil))
	call = echo.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-echo"})
	if call["state"] != "refused" || !strings.Contains(logged.String(), "status 401") || strings.Contains(logged.String(), "relay-transport") || strings.Contains(logged.String(), "control-transport-0123456789") {
		t.Fatalf("the describe's log: %v\n%s", call, logged.String())
	}
	// The relay's credential can't be read: nothing is described, decided or sent, and the owner is told to test the connection.
	gone := payRig(t, true)
	gone.gw.Catalog = catalog{relayPay}
	gone.gw.Credentials = creds{}
	gone.tool.wantBearer = "relay-transport"
	call = gone.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-gone"})
	reasons, _ := json.Marshal(call["reasons"])
	if call["state"] != "failed" || !strings.Contains(string(reasons), gateway.ReasonCredentialUnreadable) || len(gone.tool.tools) != 0 {
		t.Fatalf("an unreadable credential: %v, sent %v", call, gone.tool.tools)
	}
	if _, decided := gone.api.permits[call["invocation"].(string)+":describe"]; decided {
		t.Fatal("the describe was decided with no credential to send it with")
	}
}

func TestAPayPlanqueWontDescribeIsRefused(t *testing.T) {
	r := payRig(t, true)
	r.tool.payDescribed, _ = json.Marshal(map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": "no checkout kept"}},
		"structuredContent": map[string]any{"code": "no_checkout"}})
	call := r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-pay"})
	if call["state"] != "refused" || len(r.tool.tools) != 1 {
		t.Fatalf("refused: %v, sent %v", call, r.tool.tools)
	}
	if _, decided := r.api.blocks[call["invocation"].(string)]; decided {
		t.Fatal("the pay was decided")
	}
}

// Invariant: with purchases on for some accounts only (a test phase), every other account's pay goes as with purchases off: refused
// Category: authority
// Attack: purchases turned on for one test account open purchase cases, describes and card permits for every account's pays
// Refused: an account not in PurchaseTenants has its pay refused purchases_off, never described, decided or sent; the listed account's pay is described first
func TestPurchasesForOneAccountLeaveEveryOtherAsOff(t *testing.T) {
	r := payRig(t, true)
	r.gw.PurchaseTenants = map[string]bool{"t_test_only": true}
	call := r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-other"})
	refusedOff(t, r, call)
	listed := payRig(t, true)
	listed.gw.PurchaseTenants = map[string]bool{"t1": true}
	call = listed.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-listed"})
	key, _ := call["invocation"].(string)
	if _, ok := listed.api.permits[key+":describe"]; !ok {
		t.Fatalf("the listed account's pay wasn't described first: %v", listed.api.permits)
	}
}

// Invariant: with purchases off, a pay is refused before it's decided, never held with no amount or sent
// Category: authority
// Attack: a pay on an account purchases aren't on for is held as a plain money call with no amount read, the owner approves an amount nobody read, and the pay is sent (a test purchase, 20 Dec: only planque's check stopped it)
// Refused: purchases_off, with nothing described, decided, held or sent, on a relay and on a sealed connection alike
func TestWithPurchasesOffAPayIsRefusedBeforeItsDecided(t *testing.T) {
	for _, mode := range []string{gateway.ModeVerify, gateway.ModeRelay, gateway.ModeSealed} {
		r := payRig(t, false)
		pay := browsePayTool
		pay.Mode = mode
		r.gw.Catalog = catalog{pay}
		call := r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-pay"})
		refusedOff(t, r, call)
	}
	// A tool that isn't the pay, on the same account, goes on as before.
	r := payRig(t, false)
	open := gateway.Tool{Name: "browse_open", UpstreamURL: "http://planque.test/relay/t1/grt_1", UpstreamTool: "browse_open", IdempotencyArg: "planque_op", Mode: gateway.ModeVerify, Audience: "planque",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"}},"required":["url"]}`)}
	r.gw.Catalog = catalog{open}
	call := r.callNamed(t, "browse_open", map[string]any{"url": "https://shop.example/checkout", gateway.OperationArg: "op-open"})
	if call["state"] == "refused" || !slices.Equal(r.tool.tools, []string{"browse_open"}) {
		t.Fatalf("browse_open with purchases off: %v, sent %v", call, r.tool.tools)
	}
}

// refusedOff checks call was refused purchases_off with nothing described, decided or sent.
func refusedOff(t *testing.T, r *rig, call map[string]any) {
	t.Helper()
	reasons, _ := json.Marshal(call["reasons"])
	if call["state"] != "refused" || call["sent"] != "no" || !strings.Contains(string(reasons), gateway.ReasonPurchasesOff) {
		t.Fatalf("a pay with purchases off: %v", call)
	}
	if len(r.tool.tools) != 0 || len(r.api.permits) != 0 || len(r.api.blocks) != 0 {
		t.Fatalf("sent %v, decided %v, blocks %v", r.tool.tools, r.api.permits, r.api.blocks)
	}
}

// Invariant: a pay's purchase argument is KIFF's alone
// Category: authority
// Attack: a taf sends its own browse_pay {purchase}, naming another case's card, another amount or shop, or a live case's fields, so planque pays from the taf's words
// Refused: the call is refused before anything is recorded, described, decided or sent, whatever the purchase holds, purchases on or off
func TestATafsOwnPurchaseIsRefused(t *testing.T) {
	for _, on := range []bool{true, false} {
		r := payRig(t, on)
		for _, p := range []any{
			map[string]any{"lease": map[string]any{"case": "pc_other", "amount": 1}, "card_id": "ic_other"},
			nil,
			"anything",
		} {
			_, out := r.rpc(t, "agent-key", "tools/call", map[string]any{"name": "browse_pay", "arguments": map[string]any{
				"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-own", gateway.PurchaseArg: p}})
			e, _ := out["error"].(map[string]any)
			if e == nil || e["code"] != float64(-32602) {
				t.Errorf("purchases %v, purchase %v: %v", on, p, out)
			}
		}
		if len(r.tool.tools) != 0 || len(r.api.permits) != 0 {
			t.Errorf("purchases %v: sent %v, asked %v", on, r.tool.tools, r.api.permits)
		}
	}
}

// Invariant: planque's relay methods for KIFF are never a taf's
// Category: authority
// Attack: a taf asks the gateway for planque/purchase_result or planque/issue_card itself
// Refused: the taf-facing server knows no such method (-32601)
func TestPlanquesKIFFMethodsAreNotATafs(t *testing.T) {
	r := payRig(t, true)
	for _, m := range []string{"planque/purchase_result", "planque/issue_card"} {
		_, out := r.rpc(t, "agent-key", m, map[string]any{"assignment": "a1", "holder": "h1"})
		e, _ := out["error"].(map[string]any)
		if e == nil || e["code"] != float64(-32601) {
			t.Errorf("%s: %v", m, out)
		}
	}
	if len(r.tool.tools) != 0 {
		t.Errorf("sent %v", r.tool.tools)
	}
}

// Invariant: a pay described by a v2 checkout block asks for its permit with the block's total and currency pinned, kept from its first decision; a v1 block pins nothing
// Category: authority
// Attack: the relay pays a page whose total moved since the owner approved, because the permit carries no amount to check it against
// Refused: the pay's permit request carries checkout_total_minor and checkout_currency from the v2 block, exactly; the invocation keeps the block, so a retry asks with the same binding
func TestAV2PaysPermitPinsTheCheckoutsAmount(t *testing.T) {
	v2 := json.RawMessage(`{"block":{"v":"planque/checkout/v2","op":"x","total_minor":1200,"currency":"EUR"},"sig":"c2lnbmVkLWJ5LXBsYW5xdWU"}`)
	r := payRig(t, true)
	answer, _ := json.Marshal(map[string]any{"content": []map[string]any{{"type": "text", "text": "The checkout as read."}},
		"structuredContent": map[string]any{"browser_block": v2}})
	r.tool.payDescribed = answer
	call := r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-v2"})
	key, _ := call["invocation"].(string)
	pr, ok := r.api.permits[key]
	if !ok {
		t.Fatalf("no permit request for the pay: %v", call)
	}
	pins := map[string]any{}
	for _, p := range pr.Pins {
		pins[p.Path] = p.Value
	}
	if len(pins) != 2 || pins[gateway.PinCheckoutTotal] != "1200" || pins[gateway.PinCheckoutCurrency] != "EUR" {
		t.Fatalf("the pay's pins: %+v", pr.Pins)
	}
	in, err := r.store.Get(t.Context(), key)
	if err != nil || string(in.CheckoutBlock) != string(v2) {
		t.Fatalf("kept: %v %s", err, in.CheckoutBlock)
	}

	// A v1 block pins nothing.
	r1 := payRig(t, true)
	call = r1.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-v1"})
	key, _ = call["invocation"].(string)
	if pr := r1.api.permits[key]; len(pr.Pins) != 0 {
		t.Fatalf("a v1 pay's pins: %+v", pr.Pins)
	}
}

// Invariant: a held pay is decided again with its checkout's block: the one kept while it holds, else a fresh describe; one that can't be described again ends the pay, nothing sent
// Category: authority
// Attack: a pay the owner approved after its checkout read expired is released on the old read, so KIFF never sees the page again and only the relay's click can catch a moved price
// Refused: within the block's expiry a retry sends the kept block again, describing nothing; past it, the pay is described again under its own decision and the fresh block is sent; a describe planque refuses (no fresh read) ends the pay as pay_not_described and the pay never reaches the tool
func TestALateReleaseIsDescribedAgain(t *testing.T) {
	block := func(readAt time.Time) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"block": map[string]any{"v": "planque/checkout/v2", "op": "x", "total_minor": 1200, "currency": "EUR",
			"read_at": readAt.UTC().Format(time.RFC3339), "expires": readAt.Add(15 * time.Minute).UTC().Format(time.RFC3339)}, "sig": "c2lnbmVkLWJ5LXBsYW5xdWU"})
		return b
	}
	describing := func(r *rig, b json.RawMessage) {
		out, _ := json.Marshal(map[string]any{"content": []map[string]any{{"type": "text", "text": "The checkout as read."}},
			"structuredContent": map[string]any{"browser_block": b}})
		r.tool.payDescribed = out
	}
	args := map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-late"}
	r, api, _ := purchaseRig(t)
	r.api.holdPays = true
	first := block(*r.now)
	describing(r, first)
	call := r.callNamed(t, "browse_pay", args)
	key, _ := call["invocation"].(string)
	if call["state"] != "held" || len(r.tool.payDescribes) != 1 {
		t.Fatalf("held: %v %v", call, r.tool.payDescribes)
	}
	// Within the block's expiry: the kept block again, no describe.
	*r.now = r.now.Add(5 * time.Minute)
	if call := r.callNamed(t, "browse_pay", args); call["state"] != "held" || len(r.tool.payDescribes) != 1 || string(r.api.blocks[key]) != string(first) {
		t.Fatalf("a retry within the expiry: %v %v", call, r.tool.payDescribes)
	}
	// Past it, approved: described again under its own decision, and the fresh block is sent with the pay.
	*r.now = r.now.Add(20 * time.Minute)
	fresh := block(*r.now)
	describing(r, fresh)
	r.api.approved[key] = true
	call = r.callNamed(t, "browse_pay", args)
	pulled(t, api)
	if call["state"] != "forwarded" || string(r.api.blocks[key]) != string(fresh) {
		t.Fatalf("a late release: %v %s", call, r.api.blocks[key])
	}
	// The describe again is n = 2, as planque reads it: "<call>:describe:2", and no other.
	var again []string
	for id := range r.api.params {
		if strings.HasPrefix(id, key+":describe:") {
			again = append(again, id)
		}
	}
	if len(again) != 1 || again[0] != key+":describe:2" {
		t.Fatalf("described again under %v", again)
	}
	if in, _ := r.store.Get(t.Context(), key); string(in.CheckoutBlock) != string(fresh) {
		t.Fatalf("the fresh block isn't kept: %s", in.CheckoutBlock)
	}

	// Past the expiry, with nothing to pay yet: its owner hasn't answered, so it waits on; and a no ends it in the no's words, with
	// what they said to do instead. Neither reads the checkout again.
	for status, want := range map[string]string{"held": "held", "rejected": "refused"} {
		rh := payRig(t, true)
		rh.api.holdPays = true
		describing(rh, block(*rh.now))
		call := rh.callNamed(t, "browse_pay", args)
		held, _ := call["invocation"].(string)
		in, err := rh.store.Get(t.Context(), held)
		if err != nil || in.ExceptionID == "" {
			t.Fatalf("its hold: %+v %v", in, err)
		}
		*rh.now = rh.now.Add(20 * time.Minute)
		rh.api.holds = map[string]kiffapi.Hold{in.ExceptionID: {ExceptionID: in.ExceptionID, Status: status, Note: "buy the blue ones"}}
		rh.tool.payDescribed = nil
		call = rh.callNamed(t, "browse_pay", args)
		in, _ = rh.store.Get(t.Context(), held)
		if call["state"] != want || len(rh.tool.payDescribes) != 1 {
			t.Fatalf("%s, past the expiry: %v, described %d times", status, call, len(rh.tool.payDescribes))
		}
		if status == "rejected" && (!slices.Contains(toStrings(call["reasons"]), "mandate_owner_rejected") || !strings.Contains(in.Message, "buy the blue ones") || strings.Contains(in.Message, "checkout")) {
			t.Fatalf("a late no: %v %q", call, in.Message)
		}
	}

	// Past the expiry, approved, and planque's browser is at work or away: nothing was read, so the yes isn't used up. The same
	// call goes on once the checkout is read.
	for _, code := range []string{"browser_busy", "browser_unavailable"} {
		rb, busy, _ := purchaseRig(t)
		rb.api.holdPays = true
		describing(rb, block(*rb.now))
		call := rb.callNamed(t, "browse_pay", args)
		held, _ := call["invocation"].(string)
		*rb.now = rb.now.Add(20 * time.Minute)
		rb.api.approved[held] = true
		rb.tool.payDescribed, _ = json.Marshal(map[string]any{"isError": true, "structuredContent": map[string]any{"code": code}})
		if call = rb.callNamed(t, "browse_pay", args); call["state"] != "held" || call["sent"] != "no" {
			t.Fatalf("%s: %v", code, call)
		}
		describing(rb, block(*rb.now))
		call = rb.callNamed(t, "browse_pay", args)
		pulled(t, busy)
		if call["state"] != "forwarded" {
			t.Fatalf("%s, then read: %v", code, call)
		}
	}

	// Past the expiry with no fresh read: planque refuses the describe, and the pay ends unsent.
	r2 := payRig(t, true)
	r2.api.holdPays = true
	describing(r2, block(*r2.now))
	call = r2.callNamed(t, "browse_pay", args)
	key2, _ := call["invocation"].(string)
	*r2.now = r2.now.Add(20 * time.Minute)
	r2.tool.payDescribed, _ = json.Marshal(map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": "read too long ago"}},
		"structuredContent": map[string]any{"code": "total_unread"}})
	r2.api.approved[key2] = true
	sent := len(r2.tool.tools)
	call = r2.callNamed(t, "browse_pay", args)
	if call["state"] != "refused" || !slices.Contains(toStrings(call["reasons"]), gateway.ReasonPayNotDescribed) || len(r2.tool.tools) != sent+1 {
		t.Fatalf("no fresh read: %v (tool calls %d → %d)", call, sent, len(r2.tool.tools))
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range asSlice(v) {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

// The describes KIFF names are the ones planque takes: every id the counter can produce, the first describe and n
// from 2 to invocation.MaxDescribes, against the describe_ops of planque's v2 vector (mirrored byte for byte in
// apps/api): each of its valid ids is one KIFF makes, none of its refused ones is, and the next n after the cap is
// refused.
// Category: authority
// Attack: a late release KIFF describes under a name planque refuses, so no held pay is ever sent late; or one planque
// would take for another pay
func TestKIFFsDescribesArePlanquesDescribeOps(t *testing.T) {
	raw, err := os.ReadFile("../../../api/internal/purchase/testdata/checkout-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Pay struct {
			Op string `json:"op"`
		} `json:"pay"`
		DescribeOps struct {
			Valid   []string `json:"valid"`
			Refused []string `json:"refused"`
		} `json:"describe_ops"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || v.Pay.Op == "" || len(v.DescribeOps.Valid) == 0 || len(v.DescribeOps.Refused) == 0 {
		t.Fatalf("the vector's describe_ops: %v", err)
	}
	made := map[string]bool{}
	for n := 1; n <= invocation.MaxDescribes; n++ {
		made[contract.DescribeID(v.Pay.Op, n)] = true
	}
	for _, id := range v.DescribeOps.Valid {
		if !contract.IsDescribeID(id) {
			t.Errorf("the API reads %q as a pay", id)
		}
		if !made[id] {
			t.Errorf("planque takes %q, which KIFF never names", id)
		}
	}
	for _, id := range v.DescribeOps.Refused {
		// One of another call is a describe, and refused as that call's.
		if strings.HasPrefix(id, v.Pay.Op+":") && contract.IsDescribeID(id) {
			t.Errorf("the API reads %q as a describe", id)
		}
		if made[id] {
			t.Errorf("KIFF names %q, which planque refuses", id)
		}
	}
	if past := contract.DescribeID(v.Pay.Op, invocation.MaxDescribes+1); !slices.Contains(v.DescribeOps.Refused, past) {
		t.Errorf("the n after KIFF's cap, %q, isn't one planque refuses", past)
	}
}

// suffixedPay is a hosted browser's pay as planque registers it for a grant: its
// served name, "browse_pay" with the grant's mark, upstream as KIFF's name.
func suffixedPay(mode string) gateway.Tool {
	t := browsePayTool
	t.Name, t.UpstreamTool, t.Mode = "browse_pay_k3x9", "browse_pay_k3x9", mode
	return t
}

// Invariant: a grant's pay, served as "browse_pay_<mark>", is a pay to the gateway as "browse_pay" is
// Category: authority
// Attack: a hosted browser's pay registered under its grant's served name skips every check that reads the exact name "browse_pay": it is never described, opens no case, and is held and sent as a plain money call with no amount (a test purchase, 20 Dec)
// Refused: with purchases on it is described first, under its own name; with purchases off it is refused purchases_off; a caller's purchase argument is refused; a sealed one is refused pay_not_relayed; nothing is held plain
func TestAGrantsMarkedPayIsAPay(t *testing.T) {
	// Purchases on, listed: described first, under the served name.
	r := payRig(t, true)
	r.gw.Catalog = catalog{suffixedPay(gateway.ModeRelay)}
	call := r.callNamed(t, "browse_pay_k3x9", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-marked"})
	key, _ := call["invocation"].(string)
	pr, ok := r.api.permits[key+":describe"]
	if !ok || pr.Tool != "browse_pay_k3x9" || string(r.api.blocks[key]) != string(checkoutBlock) {
		t.Fatalf("the marked pay wasn't described first: %v, permit %+v", call, pr)
	}
	if len(r.tool.tools) < 1 || r.tool.tools[0] != "browse_pay_k3x9" || r.tool.payDescribes[0] != key {
		t.Fatalf("the describe: sent %v, headers %v", r.tool.tools, r.tool.payDescribes)
	}
	// Purchases off: refused before anything is described, decided or sent.
	for _, mode := range []string{gateway.ModeVerify, gateway.ModeRelay, gateway.ModeSealed} {
		off := payRig(t, false)
		off.gw.Catalog = catalog{suffixedPay(mode)}
		refusedOff(t, off, off.callNamed(t, "browse_pay_k3x9", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-off"}))
	}
	// Purchases on for another account only: the same.
	other := payRig(t, true)
	other.gw.PurchaseTenants = map[string]bool{"t_test_only": true}
	other.gw.Catalog = catalog{suffixedPay(gateway.ModeRelay)}
	refusedOff(t, other, other.callNamed(t, "browse_pay_k3x9", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-other"}))
	// A caller's own purchase argument: refused, purchases on or off.
	for _, on := range []bool{true, false} {
		own := payRig(t, on)
		own.gw.Catalog = catalog{suffixedPay(gateway.ModeRelay)}
		_, out := own.rpc(t, "agent-key", "tools/call", map[string]any{"name": "browse_pay_k3x9", "arguments": map[string]any{
			"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-own", gateway.PurchaseArg: map[string]any{"card_id": "ic_other"}}})
		if e, _ := out["error"].(map[string]any); e == nil || e["code"] != float64(-32602) || len(own.tool.tools) != 0 {
			t.Errorf("purchases %v, a caller's purchase on the marked pay: %v, sent %v", on, out, own.tool.tools)
		}
	}
	// Sealed with purchases on: refused pay_not_relayed, nothing decided.
	sealed := payRig(t, true)
	sealed.gw.Catalog = catalog{suffixedPay(gateway.ModeSealed)}
	call = sealed.callNamed(t, "browse_pay_k3x9", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-sealed"})
	reasons, _ := json.Marshal(call["reasons"])
	if call["state"] != "refused" || !strings.Contains(string(reasons), gateway.ReasonPayNotRelayed) || len(sealed.tool.tools) != 0 || len(sealed.api.permits) != 0 {
		t.Fatalf("a sealed marked pay: %v, sent %v, decided %v", call, sealed.tool.tools, sealed.api.permits)
	}
}

// Invariant: a connection named like the browser's pay that KIFF can't read as one is refused, never decided as a plain call
// Category: authority
// Attack: a pay registered under a name the pay test doesn't read ("browse_pay_K3X9", "browse_pay_k3x9_2") goes as a plain money call, never described
// Refused: pay_name_unread before anything is described, decided, held or sent, purchases on or off
func TestAPayNamedOutsideThePatternIsRefused(t *testing.T) {
	for _, name := range []string{"browse_pay_K3X9", "browse_pay_k3x9_2", "browse_pay_"} {
		for _, on := range []bool{true, false} {
			r := payRig(t, on)
			odd := browsePayTool
			odd.Name, odd.UpstreamTool, odd.Mode = "pay_odd", name, gateway.ModeRelay
			r.gw.Catalog = catalog{odd}
			call := r.callNamed(t, "pay_odd", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-odd"})
			reasons, _ := json.Marshal(call["reasons"])
			if call["state"] != "refused" || call["sent"] != "no" || !strings.Contains(string(reasons), gateway.ReasonPayNameUnread) ||
				len(r.tool.tools) != 0 || len(r.api.permits) != 0 {
				t.Errorf("%s, purchases %v: %v, sent %v, decided %v", name, on, call, r.tool.tools, r.api.permits)
			}
		}
	}
}

// pulled waits for a case's pay to be pulled, on its own goroutine once submitted.
func pulled(t *testing.T, api *purchaseAPI) {
	t.Helper()
	select {
	case <-api.pulledOnce:
	case <-time.After(5 * time.Second):
		t.Fatal("the pay was never pulled")
	}
}

// Invariant: a pay is a purchase case or nothing: a described pay KIFF allows with no case is never sent
// Category: authority
// Attack: with purchases on, a pay planque described is decided allowed with no purchase case (an API that opened none, or answers without one), and the gateway sends the taf's own pay: it pays outside a case's amount, card and delivery, with no receipt of the case's
// Refused: the pay is refused pay_no_case after its describe, whether allowed at once or released after its hold, under its plain or its grant's marked name; only the describe reached the tool, and the taf's pay never did
func TestADescribedPayAllowedWithNoCaseIsRefused(t *testing.T) {
	noCase := func(t *testing.T, r *rig, call map[string]any) {
		t.Helper()
		reasons, _ := json.Marshal(call["reasons"])
		if call["state"] != "refused" || call["sent"] != "no" || !strings.Contains(string(reasons), gateway.ReasonPayNoCase) {
			t.Fatalf("a pay allowed with no case: %v", call)
		}
		// Only its describes reached the tool (a release describes again): the taf's pay never did.
		if len(r.tool.calls) == 0 {
			t.Fatal("not described")
		}
		for _, c := range r.tool.calls {
			if c[gateway.CheckoutDescribeArg] == nil || !strings.Contains(fmt.Sprint(c["planque_op"]), ":describe") {
				t.Fatalf("the pay reached the tool: %v", r.tool.calls)
			}
		}
	}
	for _, tool := range []gateway.Tool{browsePayTool, suffixedPay(gateway.ModeRelay)} {
		t.Run(tool.Name+" allowed", func(t *testing.T) {
			r := payRig(t, true)
			r.gw.Catalog = catalog{tool}
			call := r.callNamed(t, tool.Name, map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-nocase"})
			noCase(t, r, call)
			if len(r.api.blocks) != 1 {
				t.Fatalf("the pay wasn't decided with its block: %v", r.api.blocks)
			}
		})
		t.Run(tool.Name+" released", func(t *testing.T) {
			r := payRig(t, true)
			r.gw.Catalog = catalog{tool}
			r.api.holdPays = true
			args := map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-nocase-held"}
			call := r.callNamed(t, tool.Name, args)
			key, _ := call["invocation"].(string)
			if call["state"] != "held" {
				t.Fatalf("held: %v", call)
			}
			r.api.approved[key] = true
			noCase(t, r, r.callNamed(t, tool.Name, args))
		})
	}
}
