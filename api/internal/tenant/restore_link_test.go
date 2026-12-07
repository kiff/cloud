package tenant_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/tenant"
)

type linkStore interface {
	tenant.Store
	tenant.LinkRestorer
}

// A restore link's token names its account and carries 256 random bits;
// KIFF keeps only its hash, and reads back only a token shaped as made.
func TestRestoreLinkToken(t *testing.T) {
	id := tenant.NewID()
	a, ha, err := tenant.NewRestoreLink(id)
	if err != nil {
		t.Fatal(err)
	}
	b, hb, _ := tenant.NewRestoreLink(id)
	if a == b || ha == hb || strings.Contains(ha, a) || len(ha) != 64 {
		t.Fatalf("tokens %q %q, hashes %q %q", a, b, ha, hb)
	}
	if got, ok := tenant.ParseRestoreLink(a); !ok || got != id {
		t.Fatalf("parse %q: %q %v", a, got, ok)
	}
	for _, bad := range []string{"", id, id + ".", "." + strings.SplitN(a, ".", 2)[1], id + ".c2hvcnQ", id + "." + strings.Repeat("A", 44) + "!", "a/b." + strings.SplitN(a, ".", 2)[1]} {
		if _, ok := tenant.ParseRestoreLink(bad); ok {
			t.Errorf("read %q as a token", bad)
		}
	}
	if _, _, err := tenant.NewRestoreLink(""); err == nil {
		t.Error("a link for no account")
	}
	// An id with a dot would make a token that reads back as another
	// account: fails when NewRestoreLink stops refusing one.
	if _, _, err := tenant.NewRestoreLink("a.b"); err == nil {
		t.Error("a link for an id with a dot")
	}
	// An account id in a token is at most 64 bytes: fails when ParseRestoreLink
	// stops capping its length.
	secret := strings.SplitN(a, ".", 2)[1]
	if _, ok := tenant.ParseRestoreLink(strings.Repeat("a", 64) + "." + secret); !ok {
		t.Error("refused a 64-byte account id")
	}
	if _, ok := tenant.ParseRestoreLink(strings.Repeat("a", 65) + "." + secret); ok {
		t.Error("read a 65-byte account id")
	}
}

// RestoreByLink against each store: it restores once, only with the
// account's own hash, only a dashboard deletion inside its window and not
// being erased, and takes the hash away as it restores.
func TestRestoreByLink(t *testing.T) {
	t.Run("memory", func(t *testing.T) { testRestoreByLink(t, tenant.NewMemoryStore()) })
	t.Run("postgres", func(t *testing.T) {
		pool := requirePostgres(t)
		truncateTenants(t, pool)
		defer truncateTenants(t, pool)
		testRestoreByLink(t, tenant.NewPostgresStore(pool))
	})
}

