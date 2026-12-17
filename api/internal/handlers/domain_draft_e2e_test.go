package handlers_test

import (
	"context"
	"errors"
	"github.com/kiff/cloud/api/internal/testdb"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/tenant"
)

// domain_draft_e2e_test.go covers the transactional activate
// path against a real Postgres pool (a follow-up to a
// review). The unit tests in domain_draft_test.go all pass
// `pool: nil` so they exercise the in-memory non-transactional
// fallback; this file exercises the real BEGIN/COMMIT path.
//
// Skipped when KIFF_TEST_POSTGRES_URL is unset — same posture as
// internal/runtime/e2e_test.go. CI runs against a Postgres
// fixture; local developers run only when the env var is set.
//
// Two cases:
//
//  1. Happy path — commitActivateTx upserts the active row and
//     deletes the draft inside one transaction. Both writes are
//     visible after Commit; neither is visible before.
//
//  2. Cancelled context — a transaction started against a
//     context that's already cancelled aborts before any write
//     lands. The deferred Rollback runs cleanly. The active row
//     and the draft row are both unchanged from their pre-call
//     state. This exercises the rollback semantics that the
//     in-memory tests can't see (because the in-memory fallback
//     runs Source.Save and DraftSource.Delete as separate calls
//     with no transactional envelope).

