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

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/templates"
)

func putBuilt(t *testing.T, mux *http.ServeMux, body string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft/built", strings.NewReader(body)))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// A booking job, as build-a-domain's walk answers it: the thing, its states
// in order, the actions with the states each is allowed from and the one it
// leads to, the action that asks the person first, and the person's names.
const bookingWalk = `{
  "thing": "Booking",
  "states": ["REQUESTED", "CONFIRMED", "CANCELLED"],
  "actions": [
    {"name": "CONFIRM_BOOKING", "from": ["REQUESTED"], "to": "CONFIRMED"},
    {"name": "SEND_REMINDER", "from": ["CONFIRMED"]},
    {"name": "CANCEL_BOOKING", "from": ["REQUESTED", "CONFIRMED"], "to": "CANCELLED"}
  ],
  "asks": ["CANCEL_BOOKING"],
  "names": {"en": {
    "template": "Bookings", "lead": "A booking goes", "the": "the booking",
    "states": {"": "new", "REQUESTED": "requested", "CONFIRMED": "confirmed", "CANCELLED": "cancelled"},
    "actions": {"CONFIRM_BOOKING": "confirm a booking", "SEND_REMINDER": "send a reminder", "CANCEL_BOOKING": "cancel a booking"},
    "roles": {"agent": "the taf", "person": "you"}
  }}
}`

// Invariant: KIFF writes a built domain from the walk's answers alone, with its own grammar: the draft it saves parses,
// carries the person's names, is prepared by Coach, asks the person first for exactly the actions the walk named, and is
// read back as the draft route answers it (lines, digest)
// Category: authority
// Attack: Coach's key writes rules of its own through the walk (an approval dropped, a state or an action added)
// Refused: the saved draft is exactly the walk: its states in order, its actions from their states, approval required only on
// the asked ones, nothing else
func TestABuiltDomainIsWrittenByKIFFFromTheWalkAlone(t *testing.T) {
	drafts := domain.NewMemoryDraftSource()
	code, out := putBuilt(t, draftAs(drafts, coachKey), bookingWalk)
	if code != http.StatusOK {
		t.Fatalf("built draft: %d %v", code, out)
	}
	if out["prepared_by"] != domain.PreparedByCoach || out["digest"] == "" {
		t.Fatalf("prepared_by %v, digest %v", out["prepared_by"], out["digest"])
	}
	if issues, ok := out["issues"]; ok {
		t.Fatalf("KIFF's own YAML has issues: %v\n%s", issues, out["yaml"])
	}
	td, err := drafts.Load(t.Context(), "tenant-A")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := domain.ParseAndBuild(td.YAML, executors.DefaultRegistry())
	if err != nil {
		t.Fatalf("the saved draft doesn't parse: %v\n%s", err, td.YAML)
	}
	spec := parsed.Spec
	if spec.Domain != "booking" || spec.Entity != "Booking" {
		t.Errorf("domain %q entity %q", spec.Domain, spec.Entity)
	}
	if strings.Join(spec.States, ",") != "REQUESTED,CONFIRMED,CANCELLED" {
		t.Errorf("states %v", spec.States)
	}
	asks := map[string]string{}
	for _, a := range spec.Actions {
		asks[a.Name] = a.Approval
	}
	if len(asks) != 3 || asks["CANCEL_BOOKING"] != "required" || asks["CONFIRM_BOOKING"] != "never" || asks["SEND_REMINDER"] != "never" {
		t.Errorf("approvals %v", asks)
	}
	// The permissions, exactly: the agent proposes every action and never
	// approves (it would approve its own asks); the person approves the asked
	// ones; an asked action requires the reviewer's permission, an unasked one
	// only its own.
	approve := "booking" + domain.ReviewerPermissionSuffix
	if roles := spec.Permissions.Roles; slices.Contains(roles["agent"], approve) || !slices.Contains(roles["person"], approve) {
		t.Errorf("roles %v: the agent must never hold %s, the person must", roles, approve)
	}
	for _, a := range spec.Actions {
		want := []string{"booking." + strings.ToLower(a.Name)}
		if a.Name == "CANCEL_BOOKING" {
			want = append(want, approve)
		}
		if !slices.Equal(a.RequiredPermissions, want) {
			t.Errorf("%s requires %v, want %v", a.Name, a.RequiredPermissions, want)
		}
	}
	if spec.Names["en"].The != "the booking" {
		t.Errorf("names %+v", spec.Names)
	}
	if lines, _ := out["lines"].([]any); len(lines) == 0 {
		t.Errorf("no lines served: %v", out["lines_error"])
	}
}

// Invariant: the built draft's reach on Coach's key is a fixed shape: the walk's answers as JSON, nothing more
// Category: authority
// Attack: Coach's key sends YAML of its own, or a field the walk doesn't have (a money bound, an executor, a slug, a role's
// permissions), or names a state no action can reach from
// Refused: 400 for a YAML body, an unknown field (a limit among them), an action from or to a state the walk doesn't have, an
// ask that names no action, a thing with no letters; nothing is saved
func TestABuiltDraftTakesTheWalksAnswersAndNothingElse(t *testing.T) {
	yaml := "domain: booking\nentity: Booking\n"
	withField := func(field string) string { return strings.Replace(bookingWalk, `"thing"`, field+`, "thing"`, 1) }
	for name, body := range map[string]string{
		"yaml":              yaml,
		"a limit":           withField(`"limit": 5000`),
		"a slug":            withField(`"slug": "card-refund"`),
		"an executor":       strings.Replace(bookingWalk, `"to": "CONFIRMED"}`, `"to": "CONFIRMED", "executor": "cloud.proxy"}`, 1),
		"a name's field":    strings.Replace(bookingWalk, `"the": "the booking",`, `"the": "the booking", "limit": "5",`, 1),
		"an unknown state":  strings.Replace(bookingWalk, `"from": ["CONFIRMED"]}`, `"from": ["PAID"]}`, 1),
		"an unknown target": strings.Replace(bookingWalk, `"to": "CONFIRMED"}`, `"to": "PAID"}`, 1),
		"an unknown ask":    strings.Replace(bookingWalk, `"asks": ["CANCEL_BOOKING"]`, `"asks": ["REFUND"]`, 1),
		"no letters":        strings.Replace(bookingWalk, `"thing": "Booking"`, `"thing": "!!"`, 1),
		"no states":         strings.Replace(bookingWalk, `"states": ["REQUESTED", "CONFIRMED", "CANCELLED"]`, `"states": []`, 1),
		"a lower state":     strings.Replace(bookingWalk, `"CANCELLED"]`, `"cancelled"]`, 1),
		"two bodies":        bookingWalk + bookingWalk,
	} {
		drafts := domain.NewMemoryDraftSource()
		if code, out := putBuilt(t, draftAs(drafts, coachKey), body); code != http.StatusBadRequest {
			t.Errorf("%s: %d %v, want 400", name, code, out)
		}
		if _, err := drafts.Load(t.Context(), "tenant-A"); err == nil {
			t.Errorf("%s: a draft was saved", name)
		}
	}
}

// Invariant: KIFF picks a built domain's slug from its thing, and never one of the catalogue's: a standard slug is read by
// KIFF's reviewed names, so a built draft that took one would read as "prepared from KIFF's rules"
// Category: authority
// Attack: a walk whose thing is a catalogue slug ("Invoices", "Card refund") to borrow the reviewed reading
// Refused: every catalogue slug, as a thing, saves a draft whose domain is not that slug
func TestABuiltDomainNeverTakesACatalogueSlug(t *testing.T) {
	for _, tmpl := range templates.List() {
		drafts := domain.NewMemoryDraftSource()
		body := strings.Replace(bookingWalk, `"thing": "Booking"`, `"thing": "`+strings.ReplaceAll(tmpl.Slug, "-", " ")+`"`, 1)
		code, out := putBuilt(t, draftAs(drafts, coachKey), body)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", tmpl.Slug, code, out)
		}
		td, _ := drafts.Load(t.Context(), "tenant-A")
		parsed, err := domain.ParseAndBuild(td.YAML, executors.DefaultRegistry())
		if err != nil || parsed.Spec.Domain == tmpl.Slug {
			t.Errorf("%s: domain %q (%v)", tmpl.Slug, parsed.Spec.Domain, err)
		}
	}
}