func testRestoreByLink(t *testing.T, s linkStore) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	n := 0
	deletedWith := func(via string, meta map[string]any) (string, string) {
		t.Helper()
		n++
		tt := sampleTenant("restore-link-" + string(rune('a'+n)))
		tt.Status = tenant.StatusActive
		if err := s.Create(ctx, tt); err != nil {
			t.Fatal(err)
		}
		token, hash, err := tenant.NewRestoreLink(tt.ID)
		if err != nil {
			t.Fatal(err)
		}
		set := map[string]any{tenant.MetadataKeyRestoreLink: hash, tenant.MetadataKeyDeletedVia: via,
			tenant.MetadataKeyGraceWindowEnds: now.Add(24 * time.Hour).Format(time.RFC3339)}
		for k, v := range meta {
			set[k] = v
		}
		for k, v := range set {
			if err := s.SetMetadata(ctx, tt.ID, k, v); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.SetStatus(ctx, tt.ID, tenant.StatusDeletedPending, nil); err != nil {
			t.Fatal(err)
		}
		return tt.ID, token
	}
	refused := func(name, id, token string) {
		t.Helper()
		if err := s.RestoreByLink(ctx, id, tenant.RestoreLinkHash(token), now); !errors.Is(err, tenant.ErrRestoreRefused) {
			t.Errorf("%s: %v, want refused", name, err)
		}
		if got, _ := s.Get(ctx, id); got.ID != "" && got.Status != tenant.StatusDeletedPending {
			t.Errorf("%s: changed the status to %s", name, got.Status)
		}
	}

	id, token := deletedWith(tenant.DeletedViaWeb, nil)
	_, other := deletedWith(tenant.DeletedViaWeb, nil)
	refused("another account's link", id, other)
	refused("no hash", id, "")
	if err := s.RestoreByLink(ctx, id, tenant.RestoreLinkHash(token), now); err != nil {
		t.Fatalf("restore: %v", err)
	}
	got, _ := s.Get(ctx, id)
	if got.Status != tenant.StatusActive {
		t.Fatalf("status %s", got.Status)
	}
	if _, ok := got.Metadata[tenant.MetadataKeyRestoreLink]; ok {
		t.Fatal("the hash outlived the restore")
	}
	if got.Metadata[tenant.MetadataKeyDeletedVia] != tenant.DeletedViaWeb {
		t.Fatal("the restore lost the rest of the metadata")
	}
	if err := s.RestoreByLink(ctx, id, tenant.RestoreLinkHash(token), now); !errors.Is(err, tenant.ErrRestoreRefused) {
		t.Fatalf("a second use: %v", err)
	}

	id, token = deletedWith(tenant.DeletedViaWeb, map[string]any{tenant.MetadataKeyGraceWindowEnds: now.Format(time.RFC3339)})
	refused("at the window's end", id, token)
	id, token = deletedWith(tenant.DeletedViaWeb, map[string]any{tenant.MetadataKeyErasingAt: now.Format(time.RFC3339)})
	refused("being erased", id, token)
	id, token = deletedWith(tenant.DeletedViaApp, nil)
	refused("from the app", id, token)
	id, token = deletedWith(tenant.DeletedViaWeb, map[string]any{tenant.MetadataKeyDeleteIntent: "tafs.delete-account.v2"})
	refused("carrying the app's intent", id, token)
	id, token = deletedWith(tenant.DeletedViaOperator, nil)
	refused("by an operator", id, token)
	refused("no such account", tenant.NewID(), token)

	// The app's intent refuses by its presence, empty or not, in both stores:
	// fails when the memory store's own intent check is dropped (AppDeletion
	// reads only a non-empty one).
	id, token = deletedWith(tenant.DeletedViaWeb, map[string]any{tenant.MetadataKeyDeleteIntent: ""})
	refused("carrying an empty intent", id, token)

	// An empty hash never matches an empty one kept: fails when Postgres's
	// hash == "" refusal, or the memory store's kept != "", is dropped.
	id, _ = deletedWith(tenant.DeletedViaWeb, map[string]any{tenant.MetadataKeyRestoreLink: ""})
	if err := s.RestoreByLink(ctx, id, "", now); !errors.Is(err, tenant.ErrRestoreRefused) {
		t.Errorf("an empty hash against an empty kept one: %v, want refused", err)
	}

	// Only a deleted_pending account: a link never lifts a suspension or
	// brings back an erased account. Fails when the status check is dropped
	// (Postgres's status = $3, the memory store's StatusDeletedPending).
	for _, st := range []tenant.Status{tenant.StatusSuspended, tenant.StatusDeleted, tenant.StatusActive} {
		id, token = deletedWith(tenant.DeletedViaWeb, nil)
		if err := s.SetStatus(ctx, id, st, nil); err != nil {
			t.Fatal(err)
		}
		if err := s.RestoreByLink(ctx, id, tenant.RestoreLinkHash(token), now); !errors.Is(err, tenant.ErrRestoreRefused) {
			t.Errorf("a %s account holding its hash: %v, want refused", st, err)
		}
		if got, _ := s.Get(ctx, id); got.Status != st {
			t.Errorf("a %s account's link made it %s", st, got.Status)
		}
	}
}
