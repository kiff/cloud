package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/domainwords"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/templates"
	"github.com/kiff/cloud/api/internal/words"
)

// invoicesInEuros is the invoices template with its amounts in euros, as
// Coach writes the account's unit and scale into the draft it saves.
func invoicesInEuros(t *testing.T) []byte {
	t.Helper()
	tmpl, err := templates.Get("invoices")
	if err != nil {
		t.Fatal(err)
	}
	y := strings.Replace(string(tmpl.YAML), "      - name: amount_cents\n        type: int\n", "      - name: amount_cents\n        type: int\n        unit: EUR\n        scale: 2\n", 1)
	if y == string(tmpl.YAML) {
		t.Fatal("the invoices template's amount moved; update the fixture")
	}
	return []byte(y)
}

type draftRead struct {
	Digest     string   `json:"digest"`
	Lines      []string `json:"lines"`
	LinesError string   `json:"lines_error"`
}

// readDraft serves GET /v1/me/domain/draft for tenant-A in lang.
func readDraft(t *testing.T, src domain.Source, drafts domain.DraftSource, lang string) draftRead {
	t.Helper()
	h := handlers.NewDraftHandler(src, drafts, executors.DefaultRegistry(), &fakeResetter{}, nil)
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodGet, "/v1/me/domain/draft", nil)
	if lang != "" {
		req.Header.Set("Accept-Language", lang)
	}
	rec := httptest.NewRecorder()
	withFakeIdentity(mux, auth.Identity{Tenant: "tenant-A", Subject: "subj", Roles: []string{"tenant_owner"}}).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET draft = %d: %s", rec.Code, rec.Body)
	}
	var out draftRead
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// Invariant: the draft read serves the lines a person reads before signing, from the stored bytes, who saved them and whether a domain is active, in the person's language
// Category: consent
// Attack: the person signs Coach's or an app's rules read as their own, isn't told signing replaces the rules in use, or reads lines in a language or of bytes other than the ones the digest names
// Refused: lines equal domainwords.Lines of the stored draft with the row's author and the active domain's presence, in the Accept-Language KIFF has
func TestTheDraftReadServesTheLinesToSign(t *testing.T) {
	t.Parallel()
	y := invoicesInEuros(t)
	parsed, err := domain.ParseAndBuild(y, executors.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		by     string
		active bool
		header string
		lang   words.Lang
	}{
		"the person's, nothing active":    {domain.PreparedByPerson, false, "", words.EN},
		"Coach's, replacing the active":   {domain.PreparedByCoach, true, "", words.EN},
		"an app's, in French":             {domain.PreparedByObserved, false, "fr-FR,fr;q=0.9,en;q=0.5", words.FR},
		"Coach's, in Japanese, replacing": {domain.PreparedByCoach, true, "ja", words.Lang("ja")},
	} {
		src := domain.NewMemorySource()
		if c.active {
			// The domain the draft names is in force: signing replaces it.
			if err := src.Save(context.Background(), "tenant-A", y); err != nil {
				t.Fatal(err)
			}
		}
		drafts := domain.NewMemoryDraftSource()
		if err := drafts.Save(context.Background(), "tenant-A", y, c.by); err != nil {
			t.Fatal(err)
		}
		got := readDraft(t, src, drafts, c.header)
		want, err := domainwords.Lines(parsed.Spec, c.lang, domainwords.Context{PreparedBy: domainwords.PreparedBy(c.by), Replaces: c.active})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.Equal(got.Lines, want) || got.LinesError != "" {
			t.Errorf("%s:\n got %q (%q)\nwant %q", name, got.Lines, got.LinesError, want)
		}
		if got.Digest != domain.DraftDigest(y) {
			t.Errorf("%s: digest %q isn't the stored bytes'", name, got.Digest)
		}
	}
}

// failingSource reads no active domain: the store is down.
type failingSource struct{ *domain.MemorySource }

func (failingSource) Load(context.Context, string) (domain.TenantDomain, error) {
	return domain.TenantDomain{}, errors.New("store down")
}

func (failingSource) LoadByDomain(context.Context, string, string) (domain.TenantDomain, error) {
	return domain.TenantDomain{}, errors.New("store down")
}

