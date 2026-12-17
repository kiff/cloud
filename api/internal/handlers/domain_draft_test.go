package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/handlers"
)

// newDraftTestRig wires a DraftHandler against in-memory
// sources and returns the http.ServeMux + the underlying
// stores so tests can assert state. tenantID is what
// IdentityFrom will return on every request.
func newDraftTestRig(t *testing.T, tenantID string) (*http.ServeMux, *domain.MemorySource, *domain.MemoryDraftSource, *fakeResetter) {
	t.Helper()
	src := domain.NewMemorySource()
	drafts := domain.NewMemoryDraftSource()
	resetter := &fakeResetter{}
	h := handlers.NewDraftHandler(src, drafts, executors.DefaultRegistry(), resetter, nil)
	mux := http.NewServeMux()
	h.Register(mux)
	wrapped := http.NewServeMux()
	// tenant_owner models the dashboard session; the activate route
	// requires the management role.
	wrapped.Handle("/", withFakeIdentity(mux, auth.Identity{
		Tenant: tenantID, Subject: "subj", Roles: []string{"tenant_owner"},
	}))
	return wrapped, src, drafts, resetter
}

// TestDraftPut_AcceptsValidYAMLAndReportsParse confirms a clean
// PUT round-trips: the draft saves, the response carries the
// parsed summary, and no issues fire.
func TestDraftPut_AcceptsValidYAMLAndReportsParse(t *testing.T) {
	t.Parallel()
	mux, _, drafts, _ := newDraftTestRig(t, "tenant-A")
	req := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(validYAML))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		YAML   string `json:"yaml"`
		Parsed struct {
			Domain string `json:"domain"`
		} `json:"parsed"`
		Issues []map[string]string `json:"issues"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Parsed.Domain != "test-domain" {
		t.Errorf("parsed.domain = %q, want test-domain", body.Parsed.Domain)
	}
	if len(body.Issues) != 0 {
		t.Errorf("expected no issues on valid yaml, got %v", body.Issues)
	}
	td, err := drafts.Load(context.Background(), "tenant-A")
	if err != nil {
		t.Fatalf("draft must persist: %v", err)
	}
	if !strings.Contains(string(td.YAML), "test-domain") {
		t.Errorf("stored draft missing domain: %q", td.YAML)
	}
}

// TestDraftPut_AcceptsInvalidYAMLButReportsIssues is the
// auto-save promise: a draft mid-edit may not parse, but the
// handler still saves it. The response carries the issues so the
// editor can render them inline.
func TestDraftPut_AcceptsInvalidYAMLButReportsIssues(t *testing.T) {
	t.Parallel()
	mux, _, drafts, _ := newDraftTestRig(t, "tenant-A")
	bad := strings.ReplaceAll(validYAML, "cafe.start_shift", "tenant.custom_code")
	req := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(bad))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (drafts always save); body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Parsed *struct{}           `json:"parsed"`
		Issues []map[string]string `json:"issues"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Parsed != nil {
		t.Errorf("invalid yaml should not produce a parsed summary")
	}
	if len(body.Issues) == 0 {
		t.Errorf("invalid yaml should report issues")
	}
	if _, err := drafts.Load(context.Background(), "tenant-A"); err != nil {
		t.Fatalf("draft must persist even when invalid: %v", err)
	}
}

