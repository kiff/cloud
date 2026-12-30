package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/operatoraudit"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/receipt"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/usage"
)

// opsBonusFixture is the control plane with bonus credits, over audit,
// and one account on plan.
func opsBonusFixture(t *testing.T, audit operatoraudit.Store, plan string) (*http.ServeMux, *packs.Memory, string, *opsKey) {
	t.Helper()
	ctx := context.Background()
	tenants := tenant.NewMemoryStore()
	id := tenant.NewID()
	if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "acme", DisplayName: "Acme", Status: tenant.StatusActive}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := tenants.SetMetadata(ctx, id, tenant.MetadataKeyPlan, plan); err != nil {
		t.Fatalf("plan: %v", err)
	}
	ledger := packs.NewMemory()
	key := newOpsKey(t)
	h := NewOpsHandler([]string{opsSubject, "ops-2"}, tenants, usage.NewMemoryStore(), receipt.NewMemoryStore(),
		nil, nil, nil, WithOpsControlPlane(audit, &recordingResetter{}), WithOpsBonusCredits(ledger), key.option())
	mux := http.NewServeMux()
	h.Register(mux)
	return mux, ledger, id, key
}

// An operator grants an account bonus credits: a pack of credits of its
// own that never expires, recorded in the audit log with its reason.
func TestOps_BonusCredits_GrantsAPackAndAudits(t *testing.T) {
	t.Parallel()
	audit := operatoraudit.NewMemoryStore()
	mux, ledger, id, key := opsBonusFixture(t, audit, "solo")
	rec := key.post(t, mux, "/v1/ops/tenants/"+id+"/bonus", `{"credits": 500, "reason": "a tester's top-up"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("bonus: %d %s", rec.Code, rec.Body.String())
	}
	got, _ := ledger.CreditPacks(context.Background(), id)
	if len(got) != 1 || got[0].Kind != packs.KindBonus || got[0].Credits != 500 || got[0].CreditsLeft != 500 || got[0].Source != packs.SourceKIFF ||
		got[0].Pack != "bonus" || got[0].RevokedAt != nil {
		t.Fatalf("packs: %+v", got)
	}
	entries, _ := audit.List(context.Background(), id, 10)
	if len(entries) != 1 || entries[0].Action != operatoraudit.ActionBonusCredits || entries[0].OperatorSubject != opsSubject ||
		entries[0].Reason != "a tester's top-up" || entries[0].Metadata["pack"] != got[0].ID {
		t.Fatalf("audit: %+v", entries)
	}
	// No task bonus is asked or given any more: a tasks body is a bonus
	// of no credits, refused.
	if rec := key.post(t, mux, "/v1/ops/tenants/"+id+"/bonus", `{"tasks": 15, "reason": "x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a tasks body: %d, want 400", rec.Code)
	}
}

// A bonus needs credits in range and a reason, on any plan; a
// non-operator never reaches it.
func TestOps_BonusCredits_Refusals(t *testing.T) {
	t.Parallel()
	audit := operatoraudit.NewMemoryStore()
	mux, ledger, id, key := opsBonusFixture(t, audit, "solo")
	for body, want := range map[string]int{
		`{"credits": 0, "reason": "x"}`:     http.StatusBadRequest,
		`{"credits": 10001, "reason": "x"}`: http.StatusBadRequest,
		`{"credits": -5, "reason": "x"}`:    http.StatusBadRequest,
		`{"credits": 5}`:                    http.StatusBadRequest,
		`{"credits": 5, "reason": "  "}`:    http.StatusBadRequest,
	} {
		if rec := key.post(t, mux, "/v1/ops/tenants/"+id+"/bonus", body); rec.Code != want {
			t.Errorf("%s: %d, want %d", body, rec.Code, want)
		}
	}
	if rec := doOpsPost(mux, "/v1/ops/tenants/"+id+"/bonus", tenantSubject, `{"credits": 5, "reason": "x"}`); rec.Code != http.StatusNotFound {
		t.Errorf("a non-operator: %d, want 404", rec.Code)
	}
	if got, _ := ledger.CreditPacks(context.Background(), id); len(got) != 0 {
		t.Fatalf("a refused bonus was recorded: %+v", got)
	}
	if rec := key.post(t, mux, "/v1/ops/tenants/"+id+"/bonus", `{"credits": 10000, "reason": "x"}`); rec.Code != http.StatusOK {
		t.Errorf("the most credits: %d, want 200", rec.Code)
	}
	company, _, cid, ckey := opsBonusFixture(t, operatoraudit.NewMemoryStore(), "company")
	if rec := ckey.post(t, company, "/v1/ops/tenants/"+cid+"/bonus", `{"credits": 5, "reason": "x"}`); rec.Code != http.StatusOK {
		t.Errorf("a plan with no task limit: %d, want 200", rec.Code)
	}
}