// Invariant: a built draft from Coach's key never replaces a draft the person prepared, as no draft from the key does
// Category: authority
// Attack: Coach's key overwrites the person's own open draft with a built one
// Refused: 409 persons_draft, and the person's draft is kept
func TestABuiltDraftNeverReplacesThePersonsDraft(t *testing.T) {
	drafts := domain.NewMemoryDraftSource()
	if code, out := putDraft(t, draftAs(drafts, theOwner), "", validYAML); code != http.StatusOK {
		t.Fatalf("the person's draft: %d %v", code, out)
	}
	if code, out := putBuilt(t, draftAs(drafts, coachKey), bookingWalk); code != http.StatusConflict || out["error"] != "persons_draft" {
		t.Fatalf("built over the person's draft: %d %v, want 409 persons_draft", code, out)
	}
	td, _ := drafts.Load(t.Context(), "tenant-A")
	if string(td.YAML) != validYAML {
		t.Error("the person's draft was replaced")
	}
}

// Invariant: a built domain's thing is in the person's language: accents fold into its slug, and a thing with no Latin
// letters gets KIFF's own slug, so a walk in any language saves a draft that parses
// Category: authority
// Attack: none; a person whose job is named in Japanese, Arabic or Cyrillic can't build a domain
// Refused: nothing; "Réservation" is reservation, and 予約, حجز and Заказ each save a parsing draft with a built- slug
func TestABuiltDomainsThingIsInThePersonsLanguage(t *testing.T) {
	for thing, want := range map[string]string{"Réservation": "reservation", "予約": "built-", "حجز": "built-", "Заказ": "built-", "予約 2": "built-"} {
		drafts := domain.NewMemoryDraftSource()
		body := strings.Replace(bookingWalk, `"thing": "Booking"`, `"thing": "`+thing+`"`, 1)
		if code, out := putBuilt(t, draftAs(drafts, coachKey), body); code != http.StatusOK {
			t.Fatalf("%s: %d %v", thing, code, out)
		}
		td, _ := drafts.Load(t.Context(), "tenant-A")
		parsed, err := domain.ParseAndBuild(td.YAML, executors.DefaultRegistry())
		if err != nil || !strings.HasPrefix(parsed.Spec.Domain, want) {
			t.Errorf("%s: domain %q, want %s… (%v)", thing, parsed.Spec.Domain, want, err)
		}
	}
}

