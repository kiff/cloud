package auth_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tenant"
)

// keyHashOf is a test key's hash: its agent and its number, apart, so
// "race-2" with key 10 and "race-21" with key 0 are two keys.
func keyHashOf(agent string, i int) [sha256.Size]byte {
	return sha256.Sum256([]byte(agent + "/" + strconv.Itoa(i)))
}

// Many InsertOnlyKey calls at once for one agent insert one key, across the pool's connections as across API
// instances; once it is revoked the agent has held a key and may be given another; another agent is not held.
func TestPostgresInsertOnlyKeyInsertsOneLiveKeyPerAgent(t *testing.T) {
	pool := requirePostgres(t)
	truncateAPIKeys(t, pool)
	tenantID := tenant.NewID()
	seedTenant(t, pool, tenantID)
	store := auth.NewPostgresAPIKeyStore(pool)
	ctx := context.Background()
	rec := func(i int, agent string) auth.APIKeyRecord {
		return auth.APIKeyRecord{ID: "key-" + agent + "-" + strconv.Itoa(i), Tenant: tenantID, Subject: "alice",
			Roles: []string{auth.RoleSetupReader}, AgentID: agent, KeyHash: keyHashOf(agent, i), CreatedAt: time.Now().UTC()}
	}
	if live, ever, err := store.AgentKeys(ctx, tenantID, auth.SetupAgentID); err != nil || live || ever {
		t.Fatalf("before any key: live %v, ever %v, %v", live, ever, err)
	}
	before := time.Now().UTC().Add(-time.Second)

	// Many rounds, each a fresh agent, so a check and an insert that were not one step would be caught between.
	const rounds, n = 40, 16
	// Every key the rounds may insert is its own: a hash two of them shared
	// would fail the insert on the hash, not on the agent's one key.
	seen := map[[sha256.Size]byte]string{}
	for round := range rounds {
		for i := range n {
			agent := "race-" + strconv.Itoa(round)
			h := keyHashOf(agent, i)
			if other, ok := seen[h]; ok {
				t.Fatalf("%s's key %d hashes as %s's", agent, i, other)
			}
			seen[h] = agent + " " + strconv.Itoa(i)
		}
	}
	first := ""
	for round := range rounds {
		agent := auth.SetupAgentID
		if round > 0 {
			agent = "race-" + strconv.Itoa(round)
		}
		errs := make([]error, n)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs[i] = store.InsertOnlyKey(ctx, rec(i, agent), time.Time{})
			}()
		}
		close(start)
		wg.Wait()
		inserted := 0
		for i, err := range errs {
			switch {
			case err == nil:
				inserted++
				if round == 0 {
					first = rec(i, agent).ID
				}
			case !errors.Is(err, auth.ErrAgentHasKey):
				t.Fatalf("round %d, insert %d: %v", round, i, err)
			}
		}
		if inserted != 1 {
			t.Fatalf("round %d: %d keys inserted for one agent at once, want 1", round, inserted)
		}
	}
	if live, ever, err := store.AgentKeys(ctx, tenantID, auth.SetupAgentID); err != nil || !live || !ever {
		t.Fatalf("after the insert: live %v, ever %v, %v", live, ever, err)
	}
	// Another agent is its own.
	if err := store.InsertOnlyKey(ctx, rec(0, "nora"), time.Time{}); err != nil {
		t.Fatalf("another agent's key: %v", err)
	}
	// Revoked: no live key, but one was held, and another may be inserted.
	if err := store.Revoke(ctx, first, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if live, ever, err := store.AgentKeys(ctx, tenantID, auth.SetupAgentID); err != nil || live || !ever {
		t.Fatalf("after the revoke: live %v, ever %v, %v", live, ever, err)
	}
	// A draft made before the revoked key: the key given since voids it.
	if err := store.InsertOnlyKey(ctx, rec(n, auth.SetupAgentID), before); !errors.Is(err, auth.ErrAgentKeySince) {
		t.Fatalf("a key for a draft made before the last key: %v", err)
	}
	// A draft made after it mints.
	if err := store.InsertOnlyKey(ctx, rec(n, auth.SetupAgentID), time.Now().UTC()); err != nil {
		t.Fatalf("a key for a draft made after the revoke: %v", err)
	}
}
