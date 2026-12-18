package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/templates"
)

// newTemplatesRouter returns a fresh router exposing only the templates
// handler, behind a stub auth middleware that injects a tenant owner's
// identity; real auth is exercised in cmd/api tests.
func newTemplatesRouter(t *testing.T) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	handlers.NewTemplatesHandler().Register(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := auth.Identity{Subject: "subj-1", Tenant: "ten-1", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{"tenant_owner"}}
		mux.ServeHTTP(w, r.WithContext(auth.WithIdentity(r.Context(), id)))
	})
}

func TestTemplates_List_ReturnsCatalog(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	newTemplatesRouter(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/templates", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%q)", rec.Code, rec.Body.String())
	}
	var got struct {
		Templates []templates.Template `json:"templates"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Templates) != 13 {
		t.Fatalf("templates count = %d, want 13", len(got.Templates))
	}
	for _, tmpl := range got.Templates {
		if tmpl.Slug == "" || tmpl.Name == "" || tmpl.Description == "" {
			t.Errorf("template %+v missing required field", tmpl)
		}
		if len(tmpl.SampleEvent) == 0 {
			t.Errorf("template %s missing sample_event", tmpl.Slug)
		}
	}
	// The YAML body is omitted from the wire shape (json:"-").
	if strings.Contains(rec.Body.String(), "domain:") {
		t.Errorf("YAML body leaked into list response")
	}
}

func TestTemplates_List_RequiresAuth(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	handlers.NewTemplatesHandler().Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/templates", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

// Invariant: a domain comes into force only by the person's signature on a draft; no route applies a template directly
// Category: consent
// Attack: a caller posts a template slug and a domain the person never read comes into force, replacing the one in use
// Refused: POST /v1/me/domain/template isn't served, the policy names no such route, and nothing comes into force
func TestNoRouteAppliesATemplateDirectly(t *testing.T) {
	t.Parallel()
	src := domain.NewMemorySource()
	mux := http.NewServeMux()
	handlers.NewTemplatesHandler().Register(mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/me/domain/template", strings.NewReader(`{"slug":"card-refund"}`))
	mux.ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{Tenant: "ten-1", Roles: []string{"tenant_owner"}})))
	if rec.Code == http.StatusOK || rec.Code == http.StatusCreated {
		t.Fatalf("POST /v1/me/domain/template = %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := src.Load(context.Background(), "ten-1"); err == nil {
		t.Fatal("a domain came into force")
	}
	if _, listed := auth.DefaultRules["POST /v1/me/domain/template"]; listed {
		t.Error("the policy still names POST /v1/me/domain/template")
	}
}