// TestDraftGet_ReturnsLastSavedYAML confirms the save → reload
// cycle. The handler must echo back exactly what was last
// PUT, byte-for-byte.
func TestDraftGet_ReturnsLastSavedYAML(t *testing.T) {
	t.Parallel()
	mux, _, _, _ := newDraftTestRig(t, "tenant-A")
	put := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(validYAML))
	mux.ServeHTTP(httptest.NewRecorder(), put)

	get := httptest.NewRequest(http.MethodGet, "/v1/me/domain/draft", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, get)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		YAML      string `json:"yaml"`
		UpdatedAt int64  `json:"updated_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.YAML != validYAML {
		t.Errorf("yaml mismatch on round-trip:\n--- got ---\n%s\n--- want ---\n%s", body.YAML, validYAML)
	}
	if body.UpdatedAt == 0 {
		t.Errorf("updated_at should be populated; got 0")
	}
}

// TestDraftGet_404WhenNoDraft confirms the empty-state contract.
// The Studio handler treats this as "render the placeholder
// stage 1 draft" rather than as an error.
func TestDraftGet_404WhenNoDraft(t *testing.T) {
	t.Parallel()
	mux, _, _, _ := newDraftTestRig(t, "tenant-A")
	req := httptest.NewRequest(http.MethodGet, "/v1/me/domain/draft", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// TestDraftDelete_DiscardsDraft confirms DELETE is wired and
// removes the row.
func TestDraftDelete_DiscardsDraft(t *testing.T) {
	t.Parallel()
	mux, _, drafts, _ := newDraftTestRig(t, "tenant-A")
	put := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(validYAML))
	mux.ServeHTTP(httptest.NewRecorder(), put)

	del := httptest.NewRequest(http.MethodDelete, "/v1/me/domain/draft", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, del)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if _, err := drafts.Load(context.Background(), "tenant-A"); err == nil {
		t.Fatalf("draft must be gone after DELETE")
	}
}

// TestDraftActivate_HappyPath_PromotesAndResets is the core
// transactional contract: activate parses, upserts the active
// row, deletes the draft, and resets the runtime cache.
func TestDraftActivate_HappyPath_PromotesAndResets(t *testing.T) {
	t.Parallel()
	mux, src, drafts, resetter := newDraftTestRig(t, "tenant-A")
	put := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(validYAML))
	mux.ServeHTTP(httptest.NewRecorder(), put)

	act := activateReq(t, mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, act)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Domain  string `json:"domain"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Domain != "test-domain" {
		t.Errorf("domain = %q, want test-domain", body.Domain)
	}
	if body.Version != 1 {
		t.Errorf("version = %d, want 1 on first activate", body.Version)
	}
	// Active row exists.
	td, err := src.Load(context.Background(), "tenant-A")
	if err != nil {
		t.Fatalf("active row missing after activate: %v", err)
	}
	if string(td.YAML) != validYAML {
		t.Errorf("active yaml mismatch")
	}
	// Draft row gone.
	if _, err := drafts.Load(context.Background(), "tenant-A"); err == nil {
		t.Fatalf("draft must be deleted on activate")
	}
	// Runtime reset called.
	if got := resetter.Calls(); len(got) != 1 || got[0] != "tenant-A" {
		t.Fatalf("ResetTenant calls = %v, want [tenant-A]", got)
	}
}

// TestDraftActivate_RejectsInvalidDraft confirms an invalid
// draft cannot reach the active row. The draft stays put; the
// runtime is not reset.
func TestDraftActivate_RejectsInvalidDraft(t *testing.T) {
	t.Parallel()
	mux, src, drafts, resetter := newDraftTestRig(t, "tenant-A")
	bad := strings.ReplaceAll(validYAML, "cafe.start_shift", "tenant.custom_code")
	put := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(bad))
	mux.ServeHTTP(httptest.NewRecorder(), put)

	act := activateReq(t, mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, act)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body = %s", rec.Code, rec.Body.String())
	}
	if _, err := src.Load(context.Background(), "tenant-A"); err == nil {
		t.Fatalf("active row must not exist after rejected activate")
	}
	if _, err := drafts.Load(context.Background(), "tenant-A"); err != nil {
		t.Fatalf("draft must remain on rejected activate: %v", err)
	}
	if got := resetter.Calls(); len(got) != 0 {
		t.Fatalf("runtime must not reset on rejected activate; got %v", got)
	}
}

