package handlers_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/handlers"
)

// gatewayDefaultYAML is an account's default domain, gateway, as a domain
// from before multi-domain storage would be: in force, and the default.
var gatewayDefaultYAML = strings.ReplaceAll(strings.TrimSpace(validE2EYAML), "refund-flow", "gateway")

// signDomain saves y as the draft and activates it by its digest.
func signDomain(t *testing.T, mux http.Handler, y string) {
	t.Helper()
	put := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(y))
	put.Header.Set("Content-Type", "application/x-yaml")
	mux.ServeHTTP(httptest.NewRecorder(), put)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, activateReq(t, mux))
	if rec.Code != http.StatusOK {
		t.Fatalf("activate: %d %s", rec.Code, rec.Body.String())
	}
}

// inForce reads every domain in force for the tenant, by domain_id, and
// which one is the default.
func inForce(t *testing.T, src domain.Source, tenantID string) (map[string]string, string) {
	t.Helper()
	all, err := src.List(context.Background(), tenantID)
	if err != nil {
		t.Fatal(err)
	}
	out, def := map[string]string{}, ""
	for _, d := range all {
		full, err := src.LoadByDomain(context.Background(), tenantID, d.DomainID)
		if err != nil {
			t.Fatal(err)
		}
		out[d.DomainID] = string(full.YAML)
	}
	if d, err := src.Load(context.Background(), tenantID); err == nil && d.IsDefault {
		def = d.DomainID
	}
	return out, def
}

// Invariant: signing one domain never changes another domain in force; a domain signed again changes only its own row
// Category: consent
// Attack: an account whose default domain is gateway activates a refunds draft, and the row keyed gateway ends up holding the refunds YAML, so Coach's Cards read refunds where they look for gateway
// Refused: gateway stays byte for byte and the default; refund-flow is in force under its own id; signing refund-flow again updates only refund-flow; the default's own domain signed again updates the default
func checkSigningKeepsOtherDomains(t *testing.T, src domain.Source, mux http.Handler, tenantID string) {
	t.Helper()
	signDomain(t, mux, strings.TrimSpace(validE2EYAML))
	rows, def := inForce(t, src, tenantID)
	if rows["gateway"] != gatewayDefaultYAML || def != "gateway" {
		t.Fatalf("signing refund-flow changed the gateway default: default %q, rows %v", def, rows)
	}
	if !strings.Contains(rows["refund-flow"], "domain: refund-flow") {
		t.Fatalf("refund-flow isn't in force under its own id: %v", rows)
	}

	again := strings.Replace(strings.TrimSpace(validE2EYAML), "risk: high", "risk: medium", 1)
	signDomain(t, mux, again)
	rows, def = inForce(t, src, tenantID)
	if rows["gateway"] != gatewayDefaultYAML || def != "gateway" || !strings.Contains(rows["refund-flow"], "risk: medium") || len(rows) != 2 {
		t.Fatalf("refund-flow signed again: default %q, rows %v", def, rows)
	}

	gw := strings.Replace(gatewayDefaultYAML, "risk: high", "risk: low", 1)
	signDomain(t, mux, gw)
	rows, def = inForce(t, src, tenantID)
	if def != "gateway" || rows["gateway"] != gw || !strings.Contains(rows["refund-flow"], "risk: medium") || len(rows) != 2 {
		t.Fatalf("the default's own domain signed again: default %q, rows %v", def, rows)
	}
}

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
	checkSigningKeepsOtherDomains(t, domain.NewPostgresSource(pool), buildDraftMux(t, pool, tenantID), tenantID)
}

