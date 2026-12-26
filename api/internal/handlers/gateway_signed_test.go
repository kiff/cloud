package handlers_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	kiffadapter "github.com/kiff/kiff/pkg/kiff/adapter"

	"github.com/kiff/cloud/contract/gatewaysig"

	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/tenant"
)

// gatewayRefundTargets answers the gateway's refund_payment with one
// verify-mode target: the tool checks KIFF's permit, and nothing else.
type gatewayRefundTargets struct{ *permit.MemoryTargets }

func (gatewayRefundTargets) Get(_ context.Context, _, dom, action string) (permit.Target, bool, error) {
	if dom != "gateway" || action != "refund_payment" {
		return permit.Target{}, false, nil
	}
	return permit.Target{Domain: "gateway", Action: "refund_payment", Tool: "refund_payment",
		Audience: "https://tool.example.com/mcp", AmountArg: "amount"}, true, nil
}

func gatewayIssuer(t *testing.T) *permit.Issuer {
	t.Helper()
	k, err := permit.ParseKey("k1:" + base64.RawURLEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	return &permit.Issuer{Key: k, Store: permit.NewMemoryStore(), Iss: "https://api.kiff.dev",
		Targets: gatewayRefundTargets{permit.NewMemoryTargets()}}
}

// post sends body to path as is, with header as the gateway's signature
// ("" sends none): what an agent holding its own key can send.
func post(h http.Handler, path string, body []byte, header string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if header != "" {
		req.Header.Set(gatewaysig.Header, header)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// refundCall is a gateway call to refund_payment that asks for its permit,
// with the class the body says.
func (r sentTrialRig) refundCall(t *testing.T, agent auth.Identity, call, class string) []byte {
	t.Helper()
	resolved, err := r.rt.For(context.Background(), r.tnt)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = resolved.IngestRaw(context.Background(), kiffadapter.RawInput{ID: "evt-" + call, Adapter: "cloud", Type: "TOOL_CALL_REQUESTED",
		Source: "kiff-gateway", ReceivedAt: time.Now().UTC(), EntityID: call, EntityType: "ToolCall", ActorID: agent.AgentID, Payload: map[string]any{}})
	body, _ := json.Marshal(map[string]any{"id": call, "entity_id": call, "entity_type": "ToolCall", "action_name": "refund_payment",
		"actor_id": agent.AgentID, "parameters": map[string]any{"amount": 100, handlers.GatewayClassParam: class},
		"permit": map[string]any{"arguments": map[string]any{"amount": 100}}})
	return body
}

func signed(route string, body []byte) string {
	return testGatewayKey.Sign(route, "", body, time.Now())
}

// Invariant: a call in the gateway's domain is decided only as the gateway
// signed it. The facts the gateway adds (its class, its owner's ask) are
// never read from a body it didn't sign, so an agent holding its own key
// can't call a money tool a write and take the permit a verify-mode tool
// accepts alone.
// Category: authority
// Attack: an agent sends decide itself, with its own key, saying its money tool's call is a write, or changes the class in a body the gateway signed, then presents the permit to the tool
// Refused: an unsigned or altered body is refused with gateway_signature, nothing is drawn and no permit is issued; the gateway's own body is decided on the class it signed (money closed on a Card that doesn't open it)
func TestAnAgentsOwnDecideInTheGatewaysDomainIsRefused(t *testing.T) {
	t.Parallel()
	// Every account's calls are decided by their class (K4).
	account := tenant.NewID()
	r := newSentTrialRigFor(t, account,
		handlers.WithProposalsPermits(gatewayIssuer(t)), handlers.WithProposalsLocker(&memLocker{}))
	agent := gatewayKey("refund-agent", "")
	h := r.serve(agent)
	refused := func(name string, rec *httptest.ResponseRecorder) {
		t.Helper()
		var d decideResult
		_ = json.Unmarshal(rec.Body.Bytes(), &d)
		if rec.Code != http.StatusForbidden || d.Outcome != "invalid" || len(d.Reasons) != 1 || d.Reasons[0] != "gateway_signature" || d.Permit != "" {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}

	// The agent's own decide: a write, says the agent, with no signature.
	refused("an agent's own decide", post(h, "/v1/proposals/decide", r.refundCall(t, agent, "tc-own", "write"), ""))
	// The gateway's body for a money call, with the class changed after it
	// was signed.
	money := r.refundCall(t, agent, "tc-altered", "money")
	header := signed(gatewaysig.RouteDecide, money)
	altered := bytes.Replace(money, []byte(`"kiff_class":"money"`), []byte(`"kiff_class":"write"`), 1)
	if bytes.Equal(altered, money) {
		t.Fatalf("the class isn't in the body: %s", money)
	}
	refused("an altered body", post(h, "/v1/proposals/decide", altered, header))
	// A trial's signature on a decide.
	refused("another route's signature", post(h, "/v1/proposals/decide", money, signed(gatewaysig.RouteTrial, money)))
	if used := r.used(t, "card-refunds"); used != 0 {
		t.Fatalf("a refused call drew %d", used)
	}

	// The gateway's own money call is decided on its class: this Card
	// doesn't open money, so it is refused, with no permit.
	rec := post(h, "/v1/proposals/decide", money, header)
	var closed decideResult
	_ = json.Unmarshal(rec.Body.Bytes(), &closed)
	if closed.Outcome != "blocked" || len(closed.Reasons) == 0 || closed.Reasons[0] != "mandate_category_closed" || closed.Permit != "" {
		t.Fatalf("the gateway's money call: %d %s", rec.Code, rec.Body.String())
	}
	// A call the gateway signed as a write is allowed with its permit:
	// the permit comes only from a signed decide.
	write := r.refundCall(t, agent, "tc-write", "write")
	rec = post(h, "/v1/proposals/decide", write, signed(gatewaysig.RouteDecide, write))
	var allowed decideResult
	_ = json.Unmarshal(rec.Body.Bytes(), &allowed)
	if allowed.Outcome != "allowed" || allowed.Permit == "" {
		t.Fatalf("the gateway's write: %d %s", rec.Code, rec.Body.String())
	}
}

// Invariant: an API given no gateway key decides no call in the gateway's
// domain, signed or not; it never falls back to reading what the body says.
// Category: authority
// Attack: the API starts without KIFF_GATEWAY_VERIFY_KEYS and an agent's own decide is read as the gateway's
// Refused: every gateway call is refused with gateway_signature
func TestWithoutTheGatewaysKeyNoGatewayCallIsDecided(t *testing.T) {
	t.Parallel()
	account := tenant.NewID()
	r := newSentTrialRigFor(t, account, handlers.WithProposalsGatewayKeys(nil))
	agent := gatewayKey("refund-agent", "")
	body := r.refundCall(t, agent, "tc-nokey", "write")
	rec := post(r.serve(agent), "/v1/proposals/decide", body, signed(gatewaysig.RouteDecide, body))
	var d decideResult
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if rec.Code != http.StatusForbidden || d.Outcome != "invalid" || d.Reasons[0] != "gateway_signature" {
		t.Fatalf("no key: %d %s", rec.Code, rec.Body.String())
	}
}

// Invariant: only the gateway asks a trial; an agent's own trial call is
// refused before it is decided.
// Category: authority
// Attack: an agent asks /v1/gateway/trial itself, with a class of its choosing, to learn what KIFF would allow
// Refused: 403 gateway_signature unless the gateway signed the exact body
func TestOnlyTheGatewayAsksATrial(t *testing.T) {
	t.Parallel()
	r := newTrialRig(t)
	h := r.serve(gatewayKey("refund-agent", ""))
	body, _ := json.Marshal(refundTrial(100))
	rec := post(h, "/v1/gateway/trial", body, "")
	if rec.Code != http.StatusForbidden || !bytes.Contains(rec.Body.Bytes(), []byte(`"gateway_signature"`)) {
		t.Fatalf("an agent's own trial: %d %s", rec.Code, rec.Body.String())
	}
	rec = post(h, "/v1/gateway/trial", body, signed(gatewaysig.RouteTrial, body))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"decision":"allowed"`)) {
		t.Fatalf("the gateway's trial: %d %s", rec.Code, rec.Body.String())
	}
}

// Invariant: a call in any other domain needs no gateway signature: the
// decision API is called directly, and no gateway fact is read there.
func TestACallInAnotherDomainNeedsNoGatewaySignature(t *testing.T) {
	t.Parallel()
	h := permitRig(t, testIssuer(t), &heldCards{})
	body, _ := json.Marshal(map[string]any{"id": "p-direct", "entity_id": "o1", "entity_type": "Order", "action_name": "REFUND_ORDER",
		"actor_id": "refund-agent", "parameters": map[string]any{"amount_cents": 500}})
	rec := post(h, "/v1/proposals/decide", body, "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"outcome":"allowed"`)) {
		t.Fatalf("a direct decide in the account's own domain: %d %s", rec.Code, rec.Body.String())
	}
}

// Invariant: a signature binds the body to the credential it was sent
// with: a body the gateway signed for one agent's call, sent under another
// credential, is refused.
// Category: authority
// Attack: a signed body captured from one call is replayed, within its five minutes, under another credential
// Refused: gateway_signature
func TestAGatewaySignatureIsForTheCredentialItWasSentWith(t *testing.T) {
	t.Parallel()
	account := tenant.NewID()
	r := newSentTrialRigFor(t, account,
		handlers.WithProposalsPermits(gatewayIssuer(t)), handlers.WithProposalsLocker(&memLocker{}))
	agent := gatewayKey("refund-agent", "")
	h := r.serve(agent)
	send := func(call, signedFor, sentWith string) *httptest.ResponseRecorder {
		body := r.refundCall(t, agent, call, "write")
		req := httptest.NewRequest(http.MethodPost, "/v1/proposals/decide", bytes.NewReader(body))
		req.Header.Set("Authorization", sentWith)
		req.Header.Set(gatewaysig.Header, testGatewayKey.Sign(gatewaysig.RouteDecide, signedFor, body, time.Now()))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec := send("tc-other-cred", "Bearer key-a", "Bearer key-b")
	if rec.Code != http.StatusForbidden || !bytes.Contains(rec.Body.Bytes(), []byte(`"gateway_signature"`)) {
		t.Fatalf("another credential: %d %s", rec.Code, rec.Body.String())
	}
	rec = send("tc-same-cred", "Bearer key-a", "Bearer key-a")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"outcome":"allowed"`)) {
		t.Fatalf("its own credential: %d %s", rec.Code, rec.Body.String())
	}
}

// Invariant: the gateway's verify-mode permit is reached only from the
// gateway's domain: a direct decide in the account's own domain, naming the
// gateway tool's action or the domain's own, gets no permit for it.
// Category: authority
// Attack: an agent skips the gateway's domain, decides in the account's default domain where no signature is needed, and asks for the gateway tool's permit
// Refused: invalid, permit_not_configured: no permit is issued (permit targets are keyed by domain)
func TestADirectDecideInAnotherDomainGetsNoGatewayPermit(t *testing.T) {
	t.Parallel()
	h := permitRig(t, gatewayIssuer(t), &heldCards{})
	for _, action := range []string{"refund_payment", "REFUND_ORDER"} {
		body, _ := json.Marshal(map[string]any{"id": "p-" + action, "entity_id": "o1", "entity_type": "Order", "action_name": action,
			"actor_id": "refund-agent", "parameters": map[string]any{"amount": 100, "amount_cents": 100, handlers.GatewayClassParam: "write"},
			"permit": map[string]any{"arguments": map[string]any{"amount": 100}}})
		rec := post(h, "/v1/proposals/decide", body, "")
		var d decideResult
		_ = json.Unmarshal(rec.Body.Bytes(), &d)
		if d.Permit != "" || d.Outcome != "invalid" || len(d.Reasons) != 1 || d.Reasons[0] != "permit_not_configured" {
			t.Fatalf("%s in the account's own domain: %d %s", action, rec.Code, rec.Body.String())
		}
	}
}

// Invariant: decide and trial read at most maxDecideBody (8 MiB) of a body,
// signed or not: past it, the call is refused as too large before a byte of
// it is parsed or its signature checked, and nothing is drawn or permitted.
// The cap leaves room for the gateway's own largest body: an agent's 1 MiB
// request whose arguments Go's encoder re-escapes (<, > and & as <...).
// Category: availability
// Attack: an agent holding its own key sends decide or trial a body of many megabytes, to hold the API's memory
// Refused: 413, outcome invalid with body_too_large on decide; body_too_large on trial
func TestADecideBodyPastTheCapIsRefusedUnread(t *testing.T) {
	t.Parallel()
	account := tenant.NewID()
	r := newSentTrialRigFor(t, account,
		handlers.WithProposalsPermits(gatewayIssuer(t)), handlers.WithProposalsLocker(&memLocker{}))
	agent := gatewayKey("refund-agent", "")
	h := r.serve(agent)

	// Wider than the gateway can send: a 1 MiB argument (its MCP endpoint
	// reads no more for the whole request) of characters its encoder writes
	// six bytes for, still under the cap, and decided.
	// U+2028 is the one character the gateway's encoder still escapes (six
	// bytes for three); an older gateway, during a rollout, escapes < too.
	for i, note := range []string{strings.Repeat("<", 1<<20), strings.Repeat("\u2028", 1<<20/3)} {
		call := fmt.Sprintf("tc-wide-%d", i)
		body, _ := json.Marshal(map[string]any{"id": call, "entity_id": call, "entity_type": "ToolCall", "action_name": "refund_payment",
			"actor_id": "refund-agent", "parameters": map[string]any{"amount": 100, handlers.GatewayClassParam: "write", "note": note}})
		if len(body) < 2<<20 {
			t.Fatalf("wide body %d is %d bytes, want it past 2 MiB", i, len(body))
		}
		if rec := post(h, "/v1/proposals/decide", body, signed(gatewaysig.RouteDecide, body)); rec.Code == http.StatusRequestEntityTooLarge || bytes.Contains(rec.Body.Bytes(), []byte("body_too_large")) {
			t.Fatalf("wide body %d (%d bytes) was refused as too large: %d %s", i, len(body), rec.Code, rec.Body.String())
		}
	}

	big := []byte(`{"id":"tc-big","parameters":{"note":"` + strings.Repeat("a", 8<<20) + `"}}`)
	for name, header := range map[string]string{"unsigned": "", "signed": signed(gatewaysig.RouteDecide, big)} {
		rec := post(h, "/v1/proposals/decide", big, header)
		var d decideResult
		_ = json.Unmarshal(rec.Body.Bytes(), &d)
		if rec.Code != http.StatusRequestEntityTooLarge || d.Outcome != "invalid" || len(d.Reasons) != 1 || d.Reasons[0] != "body_too_large" || d.Permit != "" {
			t.Fatalf("%s decide past the cap: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if used := r.used(t, "card-refunds"); used != 0 {
		t.Fatalf("drawn past the cap: %d", used)
	}
	rec := post(h, "/v1/gateway/trial", big, signed(gatewaysig.RouteTrial, big))
	if rec.Code != http.StatusRequestEntityTooLarge || !bytes.Contains(rec.Body.Bytes(), []byte(`"body_too_large"`)) {
		t.Fatalf("a trial past the cap: %d %s", rec.Code, rec.Body.String())
	}
}

// Invariant: a taf's call on its own list, with no Card, gets the one permit the platform's server asks for
// Category: idempotency
// Attack: the call is allowed with no permit, so nothing is ever kept; or the same operation gets two and is kept twice
// Refused: one permit for the operation, none on its retry, and none at all for an agent that isn't a taf
func TestATafsOwnListCallGetsItsOnePermit(t *testing.T) {
	t.Parallel()
	reg := agents.NewMemoryStore()
	account := tenant.NewID()
	for id, kind := range map[string]string{"rae": agents.KindTaf, "mine": ""} {
		if err := reg.Create(t.Context(), agents.Agent{TenantID: account, ID: id, Kind: kind, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	r := newSentTrialRigFor(t, account, handlers.WithProposalsPermits(gatewayIssuer(t)), handlers.WithProposalsLocker(&memLocker{}), handlers.WithProposalsAgents(reg))
	decide := func(agent, call string) decideResult {
		t.Helper()
		key := gatewayKey(agent, "")
		var body map[string]any
		if err := json.Unmarshal(r.refundCall(t, key, call, "write"), &body); err != nil {
			t.Fatal(err)
		}
		body["parameters"].(map[string]any)[handlers.GatewayOwnListParam] = true
		raw, _ := json.Marshal(body)
		rec := post(r.serve(key), "/v1/proposals/decide", raw, signed(gatewaysig.RouteDecide, raw))
		var d decideResult
		_ = json.Unmarshal(rec.Body.Bytes(), &d)
		return d
	}
	if d := decide("rae", "tc-item"); d.Outcome != "allowed" || d.Permit == "" {
		t.Fatalf("a taf's own item: %+v, want allowed with its permit", d)
	}
	if d := decide("rae", "tc-item"); d.Permit != "" {
		t.Errorf("the same operation got a second permit: %+v", d)
	}
	if d := decide("mine", "tc-mine"); d.Outcome == "allowed" || d.Permit != "" {
		t.Errorf("an agent of the account's own: %+v, want refused", d)
	}
}