// TestDraftActivate_404WhenNoDraft confirms calling activate
// without a draft is a clean 404, not a 5xx.
func TestDraftActivate_404WhenNoDraft(t *testing.T) {
	t.Parallel()
	mux, _, _, _ := newDraftTestRig(t, "tenant-A")
	act := activateReq(t, mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, act)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// TestDraftActivate_BumpsVersionOnRepeatedActivate confirms the
// upsert path: a tenant with an existing active domain who
// activates a new draft gets version 2.
func TestDraftActivate_BumpsVersionOnRepeatedActivate(t *testing.T) {
	t.Parallel()
	mux, _, _, _ := newDraftTestRig(t, "tenant-A")

	// First activate: version = 1.
	mux.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(validYAML)))
	mux.ServeHTTP(httptest.NewRecorder(),
		activateReq(t, mux))

	// Second activate with an edited YAML: version = 2.
	tweaked := strings.ReplaceAll(validYAML, "TestEntity", "TestEntityV2")
	mux.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(tweaked)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, activateReq(t, mux))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Version int `json:"version"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Version != 2 {
		t.Errorf("version = %d, want 2 on second activate", body.Version)
	}
}

// TestDraftRoutes_RejectAnonymousIdentity confirms the four
// routes inherit the auth boundary. This catches a future
// refactor that drops requireIdentity from one of them.
func TestDraftRoutes_RejectAnonymousIdentity(t *testing.T) {
	t.Parallel()
	src := domain.NewMemorySource()
	drafts := domain.NewMemoryDraftSource()
	h := handlers.NewDraftHandler(src, drafts, executors.DefaultRegistry(), &fakeResetter{}, nil)
	mux := http.NewServeMux()
	h.Register(mux)

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/v1/me/domain/draft"},
		{http.MethodPut, "/v1/me/domain/draft"},
		{http.MethodDelete, "/v1/me/domain/draft"},
		{http.MethodPost, "/v1/me/domain/draft/activate"},
	} {
		t.Run(tc.method+"_"+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{}"))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
		})
	}
}

// activateReq is the person's activate of the draft they were shown: the
// digest GET /v1/me/domain/draft serves now, or a digest of nothing when
// there's no draft.
func activateReq(t *testing.T, mux http.Handler) *http.Request {
	t.Helper()
	digest := strings.Repeat("0", 64)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me/domain/draft", nil))
	if rec.Code == http.StatusOK {
		var d struct {
			Digest string `json:"digest"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil || len(d.Digest) != 64 {
			t.Fatalf("draft read served no digest: %s", rec.Body.String())
		}
		digest = d.Digest
	}
	return httptest.NewRequest(http.MethodPost, "/v1/me/domain/draft/activate", strings.NewReader(`{"digest":"`+digest+`"}`))
}

// Invariant: a domain draft is activated only as the person was shown it, and Coach's draft never replaces the person's own
// Category: authority
// Attack: a draft saved after the person read it (by Coach, or another session) is activated under their signature; Coach's save overwrites a draft the person had open
// Refused: activate without the digest is a 400 and with another digest a 409, activating nothing; Coach's save over the person's draft is a 409 and keeps theirs; who prepared it is served from the row
func TestADomainDraftActivatesOnlyAsShown(t *testing.T) {
	t.Parallel()
	mux, src, drafts, _ := newDraftTestRig(t, "tenant-A")
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(validYAML)))
	shown := activateReq(t, mux)
	// Saved again since it was shown.
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft",
		strings.NewReader(strings.ReplaceAll(validYAML, "TestEntity", "TestEntityV2"))))
	for name, req := range map[string]*http.Request{
		"no digest":    httptest.NewRequest(http.MethodPost, "/v1/me/domain/draft/activate", strings.NewReader("{}")),
		"a stale one":  shown,
		"not even one": httptest.NewRequest(http.MethodPost, "/v1/me/domain/draft/activate", strings.NewReader(`{"digest":"abc"}`)),
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusConflict {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if _, err := src.Load(context.Background(), "tenant-A"); err == nil {
		t.Fatal("a draft was activated without the digest the person was shown")
	}
	if td, err := drafts.Load(context.Background(), "tenant-A"); err != nil || td.PreparedBy != domain.PreparedByPerson {
		t.Fatalf("the person's draft: %+v %v", td, err)
	}
	// Coach's save over it is refused, and theirs is kept.
	if err := drafts.Save(context.Background(), "tenant-A", []byte("coach's"), domain.PreparedByCoach); !errors.Is(err, domain.ErrPersonsDraft) {
		t.Fatalf("Coach's save over the person's draft: %v", err)
	}
	if td, _ := drafts.Load(context.Background(), "tenant-A"); strings.Contains(string(td.YAML), "coach's") {
		t.Fatal("Coach's save replaced the person's draft")
	}
	// The person's own save over Coach's goes through; Coach's over Coach's too.
	_ = drafts.Delete(context.Background(), "tenant-A")
	if err := drafts.Save(context.Background(), "tenant-A", []byte("a"), domain.PreparedByCoach); err != nil {
		t.Fatal(err)
	}
	if err := drafts.Save(context.Background(), "tenant-A", []byte("b"), domain.PreparedByCoach); err != nil {
		t.Fatal(err)
	}
	if err := drafts.Save(context.Background(), "tenant-A", []byte("c"), domain.PreparedByPerson); err != nil {
		t.Fatal(err)
	}
	// An observed save never replaces the person's draft either; it may replace Coach's.
	if err := drafts.Save(context.Background(), "tenant-A", []byte("o"), domain.PreparedByObserved); !errors.Is(err, domain.ErrPersonsDraft) {
		t.Fatalf("an observed save over the person's draft: %v", err)
	}
	_ = drafts.Delete(context.Background(), "tenant-A")
	for _, by := range []string{domain.PreparedByCoach, domain.PreparedByObserved, domain.PreparedByCoach} {
		if err := drafts.Save(context.Background(), "tenant-A", []byte(by), by); err != nil {
			t.Fatalf("%s over a draft no person wrote: %v", by, err)
		}
	}
	if err := drafts.Save(context.Background(), "tenant-A", []byte("c"), domain.PreparedByPerson); err != nil {
		t.Fatal(err)
	}
	// Activated as shown, it goes through.
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(validYAML)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, activateReq(t, mux))
	if rec.Code != http.StatusOK {
		t.Fatalf("activate as shown: %d %s", rec.Code, rec.Body.String())
	}
}

