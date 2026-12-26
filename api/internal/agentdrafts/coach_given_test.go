package agentdrafts_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// Invariant: what a yes gave Coach waits to be carried out only once that yes went through, and once
// Category: authority
// Attack: a confirmation that hasn't gone through yet, or was undone, counts; an older yes comes back after a newer one was
// carried out, or one on a card made before it was, whenever it was signed; another account's counts
// Refused: each; the newest that went through is the one that waits, a job given up since included
func TestWhatAYesGaveCoachWaitsOnce(t *testing.T) {
	ctx, now, account := context.Background(), time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC), "pg-coach"
	stores := map[string]agentdrafts.Store{"memory": agentdrafts.NewMemoryStore()}
	if url := testdb.URL(t); url != "" {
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
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, status) VALUES ('pg-coach', 'pg-coach', 'active') ON CONFLICT (id) DO NOTHING`); err != nil {
			t.Fatal(err)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_meta.agent_drafts WHERE tenant_id = 'pg-coach'`)
		stores["postgres"] = agentdrafts.NewPostgresStore(pool)
	}
	for name, s := range stores {
		made := now
		confirm := func(id string, after time.Duration, coach string) {
			t.Helper()
			if err := s.Create(ctx, agentdrafts.D{ID: id, TenantID: account, AgentID: id, Label: id, Cards: []byte(`[]`), Version: id, Status: agentdrafts.Draft,
				CreatedBy: "alice", CreatedAt: made, ExpiresAt: now.Add(agentdrafts.DefaultTTL), ClaimHash: "h"}); err != nil {
				t.Fatal(name, err)
			}
			var raw json.RawMessage
			if coach != "" {
				raw = json.RawMessage(coach)
			}
			if _, err := s.Confirm(ctx, account, id, id, "alice", "admin", nil, raw, now.Add(after)); err != nil {
				t.Fatal(name, err)
			}
		}
		finish := func(id string) {
			t.Helper()
			if _, err := s.Finish(ctx, account, id); err != nil {
				t.Fatal(name, err)
			}
		}
		waits := func(account, want string) {
			t.Helper()
			d, err := s.CoachPending(ctx, account)
			if want == "" && !errors.Is(err, agentdrafts.ErrNotFound) || want != "" && (err != nil || d.ID != want || len(d.CoachGiven) == 0) {
				t.Errorf("%s: %q waits (%v), want %q", name, d.ID, err, want)
			}
		}
		waits(account, "")
		confirm("drf_c0", 0, "")
		finish("drf_c0")
		waits(account, "")
		confirm("drf_c1", time.Minute, `[{"tool":"tafs_state"}]`)
		waits(account, "")
		finish("drf_c1")
		waits(account, "drf_c1")
		waits("another", "")
		confirm("drf_c2", 2*time.Minute, `[{"tool":"taf_dial"}]`)
		finish("drf_c2")
		if _, err := s.Discard(ctx, account, "drf_c2", "alice", now.Add(3*time.Minute)); err != nil {
			t.Fatal(name, err)
		}
		waits(account, "drf_c2")
		if err := s.CoachDone(ctx, "another", "drf_c2", now); !errors.Is(err, agentdrafts.ErrNotFound) {
			t.Errorf("%s: another account's was carried out: %v", name, err)
		}
		if err := s.CoachDone(ctx, account, "drf_c2", now.Add(4*time.Minute)); err != nil {
			t.Fatal(name, err)
		}
		waits(account, "")
		since := func(at time.Time, want bool) {
			t.Helper()
			if got, err := s.CoachGivenSince(ctx, account, at); err != nil || got != want {
				t.Errorf("%s: carried out since %s: %v %v", name, at, got, err)
			}
		}
		since(now, true)
		since(now.Add(4*time.Minute), true)
		since(now.Add(5*time.Minute), false)
		// Signed while that one was being carried out, on a card made before it was: what's taken away since doesn't come back by it.
		confirm("drf_c3", 5*time.Minute, `[{"tool":"taf_dial"}]`)
		finish("drf_c3")
		waits(account, "")
		// A card made after it is a new yes.
		made = now.Add(6 * time.Minute)
		confirm("drf_c4", 7*time.Minute, `[{"tool":"taf_dial"}]`)
		finish("drf_c4")
		waits(account, "drf_c4")
	}
}
