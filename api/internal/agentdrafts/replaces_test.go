package agentdrafts_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// A draft replaces a waiting one for the same agent at the version read, in one step: the waiting draft's claim moves
// to it (never copied), the waiting one is marked replaced, and a claim on the waiting draft's id is the new one's,
// one hop and no more. Every other case is refused and changes nothing: another account, another agent, a stale
// version, a draft no longer waiting, a revision, an expired draft, and a second replace, at once or after.
func checkReplaces(t *testing.T, s agentdrafts.Store, tenantID, otherTenant, prefix string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	cards := json.RawMessage(`[{"id":"c","subject":"refunds"}]`)
	secret, hash := agentdrafts.NewClaimSecret()
	draft := func(id, tenantID, agent string) agentdrafts.D {
		return agentdrafts.D{ID: prefix + id, TenantID: tenantID, AgentID: agent, Label: id, Cards: cards,
			Version: agentdrafts.VersionOf(agent, id, cards), Status: agentdrafts.Draft, CreatedBy: "setup-agent",
			CreatedAt: now, ExpiresAt: now.Add(agentdrafts.DefaultTTL), ClaimHash: hash}
	}
	coach := draft("coach", tenantID, "refunds")
	if err := s.Create(ctx, coach); err != nil {
		t.Fatal(err)
	}
	built := func(id, tenantID, agent, version string) agentdrafts.D {
		d := draft(id, tenantID, agent)
		d.ClaimHash = ""
		d.Replaces = &agentdrafts.Replacement{Draft: coach.ID, Version: version}
		return d
	}
	revision := built("revision", tenantID, "refunds", coach.Version)
	revision.Revision = true
	for name, c := range map[string]struct {
		d    agentdrafts.D
		want error
	}{
		"another account": {built("other-tenant", otherTenant, "refunds", coach.Version), agentdrafts.ErrNotFound},
		"another agent":   {built("other-agent", tenantID, "someones-taf", coach.Version), agentdrafts.ErrState},
		"a stale version": {built("stale", tenantID, "refunds", "v-old"), agentdrafts.ErrVersion},
		"a revision":      {revision, agentdrafts.ErrState},
		"a draft not exists": {func() agentdrafts.D {
			d := built("nothing", tenantID, "refunds", "v")
			d.Replaces.Draft = prefix + "none"
			return d
		}(), agentdrafts.ErrNotFound},
	} {
		if err := s.Create(ctx, c.d); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	// Two replaces at once: exactly one takes the draft.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = s.Create(ctx, built([]string{"built-a", "built-b"}[i], tenantID, "refunds", coach.Version))
		}(i)
	}
	wg.Wait()
	won := ""
	for i, err := range errs {
		switch {
		case err == nil && won == "":
			won = prefix + []string{"built-a", "built-b"}[i]
		case err == nil:
			t.Fatal("two replaces of one draft both took it")
		case !errors.Is(err, agentdrafts.ErrState):
			t.Fatalf("the losing replace: %v", err)
		}
	}
	if won == "" {
		t.Fatalf("no replace took the draft: %v", errs)
	}
	old, err := s.Get(ctx, tenantID, coach.ID)
	if err != nil || old.Status != agentdrafts.Replaced || old.ReplacedBy != won || old.ClaimHash != "" {
		t.Fatalf("the replaced draft: %+v %v", old, err)
	}
	nw, err := s.Get(ctx, tenantID, won)
	if err != nil || nw.ClaimHash != hash || nw.Replaces == nil || nw.Replaces.Draft != coach.ID || nw.Replaces.Version != coach.Version {
		t.Fatalf("the replacement: %+v %v", nw, err)
	}
	// Replaced already: a later replace is refused.
	if err := s.Create(ctx, built("late", tenantID, "refunds", coach.Version)); !errors.Is(err, agentdrafts.ErrState) {
		t.Errorf("a replace after: %v", err)
	}
	// Not confirmed yet: no claim. Confirmed: the claim on the waiting draft's id takes the replacement's key, once.
	if _, err := s.Claim(ctx, coach.ID, agentdrafts.HashClaim(secret), now); !errors.Is(err, agentdrafts.ErrState) {
		t.Errorf("a claim before the replacement is confirmed: %v", err)
	}
	if _, err := s.Confirm(ctx, tenantID, won, nw.Version, "owner", "admin", nil, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Finish(ctx, tenantID, won); err != nil {
		t.Fatal(err)
	}
	claimed, err := s.Claim(ctx, coach.ID, agentdrafts.HashClaim(secret), now)
	if err != nil || claimed.ID != won || claimed.Status != agentdrafts.Claimed {
		t.Fatalf("the claim on the waiting draft's id: %+v %v", claimed, err)
	}
	if _, err := s.Claim(ctx, coach.ID, agentdrafts.HashClaim(secret), now); !errors.Is(err, agentdrafts.ErrState) {
		t.Errorf("a second claim: %v", err)
	}
	// A draft no longer waiting can't be replaced: one confirmed, one discarded.
	for _, st := range []string{"confirmed", "discarded"} {
		d := draft("was-"+st, tenantID, "other-"+st)
		if err := s.Create(ctx, d); err != nil {
			t.Fatal(err)
		}
		if st == "confirmed" {
			if _, err = s.Confirm(ctx, tenantID, d.ID, d.Version, "owner", "admin", nil, now); err == nil {
				_, err = s.Finish(ctx, tenantID, d.ID)
			}
		} else {
			_, err = s.Discard(ctx, tenantID, d.ID, "ana", now)
		}
		if err != nil {
			t.Fatal(err)
		}
		r := draft("replacing-"+st, tenantID, "other-"+st)
		r.Replaces = &agentdrafts.Replacement{Draft: d.ID, Version: d.Version}
		if err := s.Create(ctx, r); !errors.Is(err, agentdrafts.ErrState) {
			t.Errorf("replacing a %s draft: %v", st, err)
		}
	}
}

func TestMemoryReplaces(t *testing.T) {
	checkReplaces(t, agentdrafts.NewMemoryStore(), "t1", "t2", "drf_m_")
}

func TestPostgresReplaces(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip(testdb.EnvVar + " not set")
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
	if err := agentdrafts.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"pg-replaces", "pg-replaces-2"} {
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_meta.agent_drafts WHERE tenant_id = $1`, id)
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, status) VALUES ($1, $1, 'active') ON CONFLICT (id) DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
	}
	checkReplaces(t, agentdrafts.NewPostgresStore(pool), "pg-replaces", "pg-replaces-2", "drf_pg_")
}
