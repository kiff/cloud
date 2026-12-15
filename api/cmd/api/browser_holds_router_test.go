package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// A hosted browser session's hold and its check, through the real router:
// planque's connector key for the account reaches both (the route policy
// and connectorRoutes), and a person's own session, or an account key that
// isn't a connector's, gets neither. A viewer, who can't connect tools, is
// refused by the route policy before the handler: the handler's own refusal
// is the second line, and this holds the first.
// Category: authority
// Attack: hold or check an account's credits for a browser session with a person's session or an admin key, or have planque's connector key turned away at the router
// Refused: 403 connector_key_required for a person's session and an admin key; the connector key gets the handler's answer, 201 and 200
func TestBrowserHoldsTakeTheConnectorKeyAndNoPersonsSession(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip(testdb.EnvVar + " not set: the browser holds' router test needs KIFF's database")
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
	if err := meter.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug) VALUES ($1, 'connector') ON CONFLICT (id) DO NOTHING`, connectorTenant); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM cloud_meta.browser_holds WHERE tenant_id = $1`, connectorTenant); err != nil {
		t.Fatal(err)
	}
	tenants := tenant.NewMemoryStore()
	if err := tenants.Create(ctx, tenant.Tenant{ID: connectorTenant, Slug: "connector", DisplayName: "Connector", Status: tenant.StatusActive,
		Metadata: map[string]any{tenant.MetadataKeyPlan: "solo"}}); err != nil {
		t.Fatal(err)
	}
	w := connectorRouter(t, func(d *routerDeps) { d.meter, d.tenantStore = meter.NewPostgres(pool), tenants })
	// The person is the account's admin, who holds tools.connect: the
	// strongest session a person has.
	if err := w.members.Mutate(ctx, connectorTenant, func(tx membership.Tx) error {
		if err := tx.InsertMember(membership.Member{ID: "mem-person", TenantID: connectorTenant, Subject: "person-owner",
			Role: membership.RoleAdmin, Status: membership.StatusActive, CreatedAt: tx.Now(), UpdatedAt: tx.Now()}); err != nil {
			return err
		}
		return tx.InsertMember(membership.Member{ID: "mem-viewer", TenantID: connectorTenant, Subject: "person-viewer",
			Role: membership.RoleViewer, Status: membership.StatusActive, CreatedAt: tx.Now(), UpdatedAt: tx.Now()})
	}); err != nil {
		t.Fatal(err)
	}

	session := fmt.Sprintf("sess-router-%d", time.Now().UnixNano())
	routes := []struct{ path, body string }{
		{"/v1/browser/holds/check", `{"bounds":[60]}`},
		{"/v1/browser/holds", fmt.Sprintf(`{"session":%q,"bound_seconds":60}`, session)},
	}
	for _, who := range []string{"person", "account"} {
		for _, r := range routes {
			rec := w.call(t, who, http.MethodPost, r.path, "application/json", r.body)
			var out map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			if rec.Code != http.StatusForbidden || out["error"] != "connector_key_required" {
				t.Errorf("%s on %s: %d %s; want 403 connector_key_required", who, r.path, rec.Code, rec.Body.String())
			}
		}
	}
	// A viewer, who can't connect tools, is refused by the route policy
	// itself (tools.connect), before the handler is reached.
	for _, r := range routes {
		rec := w.call(t, "viewer", http.MethodPost, r.path, "application/json", r.body)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != http.StatusForbidden || out["error"] == "connector_key_required" {
			t.Errorf("a viewer on %s: %d %s; want 403 from the route policy", r.path, rec.Code, rec.Body.String())
		}
	}
	for i, want := range []int{http.StatusOK, http.StatusCreated} {
		r := routes[i]
		if rec := w.call(t, "connector", http.MethodPost, r.path, "application/json", r.body); rec.Code != want {
			t.Errorf("the connector key on %s: %d %s; want %d", r.path, rec.Code, rec.Body.String(), want)
		}
	}
}
