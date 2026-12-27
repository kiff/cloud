package agents_test

import (
	"context"
	"errors"
	"fmt"
	"github.com/kiff/cloud/api/internal/testdb"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/pgschema"
	"github.com/kiff/cloud/api/internal/tenant"
)

func TestNormalizeID(t *testing.T) {
	for _, ok := range []string{"refund-agent", " agent://refund-agent-prod ", "Claude e2e"} {
		if _, err := agents.NormalizeID(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "   ", strings.Repeat("a", 201), "bad\nname"} {
		if _, err := agents.NormalizeID(bad); !errors.Is(err, agents.ErrInvalidID) {
			t.Errorf("%q: err = %v, want ErrInvalidID", bad, err)
		}
	}
}

func TestMemoryStore(t *testing.T) { exerciseStore(t, agents.NewMemoryStore(), "t1") }

func TestPostgresStore(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set; skipping Postgres-backed test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // idempotent
		if err := agents.ApplySchema(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	const tid = "pg-agents"
	if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, display_name) VALUES ($1,$1,$1) ON CONFLICT (id) DO NOTHING`, tid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM cloud_meta.tenants WHERE id = $1`, tid) })
	_, _ = pool.Exec(ctx, `DELETE FROM cloud_meta.agents WHERE tenant_id = $1`, tid)
	exerciseStore(t, agents.NewPostgresStore(pool), tid)
}

