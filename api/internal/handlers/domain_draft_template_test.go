package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/templates"
)

// draftAs serves the draft routes to one identity over shared stores.
func draftAs(drafts *domain.MemoryDraftSource, id auth.Identity) *http.ServeMux {
	h := handlers.NewDraftHandler(domain.NewMemorySource(), drafts, executors.DefaultRegistry(), &fakeResetter{}, nil)
	mux := http.NewServeMux()
	h.Register(mux)
	wrapped := http.NewServeMux()
	wrapped.Handle("/", withFakeIdentity(mux, id))
	return wrapped
}

var (
	coachKey = auth.Identity{Tenant: "tenant-A", Subject: "key", AgentID: auth.SetupAgentID, APIKey: true, Roles: []string{auth.RoleSetupReader}}
	theOwner = auth.Identity{Tenant: "tenant-A", Subject: "subj", Roles: []string{"tenant_owner"}}
)

func putDraft(t *testing.T, mux *http.ServeMux, query, body string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft"+query, strings.NewReader(body)))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// Invariant: Coach's setup key saves a domain draft only as one of the three standard domains, by its slug, from KIFF's
// catalogue: never YAML of its own, never another slug, never with a body or another parameter beside the slug
// Category: authority
// Attack: Coach's key saves a draft of YAML it wrote (any rules, signed later by a person who reads only KIFF's lines), or a
// catalogue template the owner didn't offer, or a standard one with its own figures in a body or a parameter
// Refused: a YAML body from the setup key is 403; a slug outside the three is 404; a body, a second parameter or the slug twice
// is 400; the draft saved is the catalogue's bytes, prepared by Coach
func TestCoachsKeySavesOnlyAStandardDomainByItsSlug(t *testing.T) {
	drafts := domain.NewMemoryDraftSource()
	coach := draftAs(drafts, coachKey)
	for _, slug := range handlers.StandardDomains {
		code, out := putDraft(t, coach, "?template="+slug, "")
		tmpl, err := templates.Get(slug)
		if err != nil {
			t.Fatal(err)
		}
		td, lerr := drafts.Load(context.Background(), "tenant-A")
		if code != http.StatusOK || lerr != nil || !bytes.Equal(td.YAML, tmpl.YAML) || out["prepared_by"] != domain.PreparedByCoach || out["digest"] != domain.DraftDigest(tmpl.YAML) {
			t.Errorf("%s: %d %v", slug, code, out)
		}
	}
	saved, _ := drafts.Load(context.Background(), "tenant-A")
	for why, c := range map[string]struct {
		query, body string
		want        int
	}{
		"YAML of its own":        {"", "domain: mine\n", http.StatusForbidden},
		"another catalogue slug": {"?template=refund-ceiling", "", http.StatusNotFound},
		"a slug no template has": {"?template=nope", "", http.StatusNotFound},
		"a slug in another case": {"?template=Invoices", "", http.StatusNotFound},
		"a body beside the slug": {"?template=invoices", "unit: USD\nscale: 3\n", http.StatusBadRequest},
		"a parameter beside it":  {"?template=invoices&scale=3", "", http.StatusBadRequest},
		"the slug twice":         {"?template=invoices&template=card-refund", "", http.StatusBadRequest},
	} {
		if code, out := putDraft(t, coach, c.query, c.body); code != c.want {
			t.Errorf("%s: %d %v, want %d", why, code, out, c.want)
		}
	}
	if td, _ := drafts.Load(context.Background(), "tenant-A"); !bytes.Equal(td.YAML, saved.YAML) {
		t.Error("a refused save changed the draft")
	}
}

// Invariant: a draft saved by its slug never replaces the person's own draft, and the person keeps both ways to save one
// Category: authority
// Attack: Coach's key saves a standard domain over a draft the person is writing, so they sign Coach's rules believing them theirs
// Refused: the save is 409 persons_draft and the person's draft stays; the person still saves YAML, or any catalogue template
func TestATemplateDraftNeverReplacesThePersonsDraft(t *testing.T) {
	drafts := domain.NewMemoryDraftSource()
	owner, coach := draftAs(drafts, theOwner), draftAs(drafts, coachKey)
	if code, out := putDraft(t, owner, "", validYAML); code != http.StatusOK {
		t.Fatalf("the person's YAML: %d %v", code, out)
	}
	if code, out := putDraft(t, coach, "?template=card-refund", ""); code != http.StatusConflict || out["error"] != "persons_draft" {
		t.Errorf("Coach over the person's draft: %d %v", code, out)
	}
	if td, _ := drafts.Load(context.Background(), "tenant-A"); !strings.Contains(string(td.YAML), "test-domain") || td.PreparedBy != domain.PreparedByPerson {
		t.Errorf("the person's draft changed: %+v", td)
	}
	if code, out := putDraft(t, owner, "?template=refund-ceiling", ""); code != http.StatusOK || out["prepared_by"] != domain.PreparedByPerson {
		t.Errorf("the person's own template draft: %d %v", code, out)
	}
}
