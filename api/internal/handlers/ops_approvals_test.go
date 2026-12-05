package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/operatoraudit"
	"github.com/kiff/cloud/api/internal/receipt"
	"github.com/kiff/cloud/api/internal/support"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/usage"
)

// A plan change and a store billing reset are money writes: each needs the
// operator's passkey on that request, and an operator without the money role
// doesn't see them at all. Refused, nothing changes and nothing is audited.
func TestOps_PlanAndStoreResetNeedAPasskey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mux, tenants, audit, resetter, id := storeResetFixture(t, true)
	for k, v := range soloFromAStore() {
		if err := tenants.SetMetadata(ctx, id, k, v); err != nil {
			t.Fatal(err)
		}
	}
	plan := "/v1/ops/tenants/" + id + "/plan"
	reset := "/v1/ops/tenants/" + id + "/store-billing/reset"
	planBody := `{"plan":"team","reason":"upgrade"}`
	resetBody := `{"confirm":"` + id + `","reason":"App Review"}`
	k := testMoneyOps(t)

	for name, rec := range map[string]*httptest.ResponseRecorder{
		"plan, no passkey":  doOpsPost(mux, plan, opsSubject, planBody),
		"reset, no passkey": doOpsPost(mux, reset, opsSubject, resetBody),
		// Approved for other words than the ones sent.
		"plan, approved for another body": serveOps(mux, k.request(plan, planBody,
			k.header(t, http.MethodPost, plan, []byte(`{"plan":"solo","reason":"upgrade"}`), time.Now(), "https://app.kiff.dev"))),
		// Approved for the plan, sent to the reset.
		"reset, approved for the plan": serveOps(mux, k.request(reset, resetBody,
			k.header(t, http.MethodPost, plan, []byte(resetBody), time.Now(), "https://app.kiff.dev"))),
	} {
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "passkey_required") {
			t.Errorf("%s: got %d %s, want 403 passkey_required", name, rec.Code, rec.Body.String())
		}
	}
	got, _ := tenants.Get(ctx, id)
	if p, _ := got.Metadata[tenant.MetadataKeyPlan].(string); p != "solo" {
		t.Fatalf("a refused write changed the plan to %q", p)
	}
	if entries, _ := audit.List(ctx, id, 10); len(entries) != 0 {
		t.Fatalf("a refused write was audited: %+v", entries)
	}
	if calls := resetter.Calls(); len(calls) != 0 {
		t.Fatalf("a refused write evicted the cache: %v", calls)
	}

	// Approved, but with no reason (or only spaces): 400, and nothing changes.
	for _, body := range []string{`{"plan":"team"}`, `{"plan":"team","reason":"   "}`} {
		if rec := k.post(t, mux, plan, body); rec.Code != http.StatusBadRequest {
			t.Errorf("plan %s: got %d %s, want 400", body, rec.Code, rec.Body.String())
		}
	}
	got, _ = tenants.Get(ctx, id)
	if p, _ := got.Metadata[tenant.MetadataKeyPlan].(string); p != "solo" {
		t.Fatalf("a plan change with no reason set the plan to %q", p)
	}
	if entries, _ := audit.List(ctx, id, 10); len(entries) != 0 {
		t.Fatalf("a plan change with no reason was audited: %+v", entries)
	}

	// An operator without the money role: the routes aren't there for them.
	mux, tenants, audit, _, id = opsControlFixture(t)
	for _, p := range []string{"/v1/ops/tenants/" + id + "/plan", "/v1/ops/tenants/" + id + "/store-billing/reset"} {
		if rec := doOpsPost(mux, p, opsSubject, planBody); rec.Code != http.StatusNotFound {
			t.Errorf("%s without the money role: got %d, want 404", p, rec.Code)
		}
	}
	got, _ = tenants.Get(ctx, id)
	if p, _ := got.Metadata[tenant.MetadataKeyPlan].(string); p != "" {
		t.Fatalf("a refused write set the plan to %q", p)
	}
	if entries, _ := audit.List(ctx, id, 10); len(entries) != 0 {
		t.Fatalf("a refused write was audited: %+v", entries)
	}
}

