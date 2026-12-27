package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// purchaseAPI is KIFF for a case's execution: the pay's decision names its
// case, and each execution route answers as KIFF would for that case.
type purchaseAPI struct {
	*fakeAPI
	mu        sync.Mutex
	steps     []string
	noCard    bool
	submitted []string
	refused   []string
	pulled    []kiffapi.PurchasePulled
	verdict   string
	// waits is how many pulls KIFF answers "wait" to before its verdict.
	waits int
	// pulledOnce hears each pull KIFF is told of, so a test waits for the
	// pull's goroutine instead of sleeping.
	pulledOnce chan struct{}
}

func (p *purchaseAPI) Decide(ctx context.Context, key string, prop kiffapi.Proposal) (kiffapi.Decision, error) {
	d, err := p.fakeAPI.Decide(ctx, key, prop)
	if err == nil && d.Outcome == "allowed" && !strings.HasSuffix(prop.ID, ":describe") && prop.ActionName == "browse_pay" {
		d.Purchase = &kiffapi.PurchaseRef{CaseID: "pc_" + prop.ID[:6], Version: 1, Digest: "sha256:x"}
	}
	return d, err
}
func (p *purchaseAPI) step(s string) { p.mu.Lock(); p.steps = append(p.steps, s); p.mu.Unlock() }
func (p *purchaseAPI) PurchaseLease(_ context.Context, _, _ string, _ int, holder string) (kiffapi.PurchaseLease, error) {
	p.step("lease:" + holder)
	return kiffapi.PurchaseLease{State: "executing"}, nil
}
func (p *purchaseAPI) PurchaseCardPermit(_ context.Context, _, _ string, _ int, holder string) (kiffapi.PurchaseCall, error) {
	p.step("card-permit")
	if p.noCard {
		return kiffapi.PurchaseCall{}, errors.New("the owner didn't approve this case")
	}
	return kiffapi.PurchaseCall{Arguments: json.RawMessage(`{"case":{"case_id":"pc"},"digest":"d"}`), Permit: "permit-card-" + holder}, nil
}
func (p *purchaseAPI) PurchaseCard(_ context.Context, _, _ string, _ int, _, card string) error {
	p.step("card:" + card)
	return nil
}
func (p *purchaseAPI) PurchasePay(_ context.Context, _, _ string, _ int, holder string) (kiffapi.PurchaseCall, error) {
	p.step("pay-permit")
	args, _ := json.Marshal(map[string]any{"url": "https://shop.example/checkout", "ref": "c7", "planque_op": holder + ":pay",
		"purchase": map[string]any{"lease": map[string]any{"holder": holder}, "card_id": "ic_made"}})
	return kiffapi.PurchaseCall{Arguments: args, Permit: "permit-pay-" + holder}, nil
}
func (p *purchaseAPI) PurchaseSubmitted(_ context.Context, _, _ string, _ int, holder, grant, assignment string) error {
	p.mu.Lock()
	p.submitted = append(p.submitted, holder+"|"+grant+"|"+assignment)
	p.mu.Unlock()
	return nil
}
func (p *purchaseAPI) PurchaseRefused(_ context.Context, _, caseID string, _ int, holder string, refusal json.RawMessage) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refused = append(p.refused, caseID+"|"+holder+"|"+string(refusal))
	return nil
}
func (p *purchaseAPI) PurchasePulled(_ context.Context, _ string, s kiffapi.PurchaseSubmission, pl kiffapi.PurchasePulled) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pulled = append(p.pulled, pl)
	select {
	case p.pulledOnce <- struct{}{}:
	default:
	}
	if len(p.pulled) <= p.waits {
		return "wait", nil
	}
	return p.verdict, nil
}

// relayTool is planque: its tools, and its relay methods for KIFF.
type relayTool struct {
	*fakeTool
	mu      sync.Mutex
	methods []string
	permits []string
	holders []string
	// result is planque's purchase_result answer, ordered when "".
	result string
	// refusal is planque's signed word on a pay it refused, or "" for none, and askedOf what it was asked for it by.
	refusal string
	askedOf []string
}