func TestDraftActivate_AnotherDomainNeverOverwritesTheDefault(t *testing.T) {
	t.Parallel()
	src := domain.NewMemorySource()
	if err := src.Save(context.Background(), "tenant-A", []byte(gatewayDefaultYAML)); err != nil {
		t.Fatal(err)
	}
	h := handlers.NewDraftHandler(src, domain.NewMemoryDraftSource(), executors.DefaultRegistry(), &fakeResetter{}, nil,
		handlers.WithDraftLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	mux := http.NewServeMux()
	h.Register(mux)
	checkSigningKeepsOtherDomains(t, src, withFakeIdentity(mux, auth.Identity{Tenant: "tenant-A", Subject: "subj", Roles: []string{"tenant_owner"}}), "tenant-A")
}

// Invariant: on an account with domains in force and none the default, signing makes the signed domain the default and changes no other row
// Category: consent
// Attack: an account whose only domain is a gateway made by create (not the default) signs refunds, and the activate errors, or writes over gateway, or leaves two rows for refund-flow
// Refused: refund-flow becomes the default under its own id and gateway stays byte for byte; signing a domain already in force without a default promotes its own row in place
func checkSigningWithNoDefault(t *testing.T, src domain.Source, mux http.Handler, tenantID string) {
	t.Helper()
	signDomain(t, mux, strings.TrimSpace(validE2EYAML))
	rows, def := inForce(t, src, tenantID)
	if def != "refund-flow" || rows["gateway"] != gatewayDefaultYAML || len(rows) != 2 {
		t.Fatalf("refund-flow signed with no default: default %q, rows %v", def, rows)
	}
}

func checkSigningPromotesItsOwnRow(t *testing.T, src domain.Source, mux http.Handler, tenantID string) {
	t.Helper()
	again := strings.Replace(gatewayDefaultYAML, "risk: high", "risk: low", 1)
	signDomain(t, mux, again)
	rows, def := inForce(t, src, tenantID)
	if def != "gateway" || rows["gateway"] != again || len(rows) != 1 {
		t.Fatalf("gateway signed again with no default: default %q, rows %v", def, rows)
	}
	d, err := src.LoadByDomain(context.Background(), tenantID, "gateway")
	if err != nil || d.Version != 2 {
		t.Fatalf("gateway's own row wasn't promoted in place: version %d, %v", d.Version, err)
	}
}

func seedGatewayNotDefault(t *testing.T, tenantID string, exec func(string, ...any) error) {
	t.Helper()
	if err := exec(`INSERT INTO cloud_meta.tenant_domains (tenant_id, domain_id, slug, yaml, version, is_default, created_at, updated_at)
		VALUES ($1, 'gateway', 'gateway', $2, 1, FALSE, NOW(), NOW())`, tenantID, []byte(gatewayDefaultYAML)); err != nil {
		t.Fatalf("seed gateway, not the default: %v", err)
	}
}

func TestDraftActivate_Postgres_NoDefaultMakesTheSignedOneTheDefault(t *testing.T) {
	pool := requireDraftPostgres(t)
	for name, check := range map[string]func(*testing.T, domain.Source, http.Handler, string){
		"another domain": checkSigningWithNoDefault,
		"its own domain": checkSigningPromotesItsOwnRow,
	} {
		resetDraftCloudMeta(t, pool)
		tenantID := "ten-e2e-nodefault"
		seedTenantRow(t, pool, tenantID)
		seedGatewayNotDefault(t, tenantID, func(q string, a ...any) error { _, err := pool.Exec(context.Background(), q, a...); return err })
		t.Run(name, func(t *testing.T) {
			check(t, domain.NewPostgresSource(pool), buildDraftMux(t, pool, tenantID), tenantID)
		})
	}
}

func TestDraftActivate_NoDefaultMakesTheSignedOneTheDefault(t *testing.T) {
	t.Parallel()
	for name, check := range map[string]func(*testing.T, domain.Source, http.Handler, string){
		"another domain": checkSigningWithNoDefault,
		"its own domain": checkSigningPromotesItsOwnRow,
	} {
		src := domain.NewMemorySource()
		if err := src.Create(context.Background(), "tenant-A", []byte(gatewayDefaultYAML)); err != nil {
			t.Fatal(err)
		}
		h := handlers.NewDraftHandler(src, domain.NewMemoryDraftSource(), executors.DefaultRegistry(), &fakeResetter{}, nil,
			handlers.WithDraftLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
		mux := http.NewServeMux()
		h.Register(mux)
		t.Run(name, func(t *testing.T) {
			check(t, src, withFakeIdentity(mux, auth.Identity{Tenant: "tenant-A", Subject: "subj", Roles: []string{"tenant_owner"}}), "tenant-A")
		})
	}
}

// Invariant: activate answers the version of the row the signed bytes went to
// Category: consent
// Attack: an account whose default is gateway signs refund-flow twice, and activate answers gateway's version, so the app shows a version the person didn't sign
// Refused: the answers are refund-flow's versions, 1 then 2, while gateway stays at 1
func TestDraftActivate_AnswersTheSignedDomainsVersion(t *testing.T) {
	t.Parallel()
	src := domain.NewMemorySource()
	if err := src.Save(context.Background(), "tenant-A", []byte(gatewayDefaultYAML)); err != nil {
		t.Fatal(err)
	}
	h := handlers.NewDraftHandler(src, domain.NewMemoryDraftSource(), executors.DefaultRegistry(), &fakeResetter{}, nil,
		handlers.WithDraftLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	inner := http.NewServeMux()
	h.Register(inner)
	mux := withFakeIdentity(inner, auth.Identity{Tenant: "tenant-A", Subject: "subj", Roles: []string{"tenant_owner"}})
	for want, y := range []string{strings.TrimSpace(validE2EYAML), strings.Replace(strings.TrimSpace(validE2EYAML), "risk: high", "risk: medium", 1)} {
		put := httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(y))
		mux.ServeHTTP(httptest.NewRecorder(), put)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, activateReq(t, mux))
		var got struct {
			Version int `json:"version"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Version != want+1 {
			t.Fatalf("signing refund-flow (%d): %d %s, want version %d", want+1, rec.Code, rec.Body.String(), want+1)
		}
	}
	if d, err := src.LoadByDomain(context.Background(), "tenant-A", "gateway"); err != nil || d.Version != 1 {
		t.Fatalf("gateway moved: %+v %v", d, err)
	}
}

// Invariant: a draft that adds a domain counts against the plan's domain cap, at save and at activate, as create does
// Category: money
// Attack: an account at its plan's domain cap adds domain after domain by signing drafts, since activate now adds a domain beside the default; or it saves one at the cap and signs it after reading lines activate then refuses
// Refused: at the cap, saving a new domain's draft is 403 code domain_limit_reached; a draft saved under the cap is refused at activate once the cap is reached; a domain already in force always goes; under the cap a new one goes
func TestDraftActivate_ANewDomainCountsAgainstThePlansCap(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		atSave, atActivate int
		draft              string
		wantSave, want     int
		wantRows           int
	}{
		"a new domain saved at the cap":       {1, 1, strings.TrimSpace(validE2EYAML), http.StatusForbidden, http.StatusNotFound, 1},
		"a new domain, the cap reached after": {2, 1, strings.TrimSpace(validE2EYAML), http.StatusOK, http.StatusForbidden, 1},
		"the domain in force at the cap":      {1, 1, strings.Replace(gatewayDefaultYAML, "risk: high", "risk: low", 1), http.StatusOK, http.StatusOK, 1},
		"a new domain under the cap":          {2, 2, strings.TrimSpace(validE2EYAML), http.StatusOK, http.StatusOK, 2},
	} {
		src := domain.NewMemorySource()
		if err := src.Save(context.Background(), "tenant-A", []byte(gatewayDefaultYAML)); err != nil {
			t.Fatal(err)
		}
		max := c.atSave
		h := handlers.NewDraftHandler(src, domain.NewMemoryDraftSource(), executors.DefaultRegistry(), &fakeResetter{}, nil,
			handlers.WithDraftLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
			handlers.WithDraftMaxDomains(func(context.Context, string) int { return max }))
		inner := http.NewServeMux()
		h.Register(inner)
		mux := withFakeIdentity(inner, auth.Identity{Tenant: "tenant-A", Subject: "subj", Roles: []string{"tenant_owner"}})
		save := httptest.NewRecorder()
		mux.ServeHTTP(save, httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(c.draft)))
		if save.Code != c.wantSave {
			t.Errorf("%s: save = %d, want %d: %s", name, save.Code, c.wantSave, save.Body)
		}
		max = c.atActivate
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, activateReq(t, mux))
		if rec.Code != c.want {
			t.Errorf("%s: activate = %d, want %d: %s", name, rec.Code, c.want, rec.Body)
		}
		for _, r := range []*httptest.ResponseRecorder{save, rec} {
			if r.Code == http.StatusForbidden && !strings.Contains(r.Body.String(), `"code":"domain_limit_reached"`) {
				t.Errorf("%s: a cap refusal without its code: %s", name, r.Body)
			}
		}
		if all, _ := src.List(context.Background(), "tenant-A"); len(all) != c.wantRows {
			t.Errorf("%s: %d domains in force, want %d", name, len(all), c.wantRows)
		}
	}
}
