package auth_test

import (
	"context"
	"errors"
	"slices"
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
	insert := func(r auth.APIKeyRecord) error {
		_, err := store.InsertFirstConnector(ctx, r, r.CreatedAt.Add(-15*time.Second))
		return err
	}
	for range 10 {
		account := tenant.NewID()
		seedTenant(t, pool, account)
		var wg sync.WaitGroup
		for range 8 {
			r := rec(account)
			wg.Go(func() {
				if err := insert(r); err != nil && !errors.Is(err, auth.ErrConnectorJustMade) {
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
	if err := insert(agent); err == nil {
		t.Error("an agent's key went in as a connector's")
	}
	first := rec(account)
	if err := insert(first); err != nil {
		t.Fatal(err)
	}
	last := rec(account)
	if err := insert(last); !errors.Is(err, auth.ErrConnectorJustMade) {
		t.Fatalf("beside one on its way: %v", err)
	}
	ended, err := store.InsertFirstConnector(ctx, last, last.CreatedAt.Add(time.Second))
	if err != nil || !slices.Equal(ended, []string{first.ID}) {
		t.Fatalf("after one nobody got: %v %v", ended, err)
	}
	if k, err := store.GetByHash(ctx, first.KeyHash); !errors.Is(err, auth.ErrAPIKeyRevoked) || k.ID != first.ID || k.Label != auth.PlanqueKeyLostLabel {
		t.Errorf("the lost one's row: %+v %v", k, err)
	}
	// Lost again: the one that ended before it stands in nobody's way.
	third := rec(account)
	if ended, err = store.InsertFirstConnector(ctx, third, third.CreatedAt.Add(time.Second)); err != nil || !slices.Equal(ended, []string{last.ID}) {
		t.Fatalf("after two nobody got: %v %v", ended, err)
	}
	last = third
	if err := store.Touch(ctx, last.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := insert(rec(account)); !errors.Is(err, auth.ErrConnectorBefore) {
		t.Errorf("beside one in use: %v", err)
	}
	if err := store.Revoke(ctx, last.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := insert(rec(account)); !errors.Is(err, auth.ErrConnectorBefore) {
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
	if err := insert(rec(byHand)); !errors.Is(err, auth.ErrConnectorBefore) || len(live(byHand)) != 1 {
		t.Errorf("beside one made by hand: %v", err)
	}
}
