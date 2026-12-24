package auth_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Devices that act at once, across the pool's connections as across API processes, leave an account one connector key; one
// that was used or taken away stays the account's last; and only planque's own that nobody got goes.
func TestPostgresAnAccountHasOneFirstConnector(t *testing.T) {
	pool := requirePostgres(t)
	truncateAPIKeys(t, pool)
	ctx, store := context.Background(), auth.NewPostgresAPIKeyStore(pool)
	n := 0
	rec := func(account string) auth.APIKeyRecord {
		n++
		return auth.APIKeyRecord{ID: "conn-" + strconv.Itoa(n), Tenant: account, Subject: "alice", Label: auth.PlanqueKeyLabel, Roles: []string{auth.RoleConnector},
			KeyHash: keyHashOf("conn", n), CreatedAt: time.Now().UTC()}
	}
	live := func(account string) []auth.APIKeyRecord {
		t.Helper()
		keys, err := store.ListActive(ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		return keys
	}
	for range 10 {
		account := tenant.NewID()
		seedTenant(t, pool, account)
		var wg sync.WaitGroup
		for range 8 {
			r := rec(account)
			wg.Go(func() {
				if err := store.InsertFirstConnector(ctx, r); err != nil && !errors.Is(err, auth.ErrConnectorBefore) {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if keys := live(account); len(keys) != 1 {
			t.Fatalf("%d keys", len(keys))
		}
	}

	account := tenant.NewID()
	seedTenant(t, pool, account)
	agent := rec(account)
	agent.Label, agent.Roles, agent.AgentID = "a taf's", []string{auth.RoleGatewayAgent}, "taf"
	if err := store.Insert(ctx, agent); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertFirstConnector(ctx, agent); err == nil {
		t.Error("an agent's key went in as a connector's")
	}
	if err := store.InsertFirstConnector(ctx, rec(account)); err != nil {
		t.Fatal(err)
	}
	last := rec(account)
	if err := store.InsertFirstConnector(ctx, last); err != nil {
		t.Fatalf("after one nobody got: %v", err)
	}
	if err := store.Touch(ctx, last.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertFirstConnector(ctx, rec(account)); !errors.Is(err, auth.ErrConnectorBefore) {
		t.Errorf("beside one in use: %v", err)
	}
	if err := store.Revoke(ctx, last.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertFirstConnector(ctx, rec(account)); !errors.Is(err, auth.ErrConnectorBefore) {
		t.Errorf("after one was taken away: %v", err)
	}
	if keys := live(account); len(keys) != 1 || keys[0].ID != agent.ID {
		t.Errorf("left: %+v", keys)
	}

	// One an admin made to hand over by hand waits for them: it's nobody's to end.
	byHand := tenant.NewID()
	seedTenant(t, pool, byHand)
	hand := rec(byHand)
	hand.Label = "for my own planque"
	if err := store.Insert(ctx, hand); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertFirstConnector(ctx, rec(byHand)); !errors.Is(err, auth.ErrConnectorBefore) || len(live(byHand)) != 1 {
		t.Errorf("beside one made by hand: %v", err)
	}
}
