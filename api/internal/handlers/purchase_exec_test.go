package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/purchase"
)

type fakeExec struct {
	mu       sync.Mutex
	row      purchase.Row
	checkout json.RawMessage
	page     purchase.PayPage
	approval string
	leased   string
	card     string
	sub      *purchase.Submission
	minted   map[string]string
	byCard   bool
	// earlier is another pay for the same things that isn't settled, and earlierErr that it couldn't be read.
	earlier    *purchase.Unsettled
	earlierErr error
	// endedMeanwhile is that the case ended between the look at it and its permit's mark.
	endedMeanwhile bool
}

func (f *fakeExec) UnsettledBefore(context.Context, purchase.Case) (*purchase.Unsettled, error) {
	return f.earlier, f.earlierErr
}

func (f *fakeExec) StillExecuting(_ context.Context, _, _ string, _ int, holder string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.endedMeanwhile && f.row.State == purchase.StateExecuting && f.row.LeaseHolder == holder, nil
}

func (f *fakeExec) CardDecided(context.Context, string, string, int) (bool, error) {
	return f.byCard, nil
}

func (f *fakeExec) KeepMinted(_ context.Context, _, op, token string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.minted == nil {
		f.minted = map[string]string{}
	}
	if _, ok := f.minted[op]; !ok {
		f.minted[op] = token
	}
	return nil
}
func (f *fakeExec) Minted(_ context.Context, _, op string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.minted[op], nil
}

func (f *fakeExec) Lease(_ context.Context, _, _ string, _ int, holder string) (purchase.Row, bool, error) {
	if f.row.State != purchase.StateApproved {
		return f.row, false, nil
	}
	if f.earlier != nil {
		return f.row, false, purchase.ErrUnsettled
	}
	f.row.State, f.row.LeaseHolder, f.leased = purchase.StateExecuting, holder, holder
	return f.row, true, nil
}
func (f *fakeExec) AttachCard(_ context.Context, _, _ string, _ int, card string) error {
	if f.row.IssuedCard != "" {
		return errors.New("the case can't take a card now")
	}
	f.card, f.row.IssuedCard = card, card
	return nil
}
func (f *fakeExec) Pay(context.Context, string, string, int) (purchase.Row, json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.row, f.checkout, nil
}
func (f *fakeExec) PageOf(context.Context, string, string, int) (purchase.PayPage, error) {
	return f.page, nil
}
func (f *fakeExec) OwnerApproval(context.Context, string, string, int) (string, error) {
	return f.approval, nil
}
func (f *fakeExec) Submitted(_ context.Context, tenant, caseID string, version int, holder, grant, assignment string) error {
	f.sub = &purchase.Submission{Tenant: tenant, Agent: f.row.Case.Agent, CaseID: caseID, Version: version, Holder: holder, Grant: grant, Assignment: assignment}
	return nil
}
func (f *fakeExec) SubmissionsOf(context.Context, string, int) ([]purchase.Submission, error) {
	if f.sub == nil {
		return nil, nil
	}
	return []purchase.Submission{*f.sub}, nil
}
func (f *fakeExec) Submission(_ context.Context, _, _ string, _ int, holder, assignment string) (purchase.Submission, error) {
	if f.sub == nil || f.sub.Holder != holder || f.sub.Assignment != assignment {
		return purchase.Submission{}, purchase.ErrNotExecuting
	}
	return *f.sub, nil
}

type fakeSettle struct{ got *purchase.Pulled }

func (f *fakeSettle) Settle(_ context.Context, _ purchase.Submission, p purchase.Pulled) (purchase.Verdict, error) {
	f.got = &p
	return purchase.VerdictOrdered, nil
}

const execTenant, execHolder, execAgent = "t_acme", "pay_call_1", "agt_taf"

