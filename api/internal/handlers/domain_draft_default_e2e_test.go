package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const gatewayDefaultYAML = "domain: gateway\nentity: Call\n"

// Invariant: signing one domain never changes another domain in force
// Attack: an account whose default domain is gateway activates a refunds draft, and the row keyed gateway ends up holding the refunds YAML
func TestDraftActivate_Postgres_AnotherDomainNeverOverwritesTheDefault(t *testing.T) {
	pool := requireDraftPostgres(t)
	resetDraftCloudMeta(t, pool)
	tenantID := "ten-e2e-default"
	seedTenantRow(t, pool, tenantID)
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO cloud_meta.tenant_domains (tenant_id, domain_id, slug, yaml, version, is_default, created_at, updated_at)
		VALUES ($1, 'gateway', 'gateway', $2, 1, TRUE, NOW(), NOW())`, tenantID, []byte(gatewayDefaultYAML)); err != nil {
		t.Fatalf("seed the gateway default: %v", err)
	}

	mux := buildDraftMux(t, pool, tenantID)
	put := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(strings.TrimSpace(validE2EYAML)))
	put.Header.Set("Content-Type", "application/x-yaml")
	mux.ServeHTTP(httptest.NewRecorder(), put)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, activateReq(t, mux))
	if rec.Code != http.StatusOK {
		t.Fatalf("activate: %d %s", rec.Code, rec.Body.String())
	}

	rows := map[string]string{}
	r, err := pool.Query(context.Background(), `SELECT domain_id, yaml FROM cloud_meta.tenant_domains WHERE tenant_id = $1`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		var id string
		var y []byte
		if err := r.Scan(&id, &y); err != nil {
			t.Fatal(err)
		}
		rows[id] = string(y)
	}
	if rows["gateway"] != gatewayDefaultYAML {
		t.Errorf("the gateway domain changed when refund-flow was signed: %q", rows["gateway"])
	}
	if !strings.Contains(rows["refund-flow"], "domain: refund-flow") {
		t.Errorf("refund-flow isn't in force under its own id: %v", rows)
	}
}