func (r *relayTool) CallMethod(ctx context.Context, _, _, method string, params any) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.methods = append(r.methods, method)
	r.permits = append(r.permits, mcp.CallHeader(ctx, gateway.PermitHeader))
	switch method {
	case "planque/issue_card":
		return json.RawMessage(`{"card_id":"ic_made"}`), nil
	case "planque/purchase_result":
		b, _ := json.Marshal(params)
		var p struct{ Holder string }
		_ = json.Unmarshal(b, &p)
		r.holders = append(r.holders, p.Holder)
		if r.result != "" {
			return json.RawMessage(r.result), nil
		}
		return json.RawMessage(`{"outcome":"ordered","last4":"4242","order_ref":"A-1"}`), nil
	}
	if method == contract.MethodPayRefused && r.refusal != "" {
		b, _ := json.Marshal(params)
		r.askedOf = append(r.askedOf, string(b))
		return json.RawMessage(r.refusal), nil
	}
	return nil, &mcp.RPCError{Code: -32601, Message: "method not found"}
}

// relayed is what the relay was asked so far, copied under its lock: the pull's
// goroutine may still be asking.
func (r *relayTool) relayed() (methods, permits, holders []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.methods...), append([]string(nil), r.permits...), append([]string(nil), r.holders...)
}

func purchaseRig(t *testing.T) (*rig, *purchaseAPI, *relayTool) {
	t.Helper()
	r := payRig(t, true)
	api := &purchaseAPI{fakeAPI: r.api, verdict: "ordered", pulledOnce: make(chan struct{}, 8)}
	rt := &relayTool{fakeTool: r.tool}
	r.gw.API, r.gw.Forward = api, rt
	r.gw.PurchasePulls = []time.Duration{0}
	answer, _ := json.Marshal(map[string]any{"content": []map[string]any{{"type": "text", "text": "submitted"}},
		"structuredContent": map[string]any{"submitted": true, "assignment": "as_1"}})
	r.tool.answer = answer
	return r, api, rt
}

// Invariant: an approved pay that opened a purchase's case is executed from the case, never sent as the taf wrote it
// Category: authority
// Attack: the approved pay goes to planque with the taf's arguments, or with a card or purchase the case didn't give
// Refused: the gateway leases the case under the pay's own call, gets the card made with KIFF's case-minted permit, records it, and sends only the pay KIFF minted from the case under its permit; the taf's own pay is never sent
func TestAnApprovedPayIsExecutedFromItsCase(t *testing.T) {
	r, api, rt := purchaseRig(t)
	call := r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-buy"})
	key, _ := call["invocation"].(string)
	if key == "" {
		t.Fatalf("no invocation: %v", call)
	}
	// The pull runs on its own goroutine once the pay is submitted: wait for it, then read what everyone was asked.
	select {
	case <-api.pulledOnce:
	case <-time.After(5 * time.Second):
		t.Fatal("the pay was never pulled")
	}
	methods, permits, holders := rt.relayed()
	api.mu.Lock()
	defer api.mu.Unlock()
	want := []string{"lease:" + key, "card-permit", "card:ic_made", "pay-permit"}
	if strings.Join(api.steps, ",") != strings.Join(want, ",") {
		t.Fatalf("steps: %v", api.steps)
	}
	if len(methods) < 1 || methods[0] != "planque/issue_card" || permits[0] != "permit-card-"+key {
		t.Fatalf("the card: %v %v", methods, permits)
	}
	// Sent: the describe, then the case's pay only, under its own permit.
	if len(r.tool.tools) != 2 || r.tool.tools[1] != "browse_pay" || r.tool.permits[1] != "permit-pay-"+key {
		t.Fatalf("sent: %v %v", r.tool.tools, r.tool.permits)
	}
	sent := r.tool.calls[1]
	if sent["planque_op"] != key+":pay" || sent["purchase"] == nil {
		t.Fatalf("the pay sent: %v", sent)
	}
	if len(api.submitted) != 1 || api.submitted[0] != key+"|grt_1|as_1" {
		t.Fatalf("submitted: %v", api.submitted)
	}
	// The pull, with the case's own holder, reported to KIFF.
	if len(holders) != 1 || holders[0] != key || len(api.pulled) != 1 || api.pulled[0].Outcome != "ordered" {
		t.Fatalf("pulled: holders %v, %v", holders, api.pulled)
	}
}