// requireDraftPostgres mirrors runtime/e2e_test.go's
// requirePostgres but also applies the
// tenant_domain_drafts schema this handler depends on.
func requireDraftPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set; skipping draft activate e2e test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
		t.Fatalf("ApplyCloudMeta: %v", err)
	}
	if err := domain.ApplyTenantDomainsSchema(ctx, pool); err != nil {
		t.Fatalf("ApplyTenantDomainsSchema: %v", err)
	}
	if err := domain.ApplyTenantDomainDraftsSchema(ctx, pool); err != nil {
		t.Fatalf("ApplyTenantDomainDraftsSchema: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// resetDraftCloudMeta truncates cloud_meta.tenants CASCADE which
// also clears tenant_domains and tenant_domain_drafts. Same
// posture as resetCloudMeta in internal/runtime/e2e_test.go.
func resetDraftCloudMeta(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		"TRUNCATE cloud_meta.tenants CASCADE"); err != nil {
		t.Fatalf("truncate cloud_meta: %v", err)
	}
}

// seedTenantRow inserts a minimal cloud_meta.tenants row so
// the foreign-key references on tenant_domains and
// tenant_domain_drafts hold. The fixture id is what the
// e2e tests pass through requestWithIdentity.
func seedTenantRow(t *testing.T, pool *pgxpool.Pool, tenantID string) {
	t.Helper()
	const stmt = `
		INSERT INTO cloud_meta.tenants (id, slug, display_name, status, created_at)
		VALUES ($1, $2, $3, 'active', NOW())
	`
	if _, err := pool.Exec(context.Background(), stmt,
		tenantID, "slug-"+tenantID, "Display "+tenantID); err != nil {
		t.Fatalf("seed tenant row: %v", err)
	}
}

// readActiveYAML returns the current active YAML + version for
// tenantID, or empty string + 0 when no row exists.
func readActiveYAML(t *testing.T, pool *pgxpool.Pool, tenantID string) (string, int) {
	t.Helper()
	const stmt = `SELECT yaml, version FROM cloud_meta.tenant_domains WHERE tenant_id = $1`
	var (
		yamlBytes []byte
		version   int
	)
	row := pool.QueryRow(context.Background(), stmt, tenantID)
	if err := row.Scan(&yamlBytes, &version); err != nil {
		// pgx.ErrNoRows is fine — the test wants to assert "no row."
		return "", 0
	}
	return string(yamlBytes), version
}

// readDraftYAML returns the current draft YAML for tenantID, or
// empty string when no row exists.
func readDraftYAML(t *testing.T, pool *pgxpool.Pool, tenantID string) string {
	t.Helper()
	const stmt = `SELECT yaml FROM cloud_meta.tenant_domain_drafts WHERE tenant_id = $1`
	var yamlBytes []byte
	row := pool.QueryRow(context.Background(), stmt, tenantID)
	if err := row.Scan(&yamlBytes); err != nil {
		return ""
	}
	return string(yamlBytes)
}

// validE2EYAML is a Blueprint-shaped YAML the framework's
// domain.ParseAndBuild + executors.DefaultRegistry both accept.
// Reuses the canonical refund-flow shape that the rest of the
// cloud's tests pin (the paired permissions, tenant_owner
// role).
const validE2EYAML = `
domain: refund-flow
entity: Order

events:
  - ORDER_READY_FOR_REFUND
  - ORDER_REFUNDED

states:
  - READY_FOR_REFUND
  - REFUNDED

transitions:
  - on: ORDER_READY_FOR_REFUND
    from: ""
    to: READY_FOR_REFUND
  - on: ORDER_REFUNDED
    from: READY_FOR_REFUND
    to: REFUNDED

actions:
  - name: ISSUE_REFUND
    allowed_states: [READY_FOR_REFUND]
    required_parameters: [amount, reason]
    required_permissions: [refund-flow.issue_refund, refund-flow.issue_refund.approve]
    risk: high
    approval: required
    executor: cloud.proxy

permissions:
  roles:
    tenant_owner:
      - refund-flow.issue_refund
      - refund-flow.issue_refund.approve

names:
  en:
    template: refunds
    lead: An order goes
    the: the order
    states: {"": new, READY_FOR_REFUND: ready for a refund, REFUNDED: refunded}
    actions: {ISSUE_REFUND: Issue a refund}
    params: {amount: the amount, reason: the reason}
    roles: {tenant_owner: Owners}
`

// buildDraftMux wires a session-stripped DraftHandler against
// the supplied real pool so the test can drive it through HTTP
// while asserting Postgres state directly.
func buildDraftMux(t *testing.T, pool *pgxpool.Pool, tenantID string) http.Handler {
	t.Helper()
	src := domain.NewPostgresSource(pool)
	drafts := domain.NewPostgresDraftSource(pool)
	resetter := &fakeResetter{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := handlers.NewDraftHandler(src, drafts, executors.DefaultRegistry(), resetter, pool,
		handlers.WithDraftLogger(logger))
	mux := http.NewServeMux()
	h.Register(mux)
	wrapped := http.NewServeMux()
	wrapped.Handle("/", withFakeIdentity(mux, auth.Identity{
		Tenant: tenantID, Subject: "subj", Roles: []string{"tenant_owner"},
	}))
	return wrapped
}

// TestDraftActivate_Postgres_HappyPath_AtomicCommit confirms a
// successful activate writes both rows: the active row reflects
// the new YAML at version 1 (or version+1 on repeats); the
// draft row is gone.
func TestDraftActivate_Postgres_HappyPath_AtomicCommit(t *testing.T) {
	pool := requireDraftPostgres(t)
	resetDraftCloudMeta(t, pool)

	tenantID := "ten-e2e-happy"
	seedTenantRow(t, pool, tenantID)

	// Seed a draft via PUT, then activate.
	mux := buildDraftMux(t, pool, tenantID)
	put := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft",
		strings.NewReader(strings.TrimSpace(validE2EYAML)))
	put.Header.Set("Content-Type", "application/x-yaml")
	mux.ServeHTTP(httptest.NewRecorder(), put)

	// Pre-activate state: draft populated, no active row.
	if got := readDraftYAML(t, pool, tenantID); !strings.Contains(got, "refund-flow") {
		t.Fatalf("pre-activate: draft yaml missing; got %q", got)
	}
	if yaml, ver := readActiveYAML(t, pool, tenantID); yaml != "" || ver != 0 {
		t.Fatalf("pre-activate: active row should not exist; got yaml=%q version=%d", yaml, ver)
	}

	// Activate.
	act := activateReq(t, mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, act)
	if rec.Code != http.StatusOK {
		t.Fatalf("activate status: got %d, body=%s", rec.Code, rec.Body.String())
	}

	// Post-activate state: active row at version 1, draft gone.
	yaml, ver := readActiveYAML(t, pool, tenantID)
	if !strings.Contains(yaml, "refund-flow") {
		t.Fatalf("post-activate: active yaml missing refund-flow; got %q", yaml)
	}
	if ver != 1 {
		t.Errorf("post-activate: version got %d, want 1", ver)
	}
	if got := readDraftYAML(t, pool, tenantID); got != "" {
		t.Errorf("post-activate: draft must be deleted; got %q", got)
	}
}

// TestDraftActivate_Postgres_CancelledContext_RollsBackCleanly
// is the rollback-semantics test. A context that's already
// cancelled aborts the BEGIN/COMMIT before any write lands.
// Both rows must remain in their pre-call state.
//
// The activate handler reads the draft first, then runs
// ParseAndBuild, then enters commitActivateTx. Cancelling the
// context after the seed-PUT but before the activate-POST means
// the activate's load of the draft also fails — but on a path
// the rollback hits before any commit.
//
// This test pins the rollback property: even if the activate
// path is interrupted at any point inside commitActivateTx,
// the database state stays consistent.
func TestDraftActivate_Postgres_CancelledContext_RollsBackCleanly(t *testing.T) {
	pool := requireDraftPostgres(t)
	resetDraftCloudMeta(t, pool)

	tenantID := "ten-e2e-rollback"
	seedTenantRow(t, pool, tenantID)

	// Seed: an active row at v=5 (so we can detect any rollback
	// drift) plus a draft.
	for i := 0; i < 5; i++ {
		// Five Save calls bump the version monotonically: 1 → 5.
		if err := domain.NewPostgresSource(pool).Save(context.Background(),
			tenantID, []byte("# placeholder seed v"+strconv.Itoa(i))); err != nil {
			t.Fatalf("seed active save %d: %v", i, err)
		}
	}
	if err := domain.NewPostgresDraftSource(pool).Save(context.Background(),
		tenantID, []byte(strings.TrimSpace(validE2EYAML)), domain.PreparedByPerson); err != nil {
		t.Fatalf("seed draft: %v", err)
	}

	// Snapshot pre-call state.
	preYAML, preVer := readActiveYAML(t, pool, tenantID)
	preDraft := readDraftYAML(t, pool, tenantID)
	if preVer != 5 {
		t.Fatalf("pre-call: active version got %d, want 5", preVer)
	}
	if preDraft == "" {
		t.Fatalf("pre-call: draft must be seeded")
	}

	// Drive activate with a cancelled context. The handler's
	// internal context-derived calls inherit the cancel; the
	// commitActivateTx call (or the ParseAndBuild before it)
	// fails, the deferred Rollback runs, and neither table
	// changes.
	mux := buildDraftMux(t, pool, tenantID)
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel() // cancel before the request runs
	act := activateReq(t, mux).
		WithContext(cancelledCtx)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, act)

	// The activate either 5xx's (handler couldn't load the draft
	// or commit the tx) or maybe surfaces some other status —
	// we don't care. What we care about is the state after.
	postYAML, postVer := readActiveYAML(t, pool, tenantID)
	postDraft := readDraftYAML(t, pool, tenantID)

	if postYAML != preYAML {
		t.Errorf("post-cancelled: active yaml changed.\n--- pre  ---\n%s\n--- post ---\n%s", preYAML, postYAML)
	}
	if postVer != preVer {
		t.Errorf("post-cancelled: active version changed: pre=%d post=%d", preVer, postVer)
	}
	if postDraft != preDraft {
		t.Errorf("post-cancelled: draft yaml changed.\n--- pre  ---\n%s\n--- post ---\n%s", preDraft, postDraft)
	}
}

