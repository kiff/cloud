package agentdrafts

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

type hears struct {
	fail  bool
	heard []string
}

func (h *hears) Approved(_ context.Context, d D) error {
	h.heard = append(h.heard, d.ID)
	if h.fail {
		return errors.New("down")
	}
	return nil
}

// untold holds a store to what TellApproved rests on.
func untold(t *testing.T, s Store, tenant string) {
	t.Helper()
	ctx, t0 := context.Background(), time.Date(2026, 12, 27, 7, 0, 0, 0, time.UTC)
	draft := func(id string, at time.Time) {
		t.Helper()
		if err := s.Create(ctx, D{ID: id, TenantID: tenant, AgentID: "agt", Cards: json.RawMessage(`[]`), Version: "v-" + id, Status: Draft, ClaimHash: id, CreatedAt: at, ExpiresAt: at.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	yes := func(id string, at time.Time, finish bool) {
		t.Helper()
		draft(id, at)
		if _, err := s.Confirm(ctx, tenant, id, "v-"+id, "ana", "owner", nil, nil, at); err != nil {
			t.Fatal(err)
		}
		if finish {
			if _, err := s.Finish(ctx, tenant, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	yes(tenant+"-second", t0.Add(time.Minute), true)
	yes(tenant+"-first", t0, true)
	draft(tenant+"-waits", t0)                      // nobody said yes
	yes(tenant+"-half", t0, false)                  // its Cards aren't in force yet
	yes(tenant+"-old", t0.Add(-25*time.Hour), true) // a day ago and more
	yes(tenant+"-undone", t0, false)
	if _, err := s.Fail(ctx, tenant, tenant+"-undone", "no"); err != nil {
		t.Fatal(err)
	}
	owed := func() (ids []string) {
		t.Helper()
		ds, err := s.Untold(ctx, t0.Add(time.Hour-ToldFor), 1000)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range ds {
			if d.TenantID == tenant {
				ids = append(ids, strings.TrimPrefix(d.ID, tenant+"-"))
			}
		}
		return ids
	}
	if got := owed(); !slices.Equal(got, []string{"first", "second"}) {
		t.Fatalf("owed: %v", got)
	}
	if err := s.Told(ctx, "another", tenant+"-first", t0); err == nil || len(owed()) != 2 {
		t.Errorf("told by another account's name: %v, %v", err, owed())
	}
	if err := s.Told(ctx, tenant, tenant+"-first", t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := owed(); !slices.Equal(got, []string{"second"}) {
		t.Errorf("owed once one was taken: %v", got)
	}
	if d, err := s.Get(ctx, tenant, tenant+"-first"); err != nil || d.ToldAt == nil || !d.ToldAt.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("when it was taken: %v, %v", d.ToldAt, err)
	}
	if ds, err := s.Untold(ctx, t0.Add(-ToldFor), 1); err != nil || len(ds) != 1 {
		t.Errorf("one at most: %d, %v", len(ds), err)
	}
	// A yes given back stays owed, half taken back and whole, until it's taken: whoever asked still has to hear that nothing was
	// made. One that a person discarded is theirs, and nobody is told.
	yes(tenant+"-theirs", t0.Add(3*time.Minute), true)
	for id, by := range map[string]string{"second": YesGivenBack, "theirs": "ana"} {
		if _, err := s.Discard(ctx, tenant, tenant+"-"+id, by, t0.Add(4*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if got := owed(); !slices.Equal(got, []string{"second"}) {
		t.Errorf("owed as it's being taken back: %v", got)
	}
	if err := s.Settle(ctx, tenant, tenant+"-second"); err != nil {
		t.Fatal(err)
	}
	if got := owed(); !slices.Equal(got, []string{"second"}) {
		t.Errorf("owed once it's given back: %v", got)
	}
	if err := s.Told(ctx, tenant, tenant+"-second", t0.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := owed(); len(got) != 0 {
		t.Errorf("owed once it's taken: %v", got)
	}
}

func TestWhoseApprovalIsOwed(t *testing.T) { untold(t, NewMemoryStore(), "mem-yes") }

// The same of the stored drafts; and those approved before KIFF told of any aren't owed, so nothing old is made by itself.
func TestPostgresWhoseApprovalIsOwed(t *testing.T) {
	url, ctx := testdb.URL(t), context.Background()
	if url == "" {
		t.Skip(testdb.EnvVar + " not set")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
		t.Fatal(err)
	}
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(q, err)
		}
	}
	apply := func() {
		t.Helper()
		if err := ApplySchema(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	apply()
	run(`INSERT INTO cloud_meta.tenants (id, slug, status) VALUES ('pg-yes', 'pg-yes', 'active') ON CONFLICT (id) DO NOTHING`)
	run(`DELETE FROM cloud_meta.agent_drafts WHERE tenant_id = 'pg-yes'`)
	s := NewPostgresStore(pool)
	untold(t, s, "pg-yes")

	run(`ALTER TABLE cloud_meta.agent_drafts DROP COLUMN approval_told_at`)
	run(`DELETE FROM cloud_meta.schemas_applied WHERE name LIKE 'agentdrafts/%'`)
	apply()
	run(`DELETE FROM cloud_meta.schemas_applied WHERE name LIKE 'agentdrafts/%'`)
	ds, err := s.Untold(ctx, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 1000)
	if err != nil || slices.ContainsFunc(ds, func(d D) bool { return d.TenantID == "pg-yes" }) {
		t.Fatalf("a yes from before is owed: %d, %v", len(ds), err)
	}
	apply() // again, as at each start: one approved since stays owed
	at := time.Now().UTC().Truncate(time.Second)
	if err := s.Create(ctx, D{ID: "pg-yes-new", TenantID: "pg-yes", AgentID: "agt", Cards: json.RawMessage(`[]`), Version: "v", Status: Draft, ClaimHash: "new", CreatedAt: at, ExpiresAt: at.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Confirm(ctx, "pg-yes", "pg-yes-new", "v", "ana", "owner", nil, nil, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Finish(ctx, "pg-yes", "pg-yes-new"); err != nil {
		t.Fatal(err)
	}
	run(`DELETE FROM cloud_meta.schemas_applied WHERE name LIKE 'agentdrafts/%'`)
	apply()
	if ds, err := s.Untold(ctx, at.Add(-time.Minute), 1000); err != nil || !slices.ContainsFunc(ds, func(d D) bool { return d.ID == "pg-yes-new" }) {
		t.Fatalf("one approved since isn't owed: %d, %v", len(ds), err)
	}
}

// Invariant: a yes reaches tafs cloud, whoever's screen is closed
// Category: truth of what's said
// Attack: tafs cloud is down as somebody says yes on their phone, and what they approved is never made; or a yes of last week is
// Refused: it's told again until it's taken, once; past a day it's never told
func TestAnApprovalIsToldUntilItsTaken(t *testing.T) {
	ctx, t0 := context.Background(), time.Date(2026, 12, 27, 7, 0, 0, 0, time.UTC)
	s, to := NewMemoryStore(), &hears{fail: true}
	_ = s.Create(ctx, D{ID: "d1", TenantID: "t1", AgentID: "agt", Version: "v", Status: Draft, ExpiresAt: t0.Add(time.Hour)})
	pass := func(at time.Time) int {
		t.Helper()
		n, err := TellApproved(ctx, s, to, at, func(D, error) {})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if pass(t0); len(to.heard) != 0 {
		t.Fatal("told of a draft that nobody approved")
	}
	_, _ = s.Confirm(ctx, "t1", "d1", "v", "ana", "owner", nil, nil, t0)
	_, _ = s.Finish(ctx, "t1", "d1")
	for i := range 3 {
		if n := pass(t0.Add(time.Duration(i) * time.Minute)); n != 0 || len(to.heard) != i+1 {
			t.Fatalf("while it's down, pass %d: %d taken, %v heard", i, n, to.heard)
		}
	}
	late := NewMemoryStore()
	d, _ := s.Get(ctx, "t1", "d1")
	_ = late.Create(ctx, d)
	to.fail = false
	if n := pass(t0.Add(time.Hour)); n != 1 || len(to.heard) != 4 {
		t.Fatalf("taken: %d, %v", n, to.heard)
	}
	if n := pass(t0.Add(2 * time.Hour)); n != 0 || len(to.heard) != 4 {
		t.Fatalf("told again once it was taken: %v", to.heard)
	}
	if n, _ := TellApproved(ctx, late, to, t0.Add(25*time.Hour), func(D, error) {}); n != 0 || len(to.heard) != 4 {
		t.Fatalf("told a day later: %v", to.heard)
	}
}

// Each word carries KIFF's step for that draft, for tafs cloud's route alone, and says nothing else of it. Anything but a 2xx leaves it owed.
func TestTafsCloudHearsThatADraftWasApproved(t *testing.T) {
	ctx, now := context.Background(), time.Date(2026, 12, 27, 7, 0, 0, 0, time.UTC)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	key, iss, status := permit.Key{ID: "k1", Priv: priv}, "https://api.kiff.dev", http.StatusOK
	var tok string
	var body map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		tok, _ = strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		w.WriteHeader(status)
	}))
	defer srv.Close()
	to := TafsCloud{URL: srv.URL + "/v1/kiff-yes", Key: &key, Iss: iss, Now: func() time.Time { return now }}
	d := D{ID: "d1", TenantID: "ten_1", AgentID: "agt_1", Label: "Plumbing deposits", Version: "v"}
	if err := to.Approved(ctx, d); err != nil {
		t.Fatal(err)
	}
	keys := []permit.PublicKey{key.Public()}
	step, err := permit.VerifyApprovedStep(tok, iss, "ten_1", keys, now)
	if err != nil || step.Draft != "d1" || step.Aud != to.URL || len(body) != 2 || body["tenant"] != "ten_1" || body["draft"] != "d1" {
		t.Fatalf("step %+v, %v, body %v", step, err, body)
	}
	if _, err := permit.VerifyResumeStep(tok, iss, "ten_1", keys, now); err == nil {
		t.Error("an approval's word is taken for a resume's")
	}
	resume, _ := key.SignResumeStep(iss, to.URL, "ten_1", "agt_1", now)
	if _, err := permit.VerifyApprovedStep(resume, iss, "ten_1", keys, now); err == nil {
		t.Error("a resume's word is taken for an approval's")
	}
	for _, status = range []int{http.StatusServiceUnavailable, http.StatusConflict, http.StatusNotFound} {
		if err := to.Approved(ctx, d); err == nil {
			t.Errorf("a %d was taken", status)
		}
	}
	if err := to.Approved(ctx, D{TenantID: "ten_1"}); err == nil {
		t.Error("a word of no draft was sent")
	}
}
