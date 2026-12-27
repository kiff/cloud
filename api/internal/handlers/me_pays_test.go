package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/proposals"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// fakePays is the gateway's outcomes with a pay's read, as purchase.PostgresPayOutcomes.
type fakePays struct {
	pays  map[string]purchase.PayStatus
	err   error
	asked []string
}

func (f *fakePays) Outcomes(context.Context, string, []string) (map[string]tooloutcome.Outcome, error) {
	return map[string]tooloutcome.Outcome{}, nil
}

func (f *fakePays) Pay(_ context.Context, _ string, id string) (purchase.PayStatus, error) {
	f.asked = append(f.asked, id)
	return f.pays[id], f.err
}

func paysRig(t *testing.T, pays *fakePays, id auth.Identity) http.Handler {
	t.Helper()
	at := time.Date(2026, 12, 3, 13, 18, 44, 0, time.UTC)
	reader := proposals.NewMemoryReader()
	for _, r := range []proposals.DecisionRow{
		{ProposalID: "p-pay", ActorID: "agent_buyer", ActionName: "browse_pay", Outcome: "allowed", CreatedAt: at},
		{ProposalID: "p-pay-marked", ActorID: "agent_buyer", ActionName: "browse_pay_k3f9", Outcome: "allowed", CreatedAt: at},
		{ProposalID: "p-refused", ActorID: "agent_buyer", ActionName: "browse_pay", Outcome: "refused", CreatedAt: at},
		{ProposalID: "p-send", ActorID: "agent_buyer", ActionName: "send_email", Outcome: "allowed", CreatedAt: at},
		{ProposalID: "p-other", ActorID: "agent_other", ActionName: "browse_pay", Outcome: "allowed", CreatedAt: at},
	} {
		reader.Append("t1", r)
	}
	reader.Append("t2", proposals.DecisionRow{ProposalID: "p-tenant2", ActorID: "agent_buyer", ActionName: "browse_pay", Outcome: "allowed", CreatedAt: at})
	h := handlers.NewControlsHandler(domain.NewMemoryControlStore(), nil, handlers.WithControlsDecisionsReader(reader), handlers.WithControlsToolOutcomes(pays))
	mux := http.NewServeMux()
	h.Register(mux)
	return withFakeIdentity(mux, id)
}

func getPay(t *testing.T, h http.Handler, id string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me/pays/"+id, nil))
	return rec.Code, rec.Body.String()
}

var buyerKey = auth.Identity{Tenant: "t1", Subject: "agent_buyer", AgentID: "agent_buyer", APIKey: true, Method: auth.MethodAPIKey}

// Invariant: a taf's key reads only its own pays, and only how each ended, with what was paid: nothing the call carried
// Category: authz
// Attack: a taf's key reads another taf's pay, another account's, or a call that isn't a pay, by guessing its id;
// or learns from the answer which of those it was
// Refused: one 404 for every pay the key can't read, the same body whatever the reason, and the outcome is never read
func TestPays_AKeyReadsOnlyItsOwnPay(t *testing.T) {
	t.Parallel()
	pays := &fakePays{pays: map[string]purchase.PayStatus{
		"p-pay":        {Status: tooloutcome.Done, Money: purchase.PayCaptured},
		"p-pay-marked": {Status: tooloutcome.Unknown, Asked: true},
		"p-other":      {Status: tooloutcome.Done, Money: purchase.PayCaptured},
		"p-tenant2":    {Status: tooloutcome.Done, Money: purchase.PayCaptured},
	}}
	h := paysRig(t, pays, buyerKey)

	code, body := getPay(t, h, "p-pay")
	if code != 200 {
		t.Fatalf("own pay: %d %s", code, body)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"proposal": "p-pay", "status": "done", "asked": false, "money": "captured"}
	if len(got) != len(want) {
		t.Fatalf("own pay answers %v, want only %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("own pay %s = %v, want %v (%s)", k, got[k], v, body)
		}
	}
	code, body = getPay(t, h, "p-pay-marked")
	if code != 200 || body != `{"proposal":"p-pay-marked","status":"unknown","asked":true}`+"\n" {
		t.Fatalf("own marked pay: %d %s", code, body)
	}

	_, none := getPay(t, h, "p-nothing")
	for _, id := range []string{"p-nothing", "p-other", "p-tenant2", "p-send", "p-refused", "%20p-pay"} {
		code, body := getPay(t, h, id)
		if code != http.StatusNotFound || body != none {
			t.Errorf("%s: %d %s, want the same 404 as an unknown id (%s)", id, code, body, none)
		}
	}
	for _, id := range pays.asked {
		if id != "p-pay" && id != "p-pay-marked" {
			t.Errorf("the outcome of %s was read for a key that can't read it", id)
		}
	}
}

// Invariant: a pay not bought answers the step it ended at as its status read gives it, and nothing more
// Category: injection
// Attack: why a pay bought nothing told to the taf as anything but a step's name, or on a pay that wasn't refused
// Refused: ended is answered only as PayStatus has it (a step on contract's list, for a not-bought pay), and absent otherwise
func TestPays_ANotBoughtPayAnswersItsStep(t *testing.T) {
	t.Parallel()
	pays := &fakePays{pays: map[string]purchase.PayStatus{
		"p-pay":        {Status: tooloutcome.RefusedByTool, Ended: "checkout_changed"},
		"p-pay-marked": {Status: tooloutcome.RefusedByTool},
	}}
	h := paysRig(t, pays, buyerKey)
	if code, body := getPay(t, h, "p-pay"); code != 200 || body != `{"proposal":"p-pay","status":"refused_by_tool","asked":false,"ended":"checkout_changed"}`+"\n" {
		t.Fatalf("not bought at a step: %d %s", code, body)
	}
	if code, body := getPay(t, h, "p-pay-marked"); code != 200 || body != `{"proposal":"p-pay-marked","status":"refused_by_tool","asked":false}`+"\n" {
		t.Fatalf("not bought, no step: %d %s", code, body)
	}
}