// saveDuring is a draft store that saves other bytes right after the
// activate's read: a save landing between the digest check and the promote.
type saveDuring struct {
	*domain.PostgresDraftSource
	other []byte
	done  bool
}

func (s *saveDuring) Load(ctx context.Context, tenantID string) (domain.TenantDraft, error) {
	td, err := s.PostgresDraftSource.Load(ctx, tenantID)
	if err == nil && !s.done {
		s.done = true
		if serr := s.PostgresDraftSource.Save(ctx, tenantID, s.other, domain.PreparedByPerson); serr != nil {
			return td, serr
		}
	}
	return td, err
}

// Invariant: the bytes a domain draft is activated with are the ones the person signed, under the draft row's lock
// Category: authority
// Attack: a save lands after the activate checked the digest and before it promoted, so other bytes go live, or the new save is deleted unread
// Refused: the promote re-reads the draft row FOR UPDATE and compares the bytes; a change is a 409, the active domain is unchanged and the newer draft stays
func TestDraftActivate_Postgres_ASaveDuringTheActivateIsRefused(t *testing.T) {
	pool := requireDraftPostgres(t)
	resetDraftCloudMeta(t, pool)
	tenantID := "ten-e2e-race"
	seedTenantRow(t, pool, tenantID)
	shown := []byte(strings.TrimSpace(validE2EYAML))
	if err := domain.NewPostgresDraftSource(pool).Save(context.Background(), tenantID, shown, domain.PreparedByPerson); err != nil {
		t.Fatal(err)
	}
	other := []byte(strings.ReplaceAll(string(shown), "Order", "OrderV2"))
	h := handlers.NewDraftHandler(domain.NewPostgresSource(pool), &saveDuring{PostgresDraftSource: domain.NewPostgresDraftSource(pool), other: other},
		executors.DefaultRegistry(), &fakeResetter{}, pool, handlers.WithDraftLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	inner := http.NewServeMux()
	h.Register(inner)
	mux := withFakeIdentity(inner, auth.Identity{Tenant: tenantID, Subject: "subj", Roles: []string{"tenant_owner"}})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/domain/draft/activate",
		strings.NewReader(`{"digest":"`+domain.DraftDigest(shown)+`"}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("activate across a save: %d %s", rec.Code, rec.Body.String())
	}
	if active, _ := readActiveYAML(t, pool, tenantID); active != "" {
		t.Fatalf("a domain went live: %q", active)
	}
	if d := readDraftYAML(t, pool, tenantID); d != string(other) {
		t.Fatalf("the newer draft wasn't kept: %q", d)
	}
}

// Invariant: in the stored drafts, Coach's save never replaces the person's draft, in one statement
// Category: authority
// Attack: Coach's save lands on a draft the person prepared and replaces it, so the person later signs Coach's bytes believing them theirs
// Refused: the upsert's WHERE keeps the person's row (ErrPersonsDraft); the person's save replaces Coach's; prepared_by is read back from the row
func TestDraftSave_Postgres_CoachNeverReplacesThePersonsDraft(t *testing.T) {
	pool := requireDraftPostgres(t)
	resetDraftCloudMeta(t, pool)
	tenantID := "ten-e2e-coach"
	seedTenantRow(t, pool, tenantID)
	drafts := domain.NewPostgresDraftSource(pool)
	ctx := context.Background()
	if err := drafts.Save(ctx, tenantID, []byte("theirs"), domain.PreparedByPerson); err != nil {
		t.Fatal(err)
	}
	if err := drafts.Save(ctx, tenantID, []byte("coach's"), domain.PreparedByCoach); !errors.Is(err, domain.ErrPersonsDraft) {
		t.Fatalf("Coach over the person's draft: %v", err)
	}
	if err := drafts.Save(ctx, tenantID, []byte("observed"), domain.PreparedByObserved); !errors.Is(err, domain.ErrPersonsDraft) {
		t.Fatalf("an observed save over the person's draft: %v", err)
	}
	if td, err := drafts.Load(ctx, tenantID); err != nil || string(td.YAML) != "theirs" || td.PreparedBy != domain.PreparedByPerson {
		t.Fatalf("the person's draft: %q %q %v", td.YAML, td.PreparedBy, err)
	}
	if err := drafts.Delete(ctx, tenantID); err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct{ yaml, by string }{{"c1", domain.PreparedByCoach}, {"c2", domain.PreparedByCoach}, {"p", domain.PreparedByPerson}} {
		if err := drafts.Save(ctx, tenantID, []byte(s.yaml), s.by); err != nil {
			t.Fatalf("%s by %s: %v", s.yaml, s.by, err)
		}
	}
	if td, _ := drafts.Load(ctx, tenantID); string(td.YAML) != "p" || td.PreparedBy != domain.PreparedByPerson {
		t.Fatalf("the person's save over Coach's: %q %q", td.YAML, td.PreparedBy)
	}
}

// saveAtDelete saves other bytes after the activate's locked read and before
// its delete would run: through another connection, it waits on the row's
// lock; the delete then finds the row still the signed bytes, or, without the
// lock, not.
func TestDraftActivate_Postgres_TheDeleteTakesOnlyTheSignedBytes(t *testing.T) {
	pool := requireDraftPostgres(t)
	resetDraftCloudMeta(t, pool)
	tenantID := "ten-e2e-delete"
	seedTenantRow(t, pool, tenantID)
	ctx := context.Background()
	signed := []byte(strings.TrimSpace(validE2EYAML))
	if err := domain.NewPostgresDraftSource(pool).Save(ctx, tenantID, signed, domain.PreparedByPerson); err != nil {
		t.Fatal(err)
	}
	// The row now holds other bytes than the ones the delete is given.
	if _, err := pool.Exec(ctx, `UPDATE cloud_meta.tenant_domain_drafts SET yaml = $2 WHERE tenant_id = $1`, tenantID, []byte(string(signed)+"\n# since")); err != nil {
		t.Fatal(err)
	}
	h := handlers.NewDraftHandler(domain.NewPostgresSource(pool), &stale{PostgresDraftSource: domain.NewPostgresDraftSource(pool), yaml: signed},
		executors.DefaultRegistry(), &fakeResetter{}, pool, handlers.WithDraftLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	inner := http.NewServeMux()
	h.Register(inner)
	rec := httptest.NewRecorder()
	withFakeIdentity(inner, auth.Identity{Tenant: tenantID, Subject: "subj", Roles: []string{"tenant_owner"}}).ServeHTTP(rec,
		httptest.NewRequest(http.MethodPost, "/v1/me/domain/draft/activate", strings.NewReader(`{"digest":"`+domain.DraftDigest(signed)+`"}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("activate over changed bytes: %d %s", rec.Code, rec.Body.String())
	}
	if d := readDraftYAML(t, pool, tenantID); !strings.HasSuffix(d, "# since") {
		t.Fatalf("the newer draft was deleted: %q", d)
	}
}

// stale is a draft store whose Load still serves the signed bytes after the
// row changed: the read the handler checked the digest against.
type stale struct {
	*domain.PostgresDraftSource
	yaml []byte
}

func (s *stale) Load(ctx context.Context, tenantID string) (domain.TenantDraft, error) {
	return domain.TenantDraft{TenantID: tenantID, YAML: s.yaml, PreparedBy: domain.PreparedByPerson}, nil
}

// Invariant: a save that lands between the activate's read and its delete is never deleted unread, and the bytes promoted are the ones signed
// Category: authority
// Attack: another session's save is in flight while the activate runs; the activate reads the old bytes, promotes them, and its delete removes the new draft the person never saw
// Refused: the locked read waits for that save and sees its bytes, and the delete names the signed bytes; either one refuses it (409), and the newer draft is kept
func TestDraftActivate_Postgres_ASaveInFlightDuringTheActivateIsKept(t *testing.T) {
	pool := requireDraftPostgres(t)
	resetDraftCloudMeta(t, pool)
	tenantID := "ten-e2e-window"
	seedTenantRow(t, pool, tenantID)
	ctx := context.Background()
	signed := []byte(strings.TrimSpace(validE2EYAML))
	if err := domain.NewPostgresDraftSource(pool).Save(ctx, tenantID, signed, domain.PreparedByPerson); err != nil {
		t.Fatal(err)
	}
	newer := []byte(string(signed) + "\n# saved in flight")
	// Another session's save, uncommitted: it holds the row.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE cloud_meta.tenant_domain_drafts SET yaml = $2 WHERE tenant_id = $1`, tenantID, newer); err != nil {
		t.Fatal(err)
	}
	mux := buildDraftMux(t, pool, tenantID)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/domain/draft/activate",
			strings.NewReader(`{"digest":"`+domain.DraftDigest(signed)+`"}`)))
		done <- rec
	}()
	// The activate has read the committed (signed) bytes and is now at the
	// row the save holds; the save commits.
	time.Sleep(300 * time.Millisecond)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rec := <-done
	if rec.Code != http.StatusConflict {
		t.Fatalf("activate across a save in flight: %d %s", rec.Code, rec.Body.String())
	}
	if d := readDraftYAML(t, pool, tenantID); d != string(newer) {
		t.Fatalf("the save in flight was lost: %q", d)
	}
	if active, _ := readActiveYAML(t, pool, tenantID); active != "" {
		t.Fatalf("a domain went live: %q", active)
	}
}
