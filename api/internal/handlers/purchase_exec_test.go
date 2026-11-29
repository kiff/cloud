package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/purchase"
)

type fakeExec struct {
	row      purchase.Row
	checkout json.RawMessage
	leased   string
	card     string
	sub      *purchase.Submission
}

func (f *fakeExec) Lease(_ context.Context, _, _ string, _ int, holder string) (purchase.Row, bool, error) {
	if f.row.State != purchase.StateApproved {
		return f.row, false, nil
	}
	f.row.State, f.row.LeaseHolder, f.leased = purchase.StateExecuting, holder, holder
	return f.row, true, nil
}
func (f *fakeExec) AttachCard(_ context.Context, _, _ string, _ int, card string) error {
	f.card, f.row.IssuedCard = card, card
	return nil
}
func (f *fakeExec) Pay(context.Context, string, string, int) (purchase.Row, json.RawMessage, error) {
	return f.row, f.checkout, nil
}
func (f *fakeExec) Submitted(_ context.Context, tenant, caseID string, version int, holder, grant, assignment string) error {
	f.sub = &purchase.Submission{Tenant: tenant, CaseID: caseID, Version: version, Holder: holder, Grant: grant, Assignment: assignment}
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

// The gateway's execution of a decided case, each step bound to the pay's
// own call: lease, card, the purchase argument KIFF built, the assignment,
// the pull. Another call, a second lease, or an outcome planque never
// answers is refused.
func TestACasesExecutionIsBoundToItsPay(t *testing.T) {
	const tenant, holder = "t_acme", "pay_call_1"
	caseID := purchase.CaseIDFor(tenant, holder)
	now := time.Date(2026, 11, 29, 5, 0, 0, 0, time.UTC)
	row := purchase.Row{Case: purchase.Case{Tenant: tenant, CaseID: caseID, Version: 1, Currency: "EUR", Price: purchase.Price{Total: 250},
		Merchant: purchase.Merchant{Site: "shop.example"}}, Digest: "sha256:x", State: purchase.StateApproved, ValidUntil: now.Add(10 * time.Minute)}
	store := &fakeExec{row: row, checkout: json.RawMessage(`{"lines":[],"total":"2.50","currency":"EUR"}`)}
	settle := &fakeSettle{}
	h := &PurchaseExec{Store: store, Settle: settle, Now: func() time.Time { return now }}
	mux := http.NewServeMux()
	h.Register(mux)
	call := func(method, path, body string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r = r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{Tenant: tenant, APIKey: true}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	base := "/v1/purchases/" + caseID
	if code, _ := call("POST", base+"/lease", `{"version":1,"holder":"another_call"}`); code != http.StatusForbidden {
		t.Errorf("another call's lease: %d", code)
	}
	if code, body := call("POST", base+"/lease", `{"version":1,"holder":"`+holder+`"}`); code != http.StatusOK || store.leased != holder || !strings.Contains(body, `"card_args"`) {
		t.Fatalf("the pay's lease: %d %s", code, body)
	}
	if code, _ := call("POST", base+"/lease", `{"version":1,"holder":"`+holder+`"}`); code != http.StatusOK {
		t.Errorf("the pay's retry: %d", code)
	}
	if code, _ := call("POST", base+"/pay", `{"version":1,"holder":"`+holder+`"}`); code != http.StatusConflict {
		t.Errorf("the pay argument before the card: %d", code)
	}
	if code, _ := call("POST", base+"/card", `{"version":1,"holder":"`+holder+`","card_id":"not-a-card"}`); code != http.StatusConflict {
		t.Errorf("a card id that isn't one: %d", code)
	}
	if code, _ := call("POST", base+"/card", `{"version":1,"holder":"`+holder+`","card_id":"ic_1"}`); code != http.StatusNoContent || store.card != "ic_1" {
		t.Fatalf("the card: %d", code)
	}
	code, body := call("POST", base+"/pay", `{"version":1,"holder":"`+holder+`"}`)
	if code != http.StatusOK || !strings.Contains(body, `"card_id":"ic_1"`) || !strings.Contains(body, `"holder":"`+holder+`"`) || !strings.Contains(body, `"host":"shop.example"`) {
		t.Fatalf("the purchase argument: %d %s", code, body)
	}
	if code, _ := call("POST", base+"/submitted", `{"version":1,"holder":"`+holder+`","grant":"g1","assignment":"as1"}`); code != http.StatusNoContent {
		t.Fatalf("submitted: %d", code)
	}
	if code, body := call("GET", "/v1/purchases/submitted", ``); code != http.StatusOK || !strings.Contains(body, `"assignment":"as1"`) {
		t.Errorf("submissions: %d %s", code, body)
	}
	if code, _ := call("POST", base+"/pulled", `{"version":1,"holder":"`+holder+`","assignment":"as1","outcome":"paid"}`); code != http.StatusBadRequest {
		t.Errorf("an outcome planque never answers: %d", code)
	}
	if code, _ := call("POST", base+"/pulled", `{"version":1,"holder":"`+holder+`","assignment":"as2","outcome":"ordered"}`); code != http.StatusConflict {
		t.Errorf("another assignment: %d", code)
	}
	if code, body := call("POST", base+"/pulled", `{"version":1,"holder":"`+holder+`","assignment":"as1","outcome":"ordered","order_ref":"A-1"}`); code != http.StatusOK || settle.got == nil || settle.got.OrderRef != "A-1" {
		t.Errorf("pulled: %d %s", code, body)
	}
	if code, _ := call("POST", base+"/lease", `{"version":1,"holder":"`+holder+`","extra":1}`); code != http.StatusBadRequest {
		t.Errorf("a field more: %d", code)
	}
}
