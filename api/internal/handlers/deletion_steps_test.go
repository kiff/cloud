package handlers_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/tenant"
)

// The read-back answers only KIFF's own deletion step for that account, and
// only that account's state: never for a permit, a run grant, another
// account's step, an expired one, or no token (design: account deletion §3).
func TestDeletionStepsReadBack(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	const iss, aud = "https://api.kiff.dev", "https://cloud.tafs.kiff.dev/v1/kiff-deletion"
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	key := permit.Key{ID: "k1", Priv: priv}
	store := tenant.NewMemoryStore()
	tt := tenant.Tenant{ID: tenant.NewID(), Slug: "acme", DisplayName: "Acme", Status: tenant.StatusProvisioning}
	if err := store.Create(ctx, tt); err != nil {
		t.Fatal(err)
	}
	_ = store.SetStatus(ctx, tt.ID, tenant.StatusDeletedPending, nil)
	_ = store.SetMetadata(ctx, tt.ID, tenant.MetadataKeyDeletedVia, tenant.DeletedViaWeb)
	_ = store.SetMetadata(ctx, tt.ID, tenant.MetadataKeyGraceWindowEnds, "2027-01-04T15:00:00Z")
	mux := http.NewServeMux()
	mux.Handle("GET "+handlers.DeletionStepsPath, handlers.DeletionSteps{Tenants: store, Iss: iss, Keys: []permit.PublicKey{key.Public()}, Now: func() time.Time { return now }})
	get := func(id, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/deletion-steps/"+id, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	step, _ := key.SignDeletionStep(iss, aud, tt.ID, permit.StepHalt, now)
	rec := get(tt.ID, step)
	var got tenant.DeletionState
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got != (tenant.DeletionState{State: tenant.DeletionDeletedPending, DeletedVia: "web", WindowEnds: "2027-01-04T15:00:00Z"}) {
		t.Fatalf("its own step: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("the state may be cached")
	}
	other, _ := key.SignDeletionStep(iss, aud, "ten_other", permit.StepHalt, now)
	grant, _, _ := key.SignRunGrant(iss, tt.ID, "agt_1", "sub_1", now)
	old, _ := key.SignDeletionStep(iss, aud, tt.ID, permit.StepHalt, now.Add(-2*time.Minute))
	for name, tok := range map[string]string{"no token": "", "another account's step": other, "a run grant": grant, "an expired step": old, "garbage": "a.b.c"} {
		if rec := get(tt.ID, tok); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}
