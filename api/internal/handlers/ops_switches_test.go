package handlers

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/operatoraudit"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/receipt"
	"github.com/kiff/cloud/api/internal/switches"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/usage"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// An operator turns a switch off and back on, each change audited with who,
// why and from → to; a reason is required; an unknown switch is refused; a
// key (an agent's or a taf's) changes none; every signed-in caller reads
// them, and that read has no write.
// Category: authority
// Attack: a runtime key turns purchases back on, or a switch changes with nothing recorded
func TestOperatorsFlipSwitchesAuditedAndKeysCant(t *testing.T) {
	audit := operatoraudit.NewMemoryStore()
	sw := &switches.MemoryStore{}
	h := NewOpsHandler([]string{opsSubject}, tenant.NewMemoryStore(), usage.NewMemoryStore(), receipt.NewMemoryStore(), nil, nil, nil,
		WithOpsControlPlane(audit, nil), WithOpsSwitches(sw))
	mux := http.NewServeMux()
	h.Register(mux)
	Switches{Store: sw}.Register(mux)
	call := func(method, path, body string, id auth.Identity) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req = req.WithContext(auth.WithIdentity(req.Context(), id))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	op := auth.Identity{Subject: opsSubject, Method: auth.MethodSession}
	if w := call(http.MethodPost, "/v1/ops/switches/purchases", `{"on": false, "reason": "a bad checkout read"}`, op); w.Code != http.StatusOK {
		t.Fatalf("off: %d %s", w.Code, w.Body)
	}
	if w := call(http.MethodPost, "/v1/ops/switches/purchases", `{"on": true}`, op); w.Code != http.StatusBadRequest {
		t.Fatalf("no reason: %d", w.Code)
	}
	if w := call(http.MethodPost, "/v1/ops/switches/purchase", `{"on": true, "reason": "x"}`, op); w.Code != http.StatusNotFound {
		t.Fatalf("an unknown switch: %d", w.Code)
	}
	// A key with an operator's subject never reaches the switch: the console
	// is a web session's (ops.go, gate).
	for _, key := range []auth.Identity{
		{Subject: opsSubject, Method: auth.MethodAPIKey, AgentID: "agt_buy", APIKey: true},
		{Subject: opsSubject, Method: auth.MethodAPIKey, APIKey: true},
	} {
		if w := call(http.MethodPost, "/v1/ops/switches/purchases", `{"on": true, "reason": "back on"}`, key); w.Code != http.StatusNotFound {
			t.Fatalf("a key turned a switch: %d %s", w.Code, w.Body)
		}
	}
	if w := call(http.MethodPost, "/v1/ops/switches/purchases", `{"on": true, "reason": "fixed"}`, op); w.Code != http.StatusOK {
		t.Fatalf("on: %d %s", w.Code, w.Body)
	}
	entries, _ := audit.List(context.Background(), "", 10)
	var flips []string
	for _, e := range entries {
		if e.Action == operatoraudit.ActionSwitch {
			flips = append(flips, e.OperatorSubject+" "+e.Reason)
			if e.Metadata["switch"] != "purchases" {
				t.Fatalf("audit metadata: %v", e.Metadata)
			}
		}
	}
	if len(flips) != 2 {
		t.Fatalf("audited flips: %v", flips)
	}
	// Anyone signed in reads; nobody signed out does; the read has no write.
	w := call(http.MethodGet, "/v1/switches", "", auth.Identity{Subject: "user_1", Method: auth.MethodSession})
	var read struct {
		Switches map[string]bool `json:"switches"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &read) != nil || !read.Switches["purchases"] || !read.Switches["door_sends"] {
		t.Fatalf("read: %d %s", w.Code, w.Body)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/switches", nil)
	out := httptest.NewRecorder()
	mux.ServeHTTP(out, req)
	if out.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", out.Code)
	}
	if w := call(http.MethodPost, "/v1/switches", `{"purchases": false}`, op); w.Code != http.StatusMethodNotAllowed && w.Code != http.StatusNotFound {
		t.Fatalf("a write on the read path: %d", w.Code)
	}
}

// With purchases switched off, or the switches unread, no purchase starts:
// refused purchases_paused before the checkout is even read.
// Category: authority
// Attack: a pay sent while an operator has purchases switched off, or while the switches can't be read
func TestNoPurchaseStartsWhilePurchasesAreSwitchedOff(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rule := &mandate.PurchaseRule{Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 10000, PerDay: 50000, PerHour: 3, PerDayCount: 5,
		Categories: []string{"stationery_office_supplies_printing_and_writing_paper"}, PriceRule: &mandate.PurchasePriceRule{UpTo: 200, For: []string{"shipping"}}}
	pay := &permit.Request{Tool: purchase.ToolBrowsePay, Audience: "https://planque.example/mcp/t1/g_web",
		Arguments: json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`)}
	block := signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", nil))
	run := func(sw *switches.MemoryStore) proposalResponse {
		f := &fakeOpener{rows: map[string]purchase.Row{}}
		h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
			purchaseOpening: &purchaseOpening{cases: f, rules: fakeRules{rule}, verify: checkoutVerifier(&key.PublicKey), switches: &switches.Reader{Store: sw}}}
		_, resp, _ := h.openPurchase(context.Background(), auth.Identity{Tenant: "t1", Subject: "agt_buy"},
			kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_web"}, pay, block)
		return resp
	}
	on := &switches.MemoryStore{}
	if resp := run(on); len(resp.Reasons) != 0 {
		t.Fatalf("switches on: %v %s", resp.Reasons, resp.Message)
	}
	off := &switches.MemoryStore{}
	_ = off.Set(context.Background(), switches.Switch{Name: switches.Purchases, On: false, Reason: "test"})
	down := &switches.MemoryStore{Fail: errors.New("down")}
	for name, sw := range map[string]*switches.MemoryStore{"switched off": off, "unread": down} {
		if resp := run(sw); len(resp.Reasons) != 1 || resp.Reasons[0] != reasonPurchasesPaused {
			t.Fatalf("%s: %v %s", name, resp.Reasons, resp.Message)
		}
	}
}

// With purchases switched off (or unread), an approved case gets no card and
// sends no pay: the money stops now, not only new purchases.
// Category: authority
// Attack: a switch flipped mid-incident while a case is already approved and executing
func TestAPausedSwitchStopsAnApprovedCasesCardAndPay(t *testing.T) {
	off := &switches.MemoryStore{}
	_ = off.Set(context.Background(), switches.Switch{Name: switches.Purchases, On: false, Reason: "test"})
	for name, sw := range map[string]*switches.MemoryStore{"switched off": off, "unread": {Fail: errors.New("down")}} {
		h := &ProposalsHandler{switches: &switches.Reader{Store: sw}}
		if got := h.purchaseCardRefusal(context.Background(), "t1", json.RawMessage(`{"case":{"case_id":"pc_1"}}`)); got != "purchases are paused right now; no card was made" {
			t.Fatalf("%s, the card: %q", name, got)
		}
		if got := h.purchasePayRefusal(context.Background(), "t1", json.RawMessage(`{"lease":{"case":"pc_1","version":1}}`)); got != "purchases are paused right now; nothing was sent" {
			t.Fatalf("%s, the pay: %q", name, got)
		}
	}
	on := &ProposalsHandler{switches: &switches.Reader{Store: &switches.MemoryStore{}}}
	if got := on.purchaseCardRefusal(context.Background(), "t1", json.RawMessage(`{}`)); got == "purchases are paused right now; no card was made" {
		t.Fatal("switched on, the card was refused as paused")
	}
}