// Invariant: why a pay bought nothing reaches KIFF only as a step on contract's list
// Category: injection
// Attack: planque's answer (or whatever answers as planque) names page text, a long string or a newline as where the pay ended
// Refused: the gateway reports a listed step on not_ordered as it came, and anything else as no ended at all
func TestAPulledPaysEndedIsAStepOnTheListOrNothing(t *testing.T) {
	for _, c := range []struct{ answer, want string }{
		{`{"outcome":"not_ordered","ended":"checkout_changed"}`, "checkout_changed"},
		{`{"outcome":"not_ordered"}`, ""},
		{`{"outcome":"not_ordered","ended":"Your card 4242 4242 4242 4242 was declined.\nTry again"}`, ""},
		{`{"outcome":"not_ordered","ended":"` + strings.Repeat("a", 10<<10) + `"}`, ""},
		{`{"outcome":"ordered","last4":"4242","order_ref":"A-1","ended":"fill"}`, ""},
	} {
		r, api, rt := purchaseRig(t)
		rt.result = c.answer
		api.verdict = "not_ordered"
		r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-buy"})
		select {
		case <-api.pulledOnce:
		case <-time.After(5 * time.Second):
			t.Fatal("the pay was never pulled")
		}
		api.mu.Lock()
		got := api.pulled
		api.mu.Unlock()
		if len(got) != 1 || got[0].Ended != c.want {
			t.Errorf("%.60s: reported %+v", c.answer, got)
		}
	}
}

// Invariant: a purchase KIFF mints no card for is never paid
// Category: authority
// Attack: a case Card limits decided (no owner approval) goes on to planque's pay
// Refused: no card permit, so no card, no pay permit, and nothing sent but the describe
func TestAPurchaseWithNoCardPermitIsNotPaid(t *testing.T) {
	r, api, rt := purchaseRig(t)
	api.noCard = true
	call := r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-buy"})
	if call["state"] != "failed" || call["sent"] != "no" {
		t.Fatalf("the call: %v", call)
	}
	if len(rt.methods) != 0 || len(r.tool.tools) != 1 || strings.Contains(strings.Join(api.steps, ","), "pay-permit") {
		t.Fatalf("went on: methods %v, sent %v, steps %v", rt.methods, r.tool.tools, api.steps)
	}
}