// Invariant: no bonus without its audit entry. If the entry can't be
// written, the bonus is taken back.
// Category: accounting
// Attack: grant bonus credits while the operator audit log is failing
// Refused: grantBonus takes the credits back when the audit write fails
func TestOps_BonusCredits_AuditFailureTakesTheBonusBack(t *testing.T) {
	t.Parallel()
	mux, ledger, id, key := opsBonusFixture(t, failingAudit{}, "solo")
	if rec := key.post(t, mux, "/v1/ops/tenants/"+id+"/bonus", `{"credits": 10, "reason": "x"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("bonus with a failing audit: %d", rec.Code)
	}
	got, _ := ledger.CreditPacks(context.Background(), id)
	for _, p := range got {
		if p.RevokedAt == nil && p.CreditsLeft > 0 {
			t.Fatalf("a bonus kept without its audit entry: %+v", got)
		}
	}
}

// Invariant: bonus credits are a money write: a money operator's, approved with their passkey for exactly that request, once
// Category: security
// Attack: a console operator who isn't a money operator, or a stolen session with no passkey, grants credits; or one
// approval is replayed, or used for another account or amount
// Refused: 404 to an operator not on the money list; 403 passkey_required with no approval, an approval for another
// request, one already spent, or one from another origin; nothing recorded
func TestOps_BonusCredits_NeedTheMoneyOperatorsPasskey(t *testing.T) {
	t.Parallel()
	mux, ledger, id, key := opsBonusFixture(t, operatoraudit.NewMemoryStore(), "solo")
	path, body := "/v1/ops/tenants/"+id+"/bonus", `{"credits": 50, "reason": "x"}`
	serve := func(req *http.Request) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	// A console operator who isn't a money operator: as if there were no route.
	if rec := doOpsPost(mux, path, "ops-2", body); rec.Code != http.StatusNotFound {
		t.Fatalf("not a money operator: %d", rec.Code)
	}
	now := time.Now()
	for name, header := range map[string]string{
		"no approval":            "",
		"another account":        key.header(t, http.MethodPost, "/v1/ops/tenants/other/bonus", []byte(body), now, "https://app.kiff.dev"),
		"another amount":         key.header(t, http.MethodPost, path, []byte(`{"credits": 5, "reason": "x"}`), now, "https://app.kiff.dev"),
		"too old":                key.header(t, http.MethodPost, path, []byte(body), now.Add(-6*time.Minute), "https://app.kiff.dev"),
		"made on another origin": key.header(t, http.MethodPost, path, []byte(body), now, "https://kiff.dev"),
	} {
		if code := serve(key.request(path, body, header)); code != http.StatusForbidden {
			t.Fatalf("%s: %d", name, code)
		}
	}
	// Approved: granted, once. The same approval again is refused.
	header := key.header(t, http.MethodPost, path, []byte(body), now, "https://app.kiff.dev")
	if code := serve(key.request(path, body, header)); code != http.StatusOK {
		t.Fatalf("approved: %d", code)
	}
	if code := serve(key.request(path, body, header)); code != http.StatusForbidden {
		t.Fatalf("the same approval again: %d", code)
	}
	if got, _ := ledger.CreditPacks(context.Background(), id); len(got) != 1 || got[0].Credits != 50 {
		t.Fatalf("granted: %+v", got)
	}
	// No money operator named: no one, whatever their passkey.
	none, _, nid, nkey := opsBonusFixture(t, operatoraudit.NewMemoryStore(), "solo")
	_ = none
	h := NewOpsHandler([]string{opsSubject}, tenant.NewMemoryStore(), usage.NewMemoryStore(), receipt.NewMemoryStore(), nil, nil, nil,
		WithOpsControlPlane(operatoraudit.NewMemoryStore(), &recordingResetter{}), WithOpsBonusCredits(packs.NewMemory()), WithOpsMoney(nil, nkey.store, nkey.used, auth.OpsRelyingParty))
	empty := http.NewServeMux()
	h.Register(empty)
	if rec := nkey.post(t, empty, "/v1/ops/tenants/"+nid+"/bonus", body); rec.Code != http.StatusNotFound {
		t.Fatalf("an empty money list: %d", rec.Code)
	}
}