func execIssuer(t *testing.T) *permit.Issuer {
	t.Helper()
	k, err := permit.ParseKey("k1:" + base64.RawURLEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	return &permit.Issuer{Key: k, Store: permit.NewMemoryStore(), Iss: "https://api.kiff.dev"}
}

func execRig(t *testing.T, approval string) (*fakeExec, func(agent, method, path, body string) (int, string)) {
	t.Helper()
	return execRigPaused(t, approval, nil)
}

func execRigPaused(t *testing.T, approval string, paused func(context.Context) bool) (*fakeExec, func(agent, method, path, body string) (int, string)) {
	t.Helper()
	return execRigSettled(t, approval, paused, &fakeSettle{})
}

func execRigSettled(t *testing.T, approval string, paused func(context.Context) bool, settle *fakeSettle, with ...func(*PurchaseExec)) (*fakeExec, func(agent, method, path, body string) (int, string)) {
	t.Helper()
	caseID := purchase.CaseIDFor(execTenant, execHolder)
	now := time.Now()
	row := purchase.Row{Case: purchase.Case{Tenant: execTenant, Agent: execAgent, CaseID: caseID, Version: 1, Currency: "EUR", Price: purchase.Price{Total: 250},
		Card: purchase.CardRef{ID: "card_9", Version: 1}, Merchant: purchase.Merchant{Site: "shop.example"}},
		Digest: "sha256:x", State: purchase.StateApproved, ValidUntil: now.Add(10 * time.Minute)}
	store := &fakeExec{row: row, checkout: json.RawMessage(`{"lines":[],"total":"2.50","currency":"EUR"}`), approval: approval,
		page: purchase.PayPage{Audience: "https://planque.test/mcp/" + execTenant + "/grt_1", URL: "https://shop.example/pay", Ref: "e7"}}
	h := &PurchaseExec{Store: store, Settle: settle, Permits: execIssuer(t), Tenants: purchase.ParseTenants(purchase.AllTenants), Paused: paused}
	for _, w := range with {
		w(h)
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return store, func(agent, method, path, body string) (int, string) {
		r := httptest.NewRequest(method, "/v1/purchases/"+caseID+path, strings.NewReader(body))
		r = r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{Tenant: execTenant, APIKey: true, AgentID: agent}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
}

// claimsOf is a permit's claims, unverified (the test reads what was minted).
func claimsOf(t *testing.T, tok string) map[string]any {
	t.Helper()
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("not a permit: %q", tok)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c map[string]any
	_ = json.Unmarshal(raw, &c)
	return c
}

const holderBody = `{"version":1,"holder":"` + execHolder + `"}`

// Invariant: a purchase its Card decided is executed while that Card stands, and its permits say who decided
// Category: money
// Attack: the Card is changed, ended or paused after the decision: before the lease, before the card, or before the pay; or a
// case nobody decided is executed on its word
// Refused: the next step, each time, with nothing minted; no permit ever names both an approval and the Card
func TestAPurchaseItsCardDecidedRunsWhileThatCardStands(t *testing.T) {
	stands := error(nil)
	rig := func(byCard bool) (*fakeExec, func(agent, method, path, body string) (int, string)) {
		stands = nil
		store, call := execRigSettled(t, "", nil, &fakeSettle{}, func(h *PurchaseExec) { h.ByCard = func(context.Context, purchase.Row) error { return stands } })
		store.byCard = byCard
		return store, call
	}
	gone := purchase.ErrCardGone
	store, call := rig(true)
	if code, body := call(execAgent, "POST", "/lease", holderBody); code != http.StatusOK {
		t.Fatalf("lease: %d %s", code, body)
	}
	stands = gone
	if code, body := call(execAgent, "POST", "/card-permit", holderBody); code != http.StatusConflict || len(store.minted) != 0 {
		t.Fatalf("a card for a Card that's gone: %d %s", code, body)
	}
	stands = nil
	code, body := call(execAgent, "POST", "/card-permit", holderBody)
	if code != http.StatusOK {
		t.Fatalf("card permit: %d %s", code, body)
	}
	says := func(body string) {
		t.Helper()
		var out struct{ Permit string }
		_ = json.Unmarshal([]byte(body), &out)
		d := claimsOf(t, out.Permit)["authorization_details"].([]any)[0].(map[string]any)
		if _, named := d["approval"]; named || d["decided_by"] != "card_limits" {
			t.Errorf("its permit: %v", d)
		}
	}
	says(body)
	if code, _ := call(execAgent, "POST", "/card", `{"version":1,"holder":"`+execHolder+`","card_id":"ic_1"}`); code != http.StatusNoContent {
		t.Fatalf("the card recorded: %d", code)
	}
	stands = gone
	if code, body := call(execAgent, "POST", "/pay", holderBody); code != http.StatusConflict || len(store.minted) != 1 {
		t.Fatalf("a pay for a Card that's gone: %d %s", code, body)
	}
	stands = nil
	if code, body = call(execAgent, "POST", "/pay", holderBody); code != http.StatusOK {
		t.Fatalf("pay permit: %d %s", code, body)
	}
	says(body)

	for name, c := range map[string]struct {
		byCard bool
		stands error
	}{"its Card gone before the lease": {true, gone}, "nobody decided it": {false, nil}} {
		store, call := rig(c.byCard)
		stands = c.stands
		if code, body := call(execAgent, "POST", "/lease", holderBody); code != http.StatusConflict || store.leased != "" {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	// Its owner's own approval never asks the Card, and says nothing of it.
	stands = gone
	_, call = execRigSettled(t, "exc_owner", nil, &fakeSettle{}, func(h *PurchaseExec) { h.ByCard = func(context.Context, purchase.Row) error { return stands } })
	if code, body := call(execAgent, "POST", "/lease", holderBody); code != http.StatusOK {
		t.Fatalf("an owner's approval: %d %s", code, body)
	}
	if _, body = call(execAgent, "POST", "/card-permit", holderBody); strings.Contains(body, "error") {
		t.Fatal(body)
	}
	var out struct{ Permit string }
	_ = json.Unmarshal([]byte(body), &out)
	if d := claimsOf(t, out.Permit)["authorization_details"].([]any)[0].(map[string]any); d["approval"] != "exc_owner" || d["decided_by"] != nil {
		t.Errorf("an approved one's permit: %v", d)
	}
}

// The case's chain, each permit minted from the case alone, once: lease,
// the card's permit (its CardArgs, planque's card audience, the owner's
// approval), the card recorded, the pay's permit (the case's page, the
// relay's audience, its op, the purchase naming that card), submitted,
// pulled. A second mint of either is refused.
func TestACasesPermitsAreMintedFromTheCaseOnce(t *testing.T) {
	store, call := execRig(t, "exc_owner")
	if code, body := call(execAgent, "POST", "/lease", holderBody); code != http.StatusOK || !strings.Contains(body, `"card_args"`) {
		t.Fatalf("lease: %d %s", code, body)
	}
	if code, _ := call(execAgent, "POST", "/pay", holderBody); code != http.StatusConflict {
		t.Errorf("the pay before the card: %d", code)
	}
	code, body := call(execAgent, "POST", "/card-permit", holderBody)
	if code != http.StatusOK {
		t.Fatalf("card permit: %d %s", code, body)
	}
	var card struct {
		Arguments json.RawMessage `json:"arguments"`
		Permit    string          `json:"permit"`
	}
	_ = json.Unmarshal([]byte(body), &card)
	want, _ := purchase.CardArgs(store.row, time.Now())
	if !sameJSONBytes(card.Arguments, want) {
		t.Errorf("the card's arguments aren't CardArgs: %s", card.Arguments)
	}
	c := claimsOf(t, card.Permit)
	d := c["authorization_details"].([]any)[0].(map[string]any)
	if c["aud"] != "https://planque.test/thune/cards" || d["tool"] != "issue_card" || d["approval"] != "exc_owner" || d["op"] != execHolder+":card" || c["sub"] != execAgent {
		t.Errorf("the card's permit: %v", c)
	}
	// Asked again by the same holder: the same permit, never a second.
	if code, again := call(execAgent, "POST", "/card-permit", holderBody); code != http.StatusOK || !strings.Contains(again, card.Permit) {
		t.Errorf("the card permit asked again: %d", code)
	}
	if code, _ := call(execAgent, "POST", "/card", `{"version":1,"holder":"`+execHolder+`","card_id":"ic_1"}`); code != http.StatusNoContent {
		t.Fatalf("the card recorded: %d", code)
	}
	code, body = call(execAgent, "POST", "/pay", holderBody)
	if code != http.StatusOK {
		t.Fatalf("pay permit: %d %s", code, body)
	}
	var pay struct {
		Arguments map[string]any `json:"arguments"`
		Permit    string         `json:"permit"`
	}
	_ = json.Unmarshal([]byte(body), &pay)
	p := pay.Arguments["purchase"].(map[string]any)
	if pay.Arguments["url"] != "https://shop.example/pay" || pay.Arguments["ref"] != "e7" || pay.Arguments["planque_op"] != execHolder+":pay" || p["card_id"] != "ic_1" {
		t.Errorf("the pay's arguments: %v", pay.Arguments)
	}
	c = claimsOf(t, pay.Permit)
	d = c["authorization_details"].([]any)[0].(map[string]any)
	if c["aud"] != store.page.Audience || d["tool"] != "browse_pay" || d["approval"] != "exc_owner" || d["op"] != execHolder+":pay" {
		t.Errorf("the pay's permit: %v", c)
	}
	raw, _ := json.Marshal(pay.Arguments)
	if sum, _ := permit.ArgsSHA256(raw); d["args_sha256"] != sum {
		t.Errorf("the permit isn't for these arguments")
	}
	// The pay's permit signs the case's own amount as planque's pins: its
	// total in minor units and its currency, nothing else.
	if d["does"] != "change" {
		t.Errorf("the pay does %v, want a change: planque would cut what it answers as a look", d["does"])
	}
	if pins, _ := json.Marshal(d["pins"]); string(pins) != `{"checkout_currency":"EUR","checkout_total_minor":"250"}` {
		t.Errorf("the pay's pins: %s", pins)
	}
	if code, again := call(execAgent, "POST", "/pay", holderBody); code != http.StatusOK || !strings.Contains(again, pay.Permit) {
		t.Errorf("the pay permit asked again: %d", code)
	}
}

// Invariant: a pay's permit leaves KIFF only while its case executes
// Category: money
// Attack: the ask for the permit stalls past the case's lease, KIFF ends the case as never paid, with its room given back, and the
// permit goes out after
// Refused: the case is read again once the permit is marked, and an ended one's permit isn't given out, then or when asked again
func TestAPaysPermitIsntGivenForACaseThatEndedMeanwhile(t *testing.T) {
	store, call := execRig(t, "exc_owner")
	call(execAgent, "POST", "/lease", holderBody)
	call(execAgent, "POST", "/card-permit", holderBody)
	call(execAgent, "POST", "/card", `{"version":1,"holder":"`+execHolder+`","card_id":"ic_1"}`)
	store.endedMeanwhile = true
	for range 2 {
		if code, body := call(execAgent, "POST", "/pay", holderBody); code != http.StatusConflict || strings.Contains(body, "permit\":") {
			t.Fatalf("a permit for a case that ended: %d %s", code, body)
		}
	}
}

// Nothing is minted for a case the owner didn't decide, for another call's
// holder, for another taf of the account, or for a case not executing.
func TestNothingIsMintedOutsideTheOwnersExecutingCase(t *testing.T) {
	limits, call := execRig(t, "")
	if code, _ := call(execAgent, "POST", "/lease", holderBody); code != http.StatusConflict || limits.leased != "" {
		t.Errorf("Card limits decided, the lease: %d", code)
	}
	limits.row.State, limits.row.LeaseHolder, limits.row.IssuedCard = purchase.StateExecuting, execHolder, "ic_1"
	for _, path := range []string{"/card-permit", "/pay"} {
		if code, _ := call(execAgent, "POST", path, holderBody); code != http.StatusConflict {
			t.Errorf("Card limits decided, %s: %d", path, code)
		}
	}
	_, call = execRig(t, "exc_owner")
	for _, path := range []string{"/card-permit", "/pay"} {
		if code, _ := call(execAgent, "POST", path, holderBody); code != http.StatusConflict {
			t.Errorf("not executing yet, %s: %d", path, code)
		}
	}
	call(execAgent, "POST", "/lease", holderBody)
	for _, path := range []string{"/card-permit", "/pay"} {
		if code, _ := call("agt_other_taf", "POST", path, holderBody); code != http.StatusForbidden {
			t.Errorf("another taf of the account, %s: %d", path, code)
		}
		if code, _ := call(execAgent, "POST", path, `{"version":1,"holder":"another_call"}`); code != http.StatusForbidden {
			t.Errorf("another call's holder, %s: %d", path, code)
		}
	}
}

// Invariant: each step that can still pay asks again whether the same things may have been bought already
// Category: money
// Attack: a purchase that has its yes goes on to its lease, its card or its pay while another of the same things has no known end
// Refused: each of the three, with why and nothing minted; and where that can't be read
func TestNothingIsPaidBesideOneOfTheSameThatIsntSettled(t *testing.T) {
	store, call := execRig(t, "exc_owner")
	store.earlier = &purchase.Unsettled{Call: "tc-first"}
	if code, body := call(execAgent, "POST", "/lease", holderBody); code != http.StatusConflict || !strings.Contains(body, sameUnsettled) || store.leased != "" {
		t.Errorf("the lease: %d %s", code, body)
	}
	store.earlier = nil
	if code, body := call(execAgent, "POST", "/lease", holderBody); code != http.StatusOK {
		t.Fatalf("once it's settled, the lease: %d %s", code, body)
	}
	refused := func(path, want string) {
		t.Helper()
		if code, body := call(execAgent, "POST", path, holderBody); code != http.StatusConflict || !strings.Contains(body, want) || strings.Contains(body, `"permit"`) {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	for _, path := range []string{"/card-permit", "/pay"} {
		store.earlier, store.earlierErr = &purchase.Unsettled{Call: "tc-first", Asks: true}, nil
		refused(path, sameUnsettled)
		store.earlier, store.earlierErr = nil, errors.New("down")
		refused(path, "couldn't be read")
		store.earlierErr = nil
		if code, body := call(execAgent, "POST", path, holderBody); code != http.StatusOK {
			t.Fatalf("%s, with none: %d %s", path, code, body)
		}
		if code, _ := call(execAgent, "POST", "/card", `{"version":1,"holder":"`+execHolder+`","card_id":"ic_1"}`); path == "/card-permit" && code != http.StatusNoContent {
			t.Fatalf("the card: %d", code)
		}
	}
}

// Two mints at once of the same operation give one permit: every caller
// gets that same one.
func TestTwoMintsAtOnceGiveOnePermit(t *testing.T) {
	_, call := execRig(t, "exc_owner")
	call(execAgent, "POST", "/lease", holderBody)
	var wg sync.WaitGroup
	codes := make([]int, 8)
	permits := make([]string, 8)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var body string
			codes[i], body = call(execAgent, "POST", "/card-permit", holderBody)
			var out struct{ Permit string }
			_ = json.Unmarshal([]byte(body), &out)
			permits[i] = out.Permit
		}(i)
	}
	wg.Wait()
	jtis := map[any]bool{}
	for i, c := range codes {
		if c != http.StatusOK || permits[i] == "" {
			t.Errorf("mint %d: %d", i, c)
			continue
		}
		jtis[claimsOf(t, permits[i])["jti"]] = true
	}
	if len(jtis) != 1 {
		t.Errorf("distinct permits: %d", len(jtis))
	}
}

// Submitted and pulled stay bound to the pay and its assignment.
func TestASubmittedPayIsPulledByItsHolderAndAssignment(t *testing.T) {
	_, call := execRig(t, "exc_owner")
	call(execAgent, "POST", "/lease", holderBody)
	if code, _ := call(execAgent, "POST", "/submitted", `{"version":1,"holder":"`+execHolder+`","grant":"g1","assignment":"as1"}`); code != http.StatusNoContent {
		t.Fatalf("submitted: %d", code)
	}
	if code, _ := call(execAgent, "POST", "/pulled", `{"version":1,"holder":"`+execHolder+`","assignment":"as1","outcome":"paid"}`); code != http.StatusBadRequest {
		t.Errorf("an outcome planque never answers: %d", code)
	}
	if code, _ := call(execAgent, "POST", "/pulled", `{"version":1,"holder":"`+execHolder+`","assignment":"as2","outcome":"ordered"}`); code != http.StatusConflict {
		t.Errorf("another assignment: %d", code)
	}
	if code, _ := call(execAgent, "POST", "/pulled", `{"version":1,"holder":"`+execHolder+`","assignment":"as1","outcome":"ordered"}`); code != http.StatusOK {
		t.Errorf("pulled: %d", code)
	}
}

// Invariant: why a pay bought nothing is kept only as a step on contract's list, on not_ordered only
// Category: injection
// Attack: a pull names page text, a newline or a step on another outcome as where the pay ended, to have it kept on the case and read back to the taf
// Refused: a listed step on not_ordered is passed on as it came; anything else is dropped to "", and the pull still settles
func TestAPullsEndedIsKeptOnlyAsAStepOnTheList(t *testing.T) {
	for _, c := range []struct{ outcome, ended, want string }{
		{"not_ordered", "checkout_changed", "checkout_changed"},
		{"not_ordered", "card_unread", "card_unread"},
		{"not_ordered", "", ""},
		{"not_ordered", "Your card 4242 4242 4242 4242 was declined", ""},
		{"not_ordered", "checkout_changed\\n", ""}, // a newline, escaped in the JSON body
		{"not_ordered", "<html>refused</html>", ""},
		{"not_ordered", "issuer_check", ""},
		{"ordered", "checkout_changed", ""},
		{"not_started", "fill", ""},
		{"unknown", "fill", ""},
	} {
		settle := &fakeSettle{}
		_, call := execRigSettled(t, "exc_owner", nil, settle)
		call(execAgent, "POST", "/lease", holderBody)
		if code, _ := call(execAgent, "POST", "/submitted", `{"version":1,"holder":"`+execHolder+`","grant":"g1","assignment":"as1"}`); code != http.StatusNoContent {
			t.Fatalf("submitted: %d", code)
		}
		body := `{"version":1,"holder":"` + execHolder + `","assignment":"as1","outcome":"` + c.outcome + `","ended":"` + c.ended + `"}`
		if code, out := call(execAgent, "POST", "/pulled", body); code != http.StatusOK {
			t.Fatalf("%s %q: %d %s", c.outcome, c.ended, code, out)
		}
		if settle.got == nil || settle.got.Ended != c.want || settle.got.Outcome != c.outcome {
			t.Errorf("%s %q: settled %+v, want ended %q", c.outcome, c.ended, settle.got, c.want)
		}
	}
}

func sameJSONBytes(a, b json.RawMessage) bool {
	var x, y any
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal(b, &y)
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return string(xa) == string(ya)
}

// Every route is the case's own agent's: another agent of the account, with
// the right holder, gets 403 on each, and its list doesn't show the case.
// A second card for the case is refused.
func TestEveryExecutionRouteIsTheCasesOwnAgents(t *testing.T) {
	store, call := execRig(t, "exc_owner")
	call(execAgent, "POST", "/lease", holderBody)
	if code, _ := call(execAgent, "POST", "/card", `{"version":1,"holder":"`+execHolder+`","card_id":"ic_1"}`); code != http.StatusNoContent {
		t.Fatalf("the card: %d", code)
	}
	if code, _ := call(execAgent, "POST", "/card", `{"version":1,"holder":"`+execHolder+`","card_id":"ic_2"}`); code != http.StatusConflict || store.row.IssuedCard != "ic_1" {
		t.Errorf("a second card: %d, card %s", code, store.row.IssuedCard)
	}
	call(execAgent, "POST", "/submitted", `{"version":1,"holder":"`+execHolder+`","grant":"g1","assignment":"as1"}`)
	for _, c := range []struct{ path, body string }{
		{"/lease", holderBody},
		{"/card", `{"version":1,"holder":"` + execHolder + `","card_id":"ic_9"}`},
		{"/card-permit", holderBody},
		{"/pay", holderBody},
		{"/submitted", `{"version":1,"holder":"` + execHolder + `","grant":"g9","assignment":"as9"}`},
		{"/pulled", `{"version":1,"holder":"` + execHolder + `","assignment":"as1","outcome":"not_started"}`},
	} {
		if code, _ := call("agt_other_taf", "POST", c.path, c.body); code != http.StatusForbidden {
			t.Errorf("another agent, %s: %d", c.path, code)
		}
	}
	mine := func(agent string) string {
		r := httptest.NewRequest("GET", "/v1/purchases/submitted", nil)
		r = r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{Tenant: execTenant, APIKey: true, AgentID: agent}))
		w := httptest.NewRecorder()
		mux := http.NewServeMux()
		(&PurchaseExec{Store: store, Tenants: purchase.ParseTenants(purchase.AllTenants)}).Register(mux)
		mux.ServeHTTP(w, r)
		return w.Body.String()
	}
	if !strings.Contains(mine(execAgent), `"assignment":"as1"`) || strings.Contains(mine("agt_other_taf"), "as1") {
		t.Errorf("the lists: own %s, other %s", mine(execAgent), mine("agt_other_taf"))
	}
}

// With purchases on for some accounts only (a test phase), any other account finds no case route and no merchant
// asks: 404, nothing read or changed.
func TestAnotherAccountFindsNoPurchaseRoutesInATestPhase(t *testing.T) {
	store, _ := execRig(t, "exc_owner")
	h := &PurchaseExec{Store: store, Settle: &fakeSettle{}, Permits: execIssuer(t), Tenants: purchase.ParseTenants("t_test_only")}
	mux := http.NewServeMux()
	h.Register(mux)
	caseID := purchase.CaseIDFor(execTenant, execHolder)
	for _, path := range []string{"/lease", "/card-permit", "/pay"} {
		r := httptest.NewRequest(http.MethodPost, "/v1/purchases/"+caseID+path, strings.NewReader(holderBody))
		r = r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{Tenant: execTenant, APIKey: true, AgentID: execAgent}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s from another account: %d", path, w.Code)
		}
	}
	m := http.NewServeMux()
	(&PurchaseMerchants{Store: &fakeMerchants{allowed: map[string]string{}}, Tenants: purchase.ParseTenants("t_test_only")}).Register(m)
	person := auth.Identity{Subject: "ada", Tenant: execTenant, Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin)}
	if rr := do(t, m, person, http.MethodGet, "/v1/me/purchase-merchants", nil); rr.Code != http.StatusNotFound {
		t.Errorf("merchant asks from another account: %d", rr.Code)
	}
}

// With purchases switched off (or the switches unread), an approved case's
// card and pay permits aren't minted: the money stops now, wherever
// purchases are served.
// Category: authority
// Attack: a case approved before the switch went off, minting its card and pay while purchases are paused
func TestNoPermitIsMintedWhilePurchasesArePaused(t *testing.T) {
	paused := true
	_, call := execRigPaused(t, "exc_owner", func(context.Context) bool { return paused })
	if code, body := call(execAgent, "POST", "/lease", holderBody); code != http.StatusOK {
		t.Fatalf("lease: %d %s", code, body)
	}
	if code, body := call(execAgent, "POST", "/card-permit", holderBody); code == http.StatusOK || !strings.Contains(body, "paused") {
		t.Fatalf("a card permit while paused: %d %s", code, body)
	}
	paused = false
	if code, body := call(execAgent, "POST", "/card-permit", holderBody); code != http.StatusOK {
		t.Fatalf("a card permit, switched back on: %d %s", code, body)
	}
}

// Invariant: a case's pay permit is bound to the pay's own served name, which the relay checks a permit against
// Category: authority
// Attack: a grant's pay served as "browse_pay_<mark>" gets a permit bound to "browse_pay", which the relay refuses as another tool's, so an approved purchase is never paid; or a permit bound to a name the case didn't keep
// Refused: the permit names the tool the case kept at opening when it's the browser's pay, else the plain name
func TestACasesPayPermitNamesItsServedTool(t *testing.T) {
	for _, tc := range []struct{ kept, want string }{{"browse_pay_k3x9", "browse_pay_k3x9"}, {"", "browse_pay"}, {"browse_open_k3x9", "browse_pay"}} {
		store, call := execRig(t, "exc_owner")
		store.page.Tool = tc.kept
		if code, body := call(execAgent, "POST", "/lease", holderBody); code != http.StatusOK {
			t.Fatalf("lease: %d %s", code, body)
		}
		if code, body := call(execAgent, "POST", "/card-permit", holderBody); code != http.StatusOK {
			t.Fatalf("card permit: %d %s", code, body)
		}
		if code, _ := call(execAgent, "POST", "/card", `{"version":1,"holder":"`+execHolder+`","card_id":"ic_1"}`); code != http.StatusNoContent {
			t.Fatalf("the card recorded: %d", code)
		}
		code, body := call(execAgent, "POST", "/pay", holderBody)
		if code != http.StatusOK {
			t.Fatalf("pay permit: %d %s", code, body)
		}
		var pay struct {
			Permit string `json:"permit"`
		}
		_ = json.Unmarshal([]byte(body), &pay)
		d := claimsOf(t, pay.Permit)["authorization_details"].([]any)[0].(map[string]any)
		if d["tool"] != tc.want {
			t.Errorf("kept %q: the pay's permit names %v, want %q", tc.kept, d["tool"], tc.want)
		}
	}
}