func serveOps(mux *http.ServeMux, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// supportAuditFixture is opsSupportFixture's, with the audit store it's
// given, and one ticket from tenant-a.
func supportAuditFixture(t *testing.T, audit operatoraudit.Store) (*http.ServeMux, *support.MemoryStore, string) {
	t.Helper()
	store := support.NewMemoryStore()
	id := tenant.NewID()
	now := time.Now().UTC()
	if err := store.CreateTicket(context.Background(), support.Ticket{
		ID: id, TenantID: "tenant-a", AuthorSubject: "user-a",
		Title: "Cannot deploy", Body: "deploy fails", Category: "bug",
		Status: support.StatusOpen, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	opts := []OpsOption{WithOpsSupport(store, "")}
	if audit != nil {
		opts = append(opts, WithOpsControlPlane(audit, &recordingResetter{}))
	}
	h := NewOpsHandler([]string{opsSubject}, tenant.NewMemoryStore(), usage.NewMemoryStore(), receipt.NewMemoryStore(), nil, nil, nil, opts...)
	mux := http.NewServeMux()
	h.Register(mux)
	return mux, store, id
}

// A reply to a ticket reaches the customer, and a status change can close
// it: each is audited under the ticket's account, naming the ticket and
// never the reply's words.
func TestOpsSupport_ReplyAndStatusAreAudited(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	audit := operatoraudit.NewMemoryStore()
	mux, _, id := supportAuditFixture(t, audit)

	if rec := doOpsPost(mux, "/v1/ops/support/"+id+"/reply", opsSubject, `{"body":"the fix is live"}`); rec.Code != http.StatusCreated {
		t.Fatalf("reply: got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doOpsPost(mux, "/v1/ops/support/"+id+"/status", opsSubject, `{"status":"closed"}`); rec.Code != http.StatusOK {
		t.Fatalf("status: got %d %s", rec.Code, rec.Body.String())
	}
	entries, _ := audit.List(ctx, "tenant-a", 10)
	if len(entries) != 2 {
		t.Fatalf("audit: got %d entries, want 2: %+v", len(entries), entries)
	}
	byAction := map[string]operatoraudit.Entry{}
	for _, e := range entries {
		byAction[e.Action] = e
	}
	reply, ok := byAction[operatoraudit.ActionSupportReply]
	if !ok || reply.OperatorSubject != opsSubject || reply.Metadata["ticket"] != id {
		t.Fatalf("reply audit: %+v", entries)
	}
	for _, e := range entries {
		if strings.Contains(e.Reason, "the fix is live") || strings.Contains(strings.Join(metaStrings(e.Metadata), " "), "the fix is live") {
			t.Fatalf("the audit kept the reply's words: %+v", e)
		}
	}
	st, ok := byAction[operatoraudit.ActionSupportStatus]
	if !ok || st.Metadata["from"] != string(support.StatusAnswered) || st.Metadata["to"] != string(support.StatusClosed) {
		t.Fatalf("status audit: %+v", entries)
	}
}

func metaStrings(m map[string]any) []string {
	var out []string
	for _, v := range m {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// When the audit entry can't be written, no reply goes out and the status
// stays as it was.
func TestOpsSupport_AuditFailureSendsNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mux, store, id := supportAuditFixture(t, failingAudit{})

	if rec := doOpsPost(mux, "/v1/ops/support/"+id+"/reply", opsSubject, `{"body":"the fix is live"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("reply: got %d, want 500", rec.Code)
	}
	if msgs, _ := store.ListMessages(ctx, id); len(msgs) != 0 {
		t.Fatalf("a reply went out without its audit entry: %+v", msgs)
	}
	if rec := doOpsPost(mux, "/v1/ops/support/"+id+"/status", opsSubject, `{"status":"closed"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("status: got %d, want 500", rec.Code)
	}
	if got, _ := store.GetByID(ctx, id); got.Status != support.StatusOpen {
		t.Fatalf("status changed without its audit entry: %s", got.Status)
	}
}

// Without the audit store, the support writes aren't mounted; reading
// tickets still works.
func TestOpsSupport_WritesUnmountedWithoutAudit(t *testing.T) {
	t.Parallel()
	mux, store, id := supportAuditFixture(t, nil)
	if rec := doOps(mux, "/v1/ops/support/"+id, opsSubject); rec.Code != http.StatusOK {
		t.Fatalf("detail: got %d, want 200", rec.Code)
	}
	for _, p := range []string{"/reply", "/status"} {
		if rec := doOpsPost(mux, "/v1/ops/support/"+id+p, opsSubject, `{"body":"x","status":"closed"}`); rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
			t.Errorf("%s without the audit store: got %d", p, rec.Code)
		}
	}
	if msgs, _ := store.ListMessages(context.Background(), id); len(msgs) != 0 {
		t.Fatalf("a reply went out: %+v", msgs)
	}
}