// Invariant: the name KIFF keeps for an agent is its first draft's label or its person's own, and no later draft's
// Category: truth
// Attack: names that a restore, a try or an agent's own change wrote over the kept one, from before each stopped doing so;
// and the schema applied anew over a name its person gave since
// Refused: each is the first draft's label again, whatever the wrong one looks like; its person's stands
func TestPostgresNamesThatALaterDraftWroteArePutRight(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set; skipping Postgres-backed test")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	apply := func() {
		t.Helper()
		if err := pgschema.Forget(ctx, pool, "agents/agents"); err != nil {
			t.Fatal(err)
		}
		if err := agents.ApplySchema(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{tenant.ApplyCloudMeta(ctx, pool), agentdrafts.ApplySchema(ctx, pool)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	apply()
	const tid = "pg-agents-named"
	if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, display_name) VALUES ($1,$1,$1) ON CONFLICT (id) DO NOTHING`, tid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM cloud_meta.tenants WHERE id = $1`, tid) })
	type draft struct {
		label   string
		restore bool
		status  string
	}
	store, at := agents.NewPostgresStore(pool), time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	want := map[string]string{}
	for _, a := range []struct {
		id, kept string
		drafts   []draft
		want     string
	}{
		{"went-back", "Refunds, version 1", []draft{{"Refunds", false, "claimed"}, {"Refunds", false, "confirmed"}, {"Refunds, version 1", true, "confirmed"}}, "Refunds"},
		{"tried", "Bills, trying version 3", []draft{{" Bills ", false, "claimed"}, {"Bills, trying version 3", true, "confirmed"}}, "Bills"},
		{"changed", "Approved already", []draft{{"Orders", false, "claimed"}, {"Approved already", false, "confirmed"}}, "Orders"},
		{"called-so", "Rules, version 2", []draft{{"Rules, version 2", false, "claimed"}, {"", false, "confirmed"}}, "Rules, version 2"}, // its own name
		{"only-back", "Stock, version 1", []draft{{"Stock, version 1", true, "confirmed"}}, ""},
		{"undone", "", []draft{{"Never made", false, "failed"}, {"Thrown away", false, "discarded"}, {"Post", false, "claimed"}}, "Post"},
		{"no-draft", "Desk", nil, "Desk"},
		{"made-named", "Till", []draft{{"Something else", false, "confirmed"}}, "Till"}, // no draft wrote it
		{"setup", "Coach", []draft{{"Setup", false, "claimed"}, {"Coach", false, "claimed"}}, "Coach"},
	} {
		if err := store.Ensure(ctx, agents.Agent{TenantID: tid, ID: a.id, Name: a.kept, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
		for i, d := range a.drafts {
			if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.agent_drafts (id, tenant_id, agent_id, label, cards, version, status, retire_rest, confirmed_at, expires_at, claim_hash)
				VALUES ($1, $2, $3, $4, '[]', 'v1', $5, $6, $7, now(), 'h')`, fmt.Sprintf("drf_%s_%d", a.id, i), tid, a.id, d.label, d.status, d.restore, at.Add(time.Duration(i)*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
		want[a.id] = a.want
	}
	names := func(when string) {
		t.Helper()
		all, err := store.List(ctx, tid)
		if err != nil || len(all) != len(want) {
			t.Fatalf("%s: %d agents, %v", when, len(all), err)
		}
		for _, a := range all {
			if a.Name != want[a.ID] {
				t.Errorf("%s: %s is %q, want %q", when, a.ID, a.Name, want[a.ID])
			}
		}
	}
	apply()
	names("put right")
	// Its person's own name stays, even one that a later draft also bore.
	if err := store.Rename(ctx, tid, "changed", "Approved already"); err != nil {
		t.Fatal(err)
	}
	want["changed"] = "Approved already"
	apply()
	names("applied anew")
}

func exerciseStore(t *testing.T, s agents.Store, tid string) {
	t.Helper()
	ctx := context.Background()
	at := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)

	if err := s.Create(ctx, agents.Agent{TenantID: tid, ID: "refund-agent", CreatedAt: at, CreatedBy: "owner"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, agents.Agent{TenantID: tid, ID: "refund-agent", CreatedAt: at}); !errors.Is(err, agents.ErrExists) {
		t.Errorf("duplicate create: %v, want ErrExists", err)
	}
	for i := 0; i < 2; i++ {
		if err := s.Ensure(ctx, agents.Agent{TenantID: tid, ID: "credit-agent", CreatedAt: at.Add(time.Minute)}); err != nil {
			t.Fatalf("ensure %d: %v", i, err)
		}
	}
	if err := s.Ensure(ctx, agents.Agent{TenantID: tid, ID: "refund-agent", CreatedAt: at.Add(time.Hour), CreatedBy: "later"}); err != nil {
		t.Fatal(err)
	}

	list, err := s.List(ctx, tid)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "refund-agent" || list[0].CreatedBy != "owner" || list[1].ID != "credit-agent" {
		t.Fatalf("list = %+v", list)
	}
	if got, err := s.Get(ctx, tid, list[0].ID); err != nil || got.ID != list[0].ID || got.TenantID != tid || got.Kind != list[0].Kind || got.ArchivedAt != nil {
		t.Fatalf("Get %s: %+v %v", list[0].ID, got, err)
	}
	if _, err := s.Get(ctx, tid+"-other", list[0].ID); !errors.Is(err, agents.ErrNotFound) {
		t.Fatalf("another account's agent: %v, want not found", err)
	}
	if other, _ := s.List(ctx, tid+"-other"); len(other) != 0 {
		t.Errorf("another tenant sees %d agents", len(other))
	}
	// Another tenant that knows the id cannot archive the agent.
	if err := s.Archive(ctx, tid+"-other", "credit-agent", at); !errors.Is(err, agents.ErrNotFound) {
		t.Errorf("archive across tenants: %v, want ErrNotFound", err)
	}
	if list, _ := s.List(ctx, tid); list[1].ArchivedAt != nil {
		t.Error("another tenant archived the agent")
	}

	if err := s.Archive(ctx, tid, "refund-agent", at.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.Archive(ctx, tid, "refund-agent", at.Add(3*time.Hour)); err != nil {
		t.Errorf("re-archive: %v", err)
	}
	if err := s.Archive(ctx, tid, "nobody", at); !errors.Is(err, agents.ErrNotFound) {
		t.Errorf("archive unknown: %v, want ErrNotFound", err)
	}
	list, _ = s.List(ctx, tid)
	if list[0].ArchivedAt == nil || !list[0].ArchivedAt.Equal(at.Add(2*time.Hour)) {
		t.Errorf("archived_at = %v, want the first archive time", list[0].ArchivedAt)
	}

	// A name, from the draft confirmed for the agent: set where it has none,
	// and never written over by a later one.
	named := func() string {
		t.Helper()
		list, _ := s.List(ctx, tid)
		for _, a := range list {
			if a.ID == "credit-agent" {
				return a.Name
			}
		}
		return "?"
	}
	for _, c := range []struct{ name, want string }{{"Credits", "Credits"}, {"", "Credits"}, {"Credits 2", "Credits"}} {
		if err := s.Ensure(ctx, agents.Agent{TenantID: tid, ID: "credit-agent", CreatedAt: at, Name: c.name}); err != nil {
			t.Fatal(err)
		}
		if got := named(); got != c.want {
			t.Errorf("after Ensure with %q: name %q, want %q", c.name, got, c.want)
		}
	}
	// Its person gives it another; one that ended, or was never made, takes none.
	if err := s.Rename(ctx, tid, "credit-agent", "Credits 2"); err != nil || named() != "Credits 2" {
		t.Errorf("rename: %v, name %q", err, named())
	}
	if err := s.Rename(ctx, tid+"-other", "credit-agent", "Theirs"); !errors.Is(err, agents.ErrNotFound) || named() != "Credits 2" {
		t.Errorf("rename from another account: %v, name %q", err, named())
	}
	for _, id := range []string{"nobody", "refund-agent"} {
		if err := s.Rename(ctx, tid, id, "Gone"); !errors.Is(err, agents.ErrNotFound) {
			t.Errorf("rename %s: %v, want ErrNotFound", id, err)
		}
	}
}

func TestStoresRefuseOutOfRuleIDs(t *testing.T) {
	s := agents.NewMemoryStore()
	for _, bad := range []string{"", strings.Repeat("a", 201), "bad\nid", " refund-agent", "refund-agent "} {
		if err := s.Create(context.Background(), agents.Agent{TenantID: "t1", ID: bad}); !errors.Is(err, agents.ErrInvalidID) {
			t.Errorf("Create(%q) = %v", bad, err)
		}
		if err := s.Ensure(context.Background(), agents.Agent{TenantID: "t1", ID: bad}); !errors.Is(err, agents.ErrInvalidID) {
			t.Errorf("Ensure(%q) = %v", bad, err)
		}
	}
}

// "~" is refused in an agent id: an agent's trial Cards are held by
// "<agent>~trial", so an agent named that way would be another's trial.
func TestAnAgentIDCantNameATrial(t *testing.T) {
	for _, id := range []string{"rae~trial", "~", "a~b"} {
		if _, err := agents.NormalizeID(id); err == nil {
			t.Errorf("%q accepted", id)
		}
	}
	if _, err := agents.NormalizeID("rae-trial"); err != nil {
		t.Errorf("rae-trial: %v", err)
	}
}