// Invariant: a built domain never lands on a domain it would overwrite: a domain's id is its slug, so a thing slugged as
// gateway (Coach's Cards' contract), the default's id, or a domain the account has in force gets a slug of its own
// Category: authority
// Attack: a walk whose thing is "Gateway", or the name of a domain in force, so that signing the built draft overwrites
// the gateway's contract or silently revises the domain in force
// Refused: the built draft's domain is never gateway, default or an id in force; it takes -own (then -own-2)
func TestABuiltDomainNeverLandsOnADomainItWouldOverwrite(t *testing.T) {
	src := domain.NewMemorySource()
	if err := src.Save(t.Context(), "tenant-A", []byte(strings.Replace(validYAML, "domain: test-domain", "domain: booking", 1))); err != nil {
		t.Fatal(err)
	}
	inForce, _ := src.List(t.Context(), "tenant-A")
	ids := []string{}
	for _, d := range inForce {
		ids = append(ids, d.DomainID)
	}
	h := handlers.NewDraftHandler(src, domain.NewMemoryDraftSource(), executors.DefaultRegistry(), &fakeResetter{}, nil)
	mux := http.NewServeMux()
	h.Register(mux)
	coach := withFakeIdentity(mux, coachKey)
	for thing, avoid := range map[string]string{"Gateway": "gateway", "Default": domain.DefaultDomainID, "Booking": "booking"} {
		rec := httptest.NewRecorder()
		coach.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft/built",
			strings.NewReader(strings.Replace(bookingWalk, `"thing": "Booking"`, `"thing": "`+thing+`"`, 1))))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", thing, rec.Code, rec.Body.String())
		}
		var out struct {
			YAML string `json:"yaml"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		parsed, err := domain.ParseAndBuild([]byte(out.YAML), executors.DefaultRegistry())
		if err != nil {
			t.Fatalf("%s: %v", thing, err)
		}
		if d := parsed.Spec.Domain; d == avoid || slices.Contains(ids, d) || !strings.HasPrefix(d, avoid+"-own") {
			t.Errorf("%s: domain %q, want %s-own… and none of %v", thing, d, avoid, ids)
		}
	}
}

// unreadSource is a source whose list of the account's domains can't be read.
type unreadSource struct{ *domain.MemorySource }

func (unreadSource) List(context.Context, string) ([]domain.TenantDomain, error) {
	return nil, errors.New("the domains table is unreachable")
}

// Invariant: a built domain's slug is picked only against the account's domains as read: when they can't be read, no
// draft is saved
// Category: authority
// Attack: a failed read leaves no domain in force to avoid, so the built slug lands on one, which activation would rewrite
// Refused: 503, and the account has no draft
func TestABuiltDomainIsNotSavedWhenTheDomainsInForceCantBeRead(t *testing.T) {
	drafts := domain.NewMemoryDraftSource()
	h := handlers.NewDraftHandler(unreadSource{domain.NewMemorySource()}, drafts, executors.DefaultRegistry(), &fakeResetter{}, nil)
	mux := http.NewServeMux()
	h.Register(mux)
	rec := httptest.NewRecorder()
	withFakeIdentity(mux, coachKey).ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/me/domain/draft/built", strings.NewReader(bookingWalk)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("built with the domains unread: %d %s, want 503", rec.Code, rec.Body.String())
	}
	if td, err := drafts.Load(t.Context(), "tenant-A"); err == nil && len(td.YAML) > 0 {
		t.Fatalf("a draft was saved with the domains unread: %s", td.YAML)
	}
}

// Invariant: a built domain is saved only when KIFF can word it, in each language its names are given in: the person's
// draft never reads "unworded"
// Category: words
// Attack: a walk whose names miss a state or an action, or say a name in markup, saved and shown as a draft no one can read
// Refused: 400 built_walk_invalid naming the language, and no draft
func TestABuiltDomainIsSavedOnlyWhenKIFFCanWordIt(t *testing.T) {
	for name, body := range map[string]string{
		"a state with no name":       strings.Replace(bookingWalk, `"CANCELLED": "cancelled"`, `"CANCELLED": ""`, 1),
		"an action with no name":     strings.Replace(bookingWalk, `, "SEND_REMINDER": "send a reminder"`, ``, 1),
		"no entity":                  strings.Replace(bookingWalk, `"the": "the booking"`, `"the": ""`, 1),
		"a language KIFF can't word": strings.Replace(bookingWalk, `"names": {"en": {`, `"names": {"xx": {`, 1),
	} {
		drafts := domain.NewMemoryDraftSource()
		code, out := putBuilt(t, draftAs(drafts, coachKey), body)
		if code != http.StatusBadRequest || out["error"] != "built_walk_invalid" {
			t.Errorf("%s: %d %v, want 400 built_walk_invalid", name, code, out)
		}
		if _, err := drafts.Load(t.Context(), "tenant-A"); err == nil {
			t.Errorf("%s: a draft was saved", name)
		}
	}
	drafts := domain.NewMemoryDraftSource()
	if code, out := putBuilt(t, draftAs(drafts, coachKey), bookingWalk); code != http.StatusOK || out["lines_error"] != nil {
		t.Fatalf("the walk as asked: %d %v", code, out)
	}
}