// Invariant: Coach's saved domain draft grants nothing: it's marked as Coach's, the active domain and the runtime are untouched, and only the person's activate changes them
// Category: authority
// Attack: Coach's save of a domain draft takes effect on calls before the person signs it, or reads as the person's own
// Refused: after Coach's save the active domain is unchanged and no runtime is reset; the draft is served prepared_by coach, read from the row
func TestCoachsDomainDraftGrantsNothing(t *testing.T) {
	t.Parallel()
	src := domain.NewMemorySource()
	drafts := domain.NewMemoryDraftSource()
	resetter := &fakeResetter{}
	h := handlers.NewDraftHandler(src, drafts, executors.DefaultRegistry(), resetter, nil, handlers.WithDraftAccountUnits(oneEUR))
	inner := http.NewServeMux()
	h.Register(inner)
	coach := withFakeIdentity(inner, auth.Identity{Tenant: "tenant-A", Subject: "coach", AgentID: auth.SetupAgentID, Roles: []string{auth.RoleSetupReader}})
	rec := httptest.NewRecorder()
	coach.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft?template=support-desk", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("Coach's save: %d %s", rec.Code, rec.Body.String())
	}
	var saved struct {
		Digest, PreparedBy string `json:"-"`
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	saved.Digest, _ = body["digest"].(string)
	saved.PreparedBy, _ = body["prepared_by"].(string)
	stored, _ := drafts.Load(context.Background(), "tenant-A")
	if saved.PreparedBy != domain.PreparedByCoach || saved.Digest != domain.DraftDigest(stored.YAML) {
		t.Errorf("Coach's save served %+v", saved)
	}
	if _, err := src.Load(context.Background(), "tenant-A"); err == nil {
		t.Error("Coach's draft reached the active domain")
	}
	if len(resetter.calls) != 0 {
		t.Errorf("Coach's save reset the runtime: %v", resetter.calls)
	}
	// Coach's key can't activate it, even with its digest: activation is the person's.
	rec = httptest.NewRecorder()
	coach.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/domain/draft/activate", strings.NewReader(`{"digest":"`+saved.Digest+`"}`)))
	if rec.Code == http.StatusOK {
		t.Fatal("Coach's key activated a domain")
	}
	if td, err := drafts.Load(context.Background(), "tenant-A"); err != nil || td.PreparedBy != domain.PreparedByCoach {
		t.Errorf("the stored draft: %+v %v", td, err)
	}
}