// Invariant: a draft KIFF can't word truly is served with no lines and why, never partial lines or English
// Category: consent
// Attack: a draft whose amount has no unit, that doesn't parse, or whose replacing of an active domain KIFF can't read is shown with guessed lines and signed
// Refused: lines are absent and lines_error is unworded, invalid or unknown
func TestADraftKIFFCantWordIsServedWithoutLines(t *testing.T) {
	t.Parallel()
	tmpl, err := templates.Get("invoices")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		src  domain.Source
		yaml []byte
		want string
	}{
		"an amount with no unit":     {domain.NewMemorySource(), tmpl.YAML, "unworded"},
		"a draft that doesn't parse": {domain.NewMemorySource(), []byte("domain: [half"), "invalid"},
		"the active domain unread":   {failingSource{domain.NewMemorySource()}, invoicesInEuros(t), "unknown"},
	} {
		drafts := domain.NewMemoryDraftSource()
		if err := drafts.Save(context.Background(), "tenant-A", c.yaml, domain.PreparedByCoach); err != nil {
			t.Fatal(err)
		}
		got := readDraft(t, c.src, drafts, "")
		if len(got.Lines) != 0 || got.LinesError != c.want {
			t.Errorf("%s: lines %q, lines_error %q, want none and %q", name, got.Lines, got.LinesError, c.want)
		}
	}
}

// unreadDrafts saves a draft but can't read it back: the store dropped the
// read, or another save raced in between.
type unreadDrafts struct{ *domain.MemoryDraftSource }

func (unreadDrafts) Load(context.Context, string) (domain.TenantDraft, error) {
	return domain.TenantDraft{}, errors.New("read dropped")
}

// Invariant: a save's answer words the bytes it saved as the saver's, never as whoever a second read finds
// Category: consent
// Attack: the save's answer words the draft from a second read, so a failed read gives no lines, or a save racing in between words the person's bytes as Coach's
// Refused: PUT's lines are domainwords.Lines of the saved bytes with the saver's own author, whatever a read after the save returns
func TestASaveWordsItsOwnBytesAsItsSaver(t *testing.T) {
	t.Parallel()
	y := invoicesInEuros(t)
	parsed, err := domain.ParseAndBuild(y, executors.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	h := handlers.NewDraftHandler(domain.NewMemorySource(), unreadDrafts{domain.NewMemoryDraftSource()}, executors.DefaultRegistry(), &fakeResetter{}, nil)
	mux := http.NewServeMux()
	h.Register(mux)
	rec := httptest.NewRecorder()
	withFakeIdentity(mux, auth.Identity{Tenant: "tenant-A", Subject: "subj", Roles: []string{"tenant_owner"}}).ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft", strings.NewReader(string(y))))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d: %s", rec.Code, rec.Body)
	}
	var got draftRead
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want, err := domainwords.Lines(parsed.Spec, words.EN, domainwords.Context{PreparedBy: domainwords.PreparedByPerson})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Lines, want) || got.LinesError != "" {
		t.Errorf("PUT's lines:\n got %q (%q)\nwant %q", got.Lines, got.LinesError, want)
	}
}

// Invariant: a draft's lines say signing replaces the rules in use only when the domain the draft names is in force, the one activate writes
// Category: consent
// Attack: a tenant whose default is another domain (gateway) reads that signing replaces it, while activate adds the draft beside it; or the draft's own domain, made beside the default, is replaced without the line
// Refused: with only another domain in force the lines draw no replace line; with the draft's own domain in force, default or not, they do
func TestTheReplaceLineFollowsTheDraftsOwnDomain(t *testing.T) {
	t.Parallel()
	y := invoicesInEuros(t)
	parsed, err := domain.ParseAndBuild(y, executors.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		make     func(*domain.MemorySource) error
		replaces bool
	}{
		"another domain as the default":     {func(s *domain.MemorySource) error { return s.Save(context.Background(), "tenant-A", []byte(validYAML)) }, false},
		"the draft's domain as the default": {func(s *domain.MemorySource) error { return s.Save(context.Background(), "tenant-A", y) }, true},
		"the draft's domain beside another": {func(s *domain.MemorySource) error {
			if err := s.Save(context.Background(), "tenant-A", []byte(validYAML)); err != nil {
				return err
			}
			return s.Create(context.Background(), "tenant-A", y)
		}, true},
	} {
		src := domain.NewMemorySource()
		if err := c.make(src); err != nil {
			t.Fatal(err)
		}
		drafts := domain.NewMemoryDraftSource()
		if err := drafts.Save(context.Background(), "tenant-A", y, domain.PreparedByCoach); err != nil {
			t.Fatal(err)
		}
		got := readDraft(t, src, drafts, "")
		want, err := domainwords.Lines(parsed.Spec, words.EN, domainwords.Context{PreparedBy: domainwords.PreparedByCoach, Replaces: c.replaces})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Lines, want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got.Lines, want)
		}
	}
}
