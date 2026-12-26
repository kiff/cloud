package halts_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/halts"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

var ctx = context.Background()

// contract is what every Store does: a halt's first time is kept by a
// second halt and by a resume, an agent's halt and the account's are apart,
// and planque's ack is for the halt it saw, never a later one.
func contract(t *testing.T, s halts.Store, tenantID string) {
	t0 := time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)
	if h, _ := s.Get(ctx, tenantID, "rae"); h.On || !h.HaltedAt.IsZero() {
		t.Fatalf("never halted reads %+v", h)
	}
	h, began, err := s.Halt(ctx, tenantID, "rae", t0, "owner")
	if err != nil || !began || !h.On || !h.HaltedAt.Equal(t0) || h.HaltedBy != "owner" || h.PlanqueAck != nil {
		t.Fatalf("halt: %+v %v %v", h, began, err)
	}
	if h, began, _ := s.Halt(ctx, tenantID, "rae", t0.Add(time.Minute), "admin"); began || !h.HaltedAt.Equal(t0) || h.HaltedBy != "owner" {
		t.Fatalf("a second halt began one, or moved its time: %+v %v", h, began)
	}
	if a, _ := s.Get(ctx, tenantID, halts.Account); a.On {
		t.Fatal("an agent's halt halted the account")
	}
	if err := s.AckPlanque(ctx, tenantID, "rae", t0.Add(time.Second), t0.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if h, _ := s.Get(ctx, tenantID, "rae"); h.PlanqueAck != nil {
		t.Fatal("an ack for another halt's time was kept")
	}
	if err := s.AckPlanque(ctx, tenantID, "rae", t0, t0.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if h, _ := s.Get(ctx, tenantID, "rae"); h.PlanqueAck == nil || !h.PlanqueAck.Equal(t0.Add(2*time.Second)) {
		t.Fatalf("ack: %+v", h)
	}
	h, ended, err := s.Resume(ctx, tenantID, "rae", t0.Add(time.Hour), "owner")
	if err != nil || !ended || h.On || !h.HaltedAt.Equal(t0) || h.ResumedAt == nil || h.ResumedBy != "owner" {
		t.Fatalf("resume: %+v %v %v", h, ended, err)
	}
	if _, ended, _ := s.Resume(ctx, tenantID, "rae", t0.Add(2*time.Hour), "owner"); ended {
		t.Fatal("resuming what isn't halted ended one")
	}
	// A new halt starts again: its own time, and no ack from the last one.
	t1 := t0.Add(3 * time.Hour)
	if h, began, _ := s.Halt(ctx, tenantID, "rae", t1, "owner"); !began || !h.HaltedAt.Equal(t1) || h.PlanqueAck != nil {
		t.Fatalf("the next halt: %+v %v", h, began)
	}
	if h, _, _ := s.Halt(ctx, tenantID, halts.Account, t1.Add(time.Minute), "owner"); !h.On || h.AgentID != halts.Account {
		t.Fatalf("the account's halt: %+v", h)
	}
	e, err := halts.For(ctx, s, tenantID, "rae")
	if err != nil || !e.On() || !e.At().Equal(t1.Add(time.Minute)) || e.Confirmed() {
		t.Fatalf("effective: %+v %v", e, err)
	}
	if !e.Before(t1) || e.Before(t1.Add(2*time.Minute)) {
		t.Fatal("Before doesn't follow the latest halt")
	}
	if other, _ := halts.For(ctx, s, tenantID, "ada"); !other.On() || other.Own.On {
		t.Fatalf("another agent under the account's halt: %+v", other)
	}
}

// owed is what every Store does with a resume's word: it's owed from the resume until it's told, and only while its agent
// isn't halted again.
func owed(t *testing.T, s halts.Store, tenantID string) {
	t.Helper()
	t0 := time.Date(2026, 10, 23, 9, 0, 0, 0, time.UTC)
	names := func(since time.Time) string {
		t.Helper()
		hs, err := s.Owed(ctx, since, 10)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, h := range hs {
			if h.TenantID == tenantID {
				out = append(out, h.AgentID)
			}
		}
		return strings.Join(out, ",")
	}
	for i, a := range []string{"ada", "bo", "never"} {
		if _, _, err := s.Halt(ctx, tenantID, a, t0.Add(time.Duration(i)*time.Second), "owner"); err != nil {
			t.Fatal(err)
		}
	}
	if got := names(t0); got != "" {
		t.Fatalf("owed while halted: %q", got)
	}
	_, _, _ = s.Resume(ctx, tenantID, "ada", t0.Add(time.Hour), "owner")
	_, _, _ = s.Resume(ctx, tenantID, "bo", t0.Add(2*time.Hour), "owner")
	if got := names(t0); got != "ada,bo" {
		t.Fatalf("after two resumes: %q", got)
	}
	if got := names(t0.Add(90 * time.Minute)); got != "bo" {
		t.Fatalf("since after the first: %q", got)
	}
	// The word of another resume's hour doesn't count for this one's.
	if err := s.Told(ctx, tenantID, "ada", t0.Add(time.Minute), t0.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := names(t0); got != "ada,bo" {
		t.Fatalf("told of another hour: %q", got)
	}
	if err := s.Told(ctx, tenantID, "ada", t0.Add(time.Hour), t0.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	_, _, _ = s.Halt(ctx, tenantID, "bo", t0.Add(3*time.Hour), "owner")
	if got := names(t0); got != "" {
		t.Fatalf("one told and one halted again: %q", got)
	}
	// A later resume of the one that was told is owed anew.
	_, _, _ = s.Halt(ctx, tenantID, "ada", t0.Add(4*time.Hour), "owner")
	_, _, _ = s.Resume(ctx, tenantID, "ada", t0.Add(5*time.Hour), "owner")
	if got := names(t0); got != "ada" {
		t.Fatalf("resumed again: %q", got)
	}
}

func TestMemoryStore(t *testing.T) { contract(t, halts.NewMemoryStore(), "t1") }

func TestMemoryStoreOwesAResumesWord(t *testing.T) { owed(t, halts.NewMemoryStore(), "t1") }

type taker struct {
	fail  bool
	heard []string
}

func (k *taker) Resumed(_ context.Context, tenant, agent string) error {
	k.heard = append(k.heard, tenant+"/"+agent)
	if k.fail {
		return errors.New("down")
	}
	return nil
}

// Invariant: a yes to Resume reaches tafs cloud, whoever's screen is closed
// Category: truth of what's said
// Attack: tafs cloud is down for ten minutes after a resume, and nobody ever tells it; or a yes of last week starts a taf by itself
// Refused: it's told again until it takes it, once; and past a day it's never told
func TestAResumeIsToldUntilItsTaken(t *testing.T) {
	s, k := halts.NewMemoryStore(), &taker{fail: true}
	t0 := time.Date(2026, 10, 23, 9, 0, 0, 0, time.UTC)
	_, _, _ = s.Halt(ctx, "t1", halts.Account, t0, "owner")
	_, _, _ = s.Resume(ctx, "t1", halts.Account, t0.Add(time.Minute), "owner")
	noted := 0
	pass := func(at time.Time) int {
		t.Helper()
		n, err := halts.TellOwed(ctx, s, k, at, func(halts.Halt, error) { noted++ })
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i := range 10 {
		if n := pass(t0.Add(time.Duration(i+1) * time.Minute)); n != 0 {
			t.Fatal("taken while tafs cloud is down")
		}
	}
	k.fail = false
	if n := pass(t0.Add(11 * time.Minute)); n != 1 || len(k.heard) != 11 || noted != 11 || k.heard[10] != "t1/" {
		t.Fatalf("%d taken, %v heard, %d noted", n, k.heard, noted)
	}
	if n := pass(t0.Add(12 * time.Minute)); n != 0 || len(k.heard) != 11 {
		t.Fatalf("told twice: %v", k.heard)
	}
	_, _, _ = s.Halt(ctx, "t1", "ada", t0, "owner")
	_, _, _ = s.Resume(ctx, "t1", "ada", t0.Add(time.Minute), "owner")
	if n := pass(t0.Add(25 * time.Hour)); n != 0 || len(k.heard) != 11 {
		t.Fatalf("a day later: %v", k.heard)
	}
}

// Each word carries KIFF's step for that account and agent, for tafs cloud's route alone. Anything but a 2xx leaves it owed.
func TestTafsCloudHearsWhoWasResumed(t *testing.T) {
	now := time.Date(2026, 12, 26, 7, 0, 0, 0, time.UTC)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	key := permit.Key{ID: "k1", Priv: priv}
	status := http.StatusOK
	var step permit.ResumeStep
	var body map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		step, _ = permit.VerifyResumeStep(tok, "https://api.kiff.dev", "ten_1", []permit.PublicKey{key.Public()}, now)
		w.WriteHeader(status)
	}))
	defer srv.Close()
	to := halts.TafsCloud{URL: srv.URL + "/v1/kiff-halt", Key: &key, Iss: "https://api.kiff.dev", Now: func() time.Time { return now }}
	if err := to.Resumed(ctx, "ten_1", "agt_1"); err != nil {
		t.Fatal(err)
	}
	if step.Tenant != "ten_1" || step.Agent != "agt_1" || step.Aud != to.URL || body["tenant"] != "ten_1" || body["agent"] != "agt_1" {
		t.Fatalf("step %+v, body %v", step, body)
	}
	for _, status = range []int{http.StatusServiceUnavailable, http.StatusConflict, http.StatusNotFound} {
		if err := to.Resumed(ctx, "ten_1", ""); err == nil {
			t.Errorf("a %d was taken for a yes", status)
		}
	}
}

func TestPostgresStore(t *testing.T) {
	url := testdb.URL(t)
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
	if err := halts.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, `DELETE FROM cloud_meta.halts WHERE tenant_id = 'pg-halts'`)
	if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, status) VALUES ('pg-halts', 'pg-halts', 'active') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	contract(t, halts.NewPostgresStore(pool), "pg-halts")
	_, _ = pool.Exec(ctx, `DELETE FROM cloud_meta.halts WHERE tenant_id = 'pg-halts'`)
	owed(t, halts.NewPostgresStore(pool), "pg-halts")
	// The column added to a table that had resumes already: they're told, and the next one is owed.
	for _, q := range []string{`DELETE FROM cloud_meta.halts WHERE tenant_id = 'pg-halts'`, `ALTER TABLE cloud_meta.halts DROP COLUMN resume_told_at`,
		`INSERT INTO cloud_meta.halts (tenant_id, agent_id, halted, halted_at, resumed_at) VALUES ('pg-halts', 'old', false, now() - interval '2 hours', now() - interval '1 hour')`,
		`DELETE FROM cloud_meta.schemas_applied WHERE name = 'halts/halts'`} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	for range 2 {
		if err := halts.ApplySchema(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	if hs, err := halts.NewPostgresStore(pool).Owed(ctx, time.Now().Add(-3*time.Hour), 10); err != nil || len(hs) != 0 {
		t.Fatalf("a resume from before is owed: %+v %v", hs, err)
	}
}

func TestAnAgentIDTooLongIsRefused(t *testing.T) {
	long := make([]byte, 201)
	for i := range long {
		long[i] = 'a'
	}
	if _, _, err := halts.NewMemoryStore().Halt(ctx, "t1", string(long), time.Now(), "owner"); err == nil {
		t.Fatal("halted an id no agent can have")
	}
}