// Invariant: who prepared a domain draft is said truly for each saver: the person's own session, Coach's setup key, or an unbound runtime key (KIFF Guard's observe mode)
// Category: authority
// Attack: a draft an unbound runtime key saved is stored as the person's, so its lines read "you wrote these rules" and the person signs on that
// Refused: prepared_by is person only for a person's session, coach for the setup key, observed for an unbound runtime key
func TestADomainDraftSaysTrulyWhoPreparedIt(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		id   auth.Identity
		want string
	}{
		"the person":             {auth.Identity{Tenant: "tenant-A", Subject: "subj", Roles: []string{"tenant_owner"}}, domain.PreparedByPerson},
		"Coach's setup key":      {auth.Identity{Tenant: "tenant-A", Subject: "coach", AgentID: auth.SetupAgentID, Roles: []string{auth.RoleSetupReader}, APIKey: true}, domain.PreparedByCoach},
		"an unbound runtime key": {auth.Identity{Tenant: "tenant-A", Subject: "guard", APIKey: true}, domain.PreparedByObserved},
		"an account key":         {auth.Identity{Tenant: "tenant-A", Subject: "app", APIKey: true, Roles: []string{"admin"}}, domain.PreparedByObserved},
	} {
		drafts := domain.NewMemoryDraftSource()
		h := handlers.NewDraftHandler(domain.NewMemorySource(), drafts, executors.DefaultRegistry(), &fakeResetter{}, nil, handlers.WithDraftAccountUnits(oneEUR))
		inner := http.NewServeMux()
		h.Register(inner)
		rec := httptest.NewRecorder()
		// Coach's key saves only a standard domain by its slug; every other saver sends YAML.
		req := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(validYAML))
		if auth.IsSetup(c.id) {
			req = httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft?template=invoices", nil)
		}
		withFakeIdentity(inner, c.id).ServeHTTP(rec, req)
		td, err := drafts.Load(context.Background(), "tenant-A")
		if rec.Code != http.StatusOK || err != nil || td.PreparedBy != c.want {
			t.Errorf("%s: %d, prepared_by %q, want %q (%v)", name, rec.Code, td.PreparedBy, c.want, err)
		}
	}
}

// oneEUR is an account whose one connected money tool counts euros in cents.
func oneEUR(context.Context, string) ([]handlers.AccountUnit, error) {
	return []handlers.AccountUnit{{Unit: "EUR", Scale: 2}}, nil
}

// Invariant: a domain draft is activated only if KIFF can word it in the activator's language, so what's signed is what was read
// Category: consent
// Attack: a draft served with no lines (a custom domain unnamed, or named only in another language) is activated with the digest it was served beside, signed unread
// Refused: activate is a 422 draft_unworded with the lines_error, and nothing becomes active; the same domain named in the activator's language activates
func TestADraftKIFFCantWordIsNeverActivated(t *testing.T) {
	t.Parallel()
	unnamed := validYAML[:strings.Index(validYAML, "names:")]
	frOnly := strings.Replace(validYAML, "names:\n  en:", "names:\n  fr:", 1)
	for name, c := range map[string]struct {
		yaml string
		want int
	}{
		"unnamed":                  {unnamed, http.StatusUnprocessableEntity},
		"named only in French":     {frOnly, http.StatusUnprocessableEntity},
		"named in the activator's": {validYAML, http.StatusOK},
		// A name is plain, bounded words, or nothing is worded.
		"a bidi override in a name": {strings.Replace(validYAML, "NOOP: Do nothing", "NOOP: \"Do nothing\\u202E gnihton oD\"", 1), http.StatusUnprocessableEntity},
		"a padded name":             {strings.Replace(validYAML, "NOOP: Do nothing", "NOOP: \"Do nothing \"", 1), http.StatusUnprocessableEntity},
		"a name over 64 runes":      {strings.Replace(validYAML, "NOOP: Do nothing", "NOOP: "+strings.Repeat("x", 65), 1), http.StatusUnprocessableEntity},
	} {
		mux, src, _, _ := newDraftTestRig(t, "tenant-A")
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(c.yaml)))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, activateReq(t, mux))
		if rec.Code != c.want {
			t.Errorf("%s: activate = %d, want %d: %s", name, rec.Code, c.want, rec.Body)
			continue
		}
		_, err := src.Load(context.Background(), "tenant-A")
		if c.want != http.StatusOK {
			if !strings.Contains(rec.Body.String(), `"draft_unworded"`) || !strings.Contains(rec.Body.String(), `"lines_error":"unworded"`) {
				t.Errorf("%s: body %s", name, rec.Body)
			}
			if !errors.Is(err, domain.ErrDomainNotFound) {
				t.Errorf("%s: a domain became active: %v", name, err)
			}
		} else if err != nil {
			t.Errorf("%s: nothing active: %v", name, err)
		}
	}
}