// Invariant: the gateway never forwards a permit a taf supplied
// Category: authority
// Attack: a taf that minted a case's pay permit with its own key sends it as a header on its call, so the gateway carries it to planque
// Refused: the permit header planque gets is only the one KIFF answered for this call; a taf's own header never travels
func TestATafsOwnPermitHeaderIsNeverForwarded(t *testing.T) {
	r, _, rt := purchaseRig(t)
	r.headers = map[string]string{gateway.PermitHeader: "taf-minted-permit", "KIFF-Checkout-Describe": "taf-op"}
	r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-hdr"})
	for i, p := range r.tool.permits {
		if p == "taf-minted-permit" {
			t.Errorf("call %d carried the taf's permit", i)
		}
	}
	for i, d := range r.tool.payDescribes {
		if d == "taf-op" {
			t.Errorf("call %d carried the taf's describe header", i)
		}
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for i, p := range rt.permits {
		if p == "taf-minted-permit" {
			t.Errorf("relay method %d carried the taf's permit", i)
		}
	}
}

// Invariant: with purchases on, a pay that can't be a purchase case is never sent
// Category: authority
// Attack: browse_pay connected sealed (no permit) is decided as a plain money call and, once approved, sent straight to the shop with no case, no card of KIFF's and no planque check
// Refused: the call is refused before anything is recorded, decided, held or sent; with purchases off it's decided as any call
func TestASealedPayIsRefusedWithPurchasesOn(t *testing.T) {
	r, api, rt := purchaseRig(t)
	sealed := browsePayTool
	sealed.Mode, sealed.Audience = gateway.ModeSealed, ""
	r.gw.Catalog = catalog{sealed}
	call := r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-sealed"})
	if call["state"] != "refused" || call["sent"] != "no" {
		t.Fatalf("the sealed pay: %v", call)
	}
	if len(r.tool.tools) != 0 || len(rt.methods) != 0 || len(api.steps) != 0 || len(api.permits) != 0 {
		t.Fatalf("went on: sent %v, relay %v, steps %v, permits %v", r.tool.tools, rt.methods, api.steps, api.permits)
	}
}

// Invariant: a pay's end is looked for within the minute, and an early look that finds none ends nothing
// Category: truth of what's said
// Attack: a shop has its order in twenty-five seconds and its person hears nothing for three minutes; or the early look, met by a
// pay still at work, is the last one
// Refused: the first look comes within the minute, the others stay where they were, and each goes on until KIFF has its answer
func TestAPaysEndIsLookedForSoonAndUntilItsKnown(t *testing.T) {
	if want := []time.Duration{45 * time.Second, 3 * time.Minute, 12 * time.Minute}; !slices.Equal(gateway.DefaultPurchasePulls, want) {
		t.Errorf("the looks: %v, want %v", gateway.DefaultPurchasePulls, want)
	}
	r, api, _ := purchaseRig(t)
	r.gw.PurchasePulls = []time.Duration{0, time.Millisecond, 2 * time.Millisecond}
	api.waits = 1
	r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-buy"})
	for n := range 2 {
		select {
		case <-api.pulledOnce:
		case <-time.After(5 * time.Second):
			t.Fatalf("look %d never came", n+1)
		}
	}
	time.Sleep(50 * time.Millisecond) // a third would have come by now
	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.pulled) != 2 {
		t.Errorf("%d looks, want it to end with KIFF's answer at the second", len(api.pulled))
	}
}

// Invariant: a refused pay's word goes from the connection server to KIFF as it was signed, and only where no pay was handed over
// Category: money
// Attack: the gateway words a refusal itself, asks for one of a pay that's under way, or takes "no such word" for one
// Refused: it brings what it was given and nothing else; the taf's own answer has no word of it
func TestARefusedPaysSignedWordIsBroughtToKIFF(t *testing.T) {
	const word = `{"block":{"code":"checkout_changed"},"sig":"c2ln"}`
	refused := `{"content":[{"type":"text","text":"Not sent: the checkout changed."}],"isError":true,"structuredContent":{"refused_by":"connection","sent":false,"code":"checkout_changed"}}`
	for name, c := range map[string]struct {
		answer, refusal string
		brought         bool
	}{
		"refused with nothing sent":            {refused, word, true},
		"refused, and it has no word":          {refused, "", false},
		"handed over, whatever word there was": {"", word, false},
	} {
		r, api, rt := purchaseRig(t)
		rt.refusal = c.refusal
		if c.answer != "" {
			r.tool.answer = json.RawMessage(c.answer)
		}
		call := r.callNamed(t, "browse_pay", map[string]any{"url": "https://shop.example/checkout", "ref": "c7", gateway.OperationArg: "op-buy"})
		key, _ := call["invocation"].(string)
		if c.answer == "" {
			select {
			case <-api.pulledOnce:
			case <-time.After(5 * time.Second):
				t.Fatal("the pay was never pulled")
			}
		}
		api.mu.Lock()
		got := append([]string(nil), api.refused...)
		api.mu.Unlock()
		rt.mu.Lock()
		asked := append([]string(nil), rt.askedOf...)
		rt.mu.Unlock()
		if !c.brought {
			if len(got) != 0 {
				t.Errorf("%s: brought %v", name, got)
			}
			continue
		}
		if len(got) != 1 || !strings.HasSuffix(got[0], "|"+key+"|"+word) || len(asked) != 1 || !strings.Contains(asked[0], `"holder":"`+key+`"`) {
			t.Errorf("%s: brought %v, asked %v", name, got, asked)
		}
		if said, _ := json.Marshal(call); strings.Contains(string(said), "c2ln") {
			t.Errorf("%s: the taf was given it: %s", name, said)
		}
	}
}