// Invariant: what was paid stands beside a money, in the currency's own decimals
// Category: money
// Attack: 250 read as 250 euros, or 500 yen as 5
// Refused: the sum goes with how many decimals it has, and a pay with none says no sum
func TestPays_APayWithNothingBoughtSaysWhatWasTakenAllTheSame(t *testing.T) {
	t.Parallel()
	pays := &fakePays{pays: map[string]purchase.PayStatus{"p-pay": {Status: tooloutcome.RefusedByTool, Ended: "checkout_changed",
		Charged: &tooloutcome.Charge{Amount: 1200, Scale: 2, Currency: "EUR", Shop: "Test Pens"}}}}
	code, body := getPay(t, paysRig(t, pays, buyerKey), "p-pay")
	if want := `"charged":{"amount":1200,"scale":2,"currency":"EUR","shop":"Test Pens"},"charged_words":"Test Pens charged €12.00 after this purchase was over."`; code != http.StatusOK || !strings.Contains(body, want) {
		t.Errorf("%d %s", code, body)
	}
}

func TestPays_ADonePayAnswersWhatWasPaid(t *testing.T) {
	t.Parallel()
	pays := &fakePays{pays: map[string]purchase.PayStatus{
		"p-pay":        {Status: tooloutcome.Done, Money: purchase.PayCaptured, Paid: &purchase.Paid{Shop: "Test Pens", Currency: "EUR", Total: 250}},
		"p-pay-marked": {Status: tooloutcome.Done, Money: purchase.PayAuthorized, Paid: &purchase.Paid{Shop: "Pen Tei", Currency: "JPY", Total: 500}},
	}}
	h := paysRig(t, pays, buyerKey)
	for id, want := range map[string]string{
		"p-pay":        `{"proposal":"p-pay","status":"done","asked":false,"money":"captured","paid":{"amount":250,"scale":2,"currency":"EUR","shop":"Test Pens"}}`,
		"p-pay-marked": `{"proposal":"p-pay-marked","status":"done","asked":false,"money":"authorized","paid":{"amount":500,"scale":0,"currency":"JPY","shop":"Pen Tei"}}`,
	} {
		if code, body := getPay(t, h, id); code != 200 || body != want+"\n" {
			t.Errorf("%s: %d %s", id, code, body)
		}
	}
	// A shop's page names it: as a name, on one line, or not at all.
	for shop, want := range map[string]string{"Test\n\u202ePens\" (https://a.example)": `"shop":"Test Pens https //a.example"`, "\u200b": "",
		strings.Repeat("a", 90): `"shop":"` + strings.Repeat("a", 59) + `…"`} {
		pays.pays["p-pay"] = purchase.PayStatus{Status: tooloutcome.Done, Money: purchase.PayCaptured, Paid: &purchase.Paid{Shop: shop, Currency: "EUR", Total: 250}}
		if _, body := getPay(t, h, "p-pay"); strings.Contains(body, `"paid"`) != (want != "") || !strings.Contains(body, want) || !strings.Contains(body, `"money":"captured"`) {
			t.Errorf("%q: %s", shop, body)
		}
	}
}

// Invariant: only an agent's key reads a pay this way, and a failed read is never an outcome
// Category: authz
// Attack: a person's session, or a runtime key bound to no agent, reads an agent's pays; or an outage reads as
// "sending" or as settled
// Refused: 403 without an agent; 503 when the outcome can't be read, so the caller reads again later
func TestPays_OnlyAnAgentsKeyAndNoGuess(t *testing.T) {
	t.Parallel()
	person := auth.Identity{Tenant: "t1", Subject: "owner", Method: auth.MethodSession}
	if code, body := getPay(t, paysRig(t, &fakePays{}, person), "p-pay"); code != http.StatusForbidden {
		t.Fatalf("a person: %d %s", code, body)
	}
	unbound := auth.Identity{Tenant: "t1", Subject: "rt", APIKey: true, Method: auth.MethodAPIKey}
	if code, body := getPay(t, paysRig(t, &fakePays{}, unbound), "p-pay"); code != http.StatusForbidden {
		t.Fatalf("an unbound key: %d %s", code, body)
	}
	code, body := getPay(t, paysRig(t, &fakePays{err: errors.New("down")}, buyerKey), "p-pay")
	if code != http.StatusServiceUnavailable || body == "" {
		t.Fatalf("outcome unreadable: %d %s", code, body)
	}
}

// The route is a runtime key's only as an agent's: the policy lets an agent's key reach it, and nothing else of the
// pays.
func TestPays_RouteIsAnAgentKeysOnly(t *testing.T) {
	t.Parallel()
	if got := auth.RuntimeKeyRules["GET /v1/me/pays/{proposal}"]; got != auth.AgentKeyOnly {
		t.Fatalf("GET /v1/me/pays/{proposal} is %v for runtime keys, want AgentKeyOnly", got)
	}
}
