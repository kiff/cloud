package auth_test

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tenant"
)

// A taf with no app's key minted with Setup's role (its draft had no Cards, before 2 Dec) gets back exactly
// gateway_agent: the key a draft for the key's own agent names, when that agent isn't Setup's. Setup's own key, an
// OAuth grant's key no draft names, a revoked key, a key with more roles and another account's Setup are untouched, and
// running it again changes none.
func TestRepairNoAppKeysOnlyNonSetupDraftKeys(t *testing.T) {
	pool := requirePostgres(t)
	truncateAPIKeys(t, pool)
	ctx := context.Background()
	tnt := tenant.NewID()
	seedTenant(t, pool, tnt)
	store := auth.NewPostgresAPIKeyStore(pool)
	now := time.Now().UTC()
	if err := agentdrafts.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	setupRole := []string{auth.RoleSetupReader}
	for _, k := range []auth.APIKeyRecord{
		{ID: "k-setup", AgentID: "setup", Roles: setupRole},
		{ID: "k-noapp", AgentID: "notes", Roles: setupRole},
		{ID: "k-noapp-2", AgentID: "drafts", Roles: setupRole},
		{ID: "k-oauth", AgentID: "claude", Roles: setupRole},                             // no draft names it
		{ID: "k-more", AgentID: "mixed", Roles: []string{auth.RoleSetupReader, "admin"}}, // more than the role
		{ID: "k-revoked", AgentID: "old", Roles: setupRole},
	} {
		k.Tenant, k.Subject, k.Label, k.KeyHash, k.CreatedAt = tnt, "alice", "draft "+k.AgentID, sha256.Sum256([]byte(k.ID)), now
		if err := store.Insert(ctx, k); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Revoke(ctx, "k-revoked", now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, d := range []struct{ id, agent, key string }{
		{"drf_setup", "setup", "k-setup"}, {"drf_noapp", "notes", "k-noapp"}, {"drf_noapp2", "drafts", "k-noapp-2"},
		{"drf_more", "mixed", "k-more"}, {"drf_old", "old", "k-revoked"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.agent_drafts (id, tenant_id, agent_id, cards, version, status, expires_at, claim_hash, key_id)
			VALUES ($1, $2, $3, '[]'::jsonb, 'v1', 'claimed', now(), 'h', $4)`, d.id+"-"+tnt, tnt, d.agent, d.key); err != nil {
			t.Fatal(err)
		}
	}
	repaired, err := auth.RepairNoAppKeys(ctx, pool)
	if err != nil || len(repaired) != 2 {
		t.Fatalf("repair: %+v %v", repaired, err)
	}
	for id, want := range map[string]string{
		"k-setup": `["setup_reader"]`, "k-noapp": `["gateway_agent"]`, "k-noapp-2": `["gateway_agent"]`,
		"k-oauth": `["setup_reader"]`, "k-more": `["setup_reader", "admin"]`, "k-revoked": `["setup_reader"]`,
	} {
		var roles string
		if err := pool.QueryRow(ctx, `SELECT roles::text FROM cloud_meta.api_keys WHERE id = $1`, id).Scan(&roles); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if roles != want {
			t.Errorf("%s: roles %s, want %s", id, roles, want)
		}
	}
	if again, err := auth.RepairNoAppKeys(ctx, pool); err != nil || len(again) != 0 {
		t.Fatalf("again: %+v %v", again, err)
	}
}
