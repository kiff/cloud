package agentdrafts_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// The names a person signed are read from the drafts they confirmed: not from one that waits, and the newest where two name
// one tool, whichever was made first.
func TestTheNamesSignedAreTheConfirmedDrafts(t *testing.T) {
	ctx, now := context.Background(), time.Date(2026, 12, 24, 5, 0, 0, 0, time.UTC)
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
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, status) VALUES ('pg-names', 'pg-names', 'active') ON CONFLICT (id) DO NOTHING`); err != nil {
			t.Fatal(err)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_meta.agent_drafts WHERE tenant_id = 'pg-names'`)
		stores["postgres"] = agentdrafts.NewPostgresStore(pool)
	}
	for name, s := range stores {
		make := func(id, agent string, confirmed time.Duration, names ...agentdrafts.ToolName) {
			d := agentdrafts.D{ID: id, TenantID: "pg-names", AgentID: agent, Label: agent, Cards: []byte(`[]`), Version: id, Status: agentdrafts.Draft,
				CreatedBy: "alice", CreatedAt: now, ExpiresAt: now.Add(agentdrafts.DefaultTTL), ClaimHash: "h", ToolNames: names}
			if err := s.Create(ctx, d); err != nil {
				t.Fatal(name, err)
			}
			if confirmed == 0 {
				return
			}
			if _, err := s.Confirm(ctx, d.TenantID, id, id, "alice", "admin", nil, nil, now.Add(confirmed)); err != nil {
				t.Fatal(name, err)
			}
			if _, err := s.Finish(ctx, d.TenantID, id); err != nil {
				t.Fatal(name, err)
			}
		}
		make("drf_n2", "rae", 2*time.Minute, agentdrafts.ToolName{Action: "list_x", Name: "List · Second"})
		make("drf_n1", "rae", time.Minute, agentdrafts.ToolName{Action: "List_X", Name: "List · First"}, agentdrafts.ToolName{Action: "add_y", Name: "Add"})
		make("drf_n3", "rae", 0, agentdrafts.ToolName{Action: "list_x", Name: "List · Not signed"})
		make("drf_n4", "other", time.Minute, agentdrafts.ToolName{Action: "list_x", Name: "Another's"})
		got, err := s.SignedNames(ctx, "pg-names")
		if err != nil || got.Of("rae", "LIST_X") != "List · Second" || got.Of("rae", "add_y") != "Add" || got.Of("other", "list_x") != "Another's" || got.Of("nobody", "list_x") != "" {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}
