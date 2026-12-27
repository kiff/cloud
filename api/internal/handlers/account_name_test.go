package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tenant"
)

type nameEmails map[string]string

func (e nameEmails) EmailForSubject(_ context.Context, subject string) (string, error) {
	if v, ok := e[subject]; ok {
		return v, nil
	}
	return "", errors.New("no such person")
}

func TestAccountNamePermissionsAndValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		id     auth.Identity
		body   string
		status int
		want   string
	}{
		{"owner", owner(), `{"name":"  Kiff Agents  "}`, 200, "Kiff Agents"},
		{"admin", auth.Identity{Tenant: "t1", Roles: []string{"admin"}}, `{"name":"Acme"}`, 200, "Acme"},
		{"viewer", auth.Identity{Tenant: "t1", MemberRole: "viewer"}, `{"name":"Acme"}`, 403, ""},
		{"runtime", runtimeKey(), `{"name":"Acme"}`, 403, ""},
		{"bound admin", auth.Identity{Tenant: "t1", AgentID: "agent", MemberRole: "admin", Roles: []string{"admin"}}, `{"name":"Acme"}`, 403, ""},
		{"empty", owner(), `{"name":"   "}`, 400, ""},
		{"too long", owner(), `{"name":"` + strings.Repeat("a", 81) + `"}`, 400, ""},
		{"two lines", owner(), `{"name":"Acme\nLtd"}`, 400, ""},
		{"extra object", owner(), `{"name":"Acme"} {}`, 400, ""},
		{"unknown field", owner(), `{"name":"Acme","slug":"acme"}`, 400, ""},
		// The body is read up to 4 KiB: a valid name with JSON whitespace around it is taken up to that size, and refused past it.
		{"just under 4 KiB", owner(), `{"name":"Acme"` + strings.Repeat(" ", 4096-len(`{"name":"Acme"}`)) + `}`, 200, "Acme"},
		{"past 4 KiB", owner(), `{"name":"Acme"` + strings.Repeat(" ", 4097-len(`{"name":"Acme"}`)) + `}`, 400, ""},
		{"unauthenticated", auth.Identity{}, `{"name":"Acme"}`, 401, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := tenant.NewMemoryStore()
			tenantID, otherID := tenant.NewID(), tenant.NewID()
			if tc.id.Tenant != "" {
				tc.id.Tenant = tenantID
			}
			for _, id := range []string{tenantID, otherID} {
				if err := store.Create(context.Background(), tenant.Tenant{ID: id, Slug: "n-" + id, DisplayName: "Before", Status: tenant.StatusActive}); err != nil {
					t.Fatal(err)
				}
			}
			mux := http.NewServeMux()
			NewMeHandler(store).Register(mux)
			r := httptest.NewRequest(http.MethodPut, "/v1/me/account-name", strings.NewReader(tc.body))
			r = r.WithContext(auth.WithIdentity(r.Context(), tc.id))
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, r)
			if rr.Code != tc.status {
				t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
			}
			a, _ := store.Get(context.Background(), tenantID)
			b, _ := store.Get(context.Background(), otherID)
			if name, _ := tenant.NameFor(b); name != "Before" {
				t.Fatalf("changed another account: %q", name)
			}
			want := tc.want
			if want == "" {
				want = "Before"
			}
			if name, _ := tenant.NameFor(a); name != want {
				t.Fatalf("name %q, want %q", name, want)
			}
		})
	}
}

// The account made at a first sign-in is named by that person's email, not
// their sign-in id, until an admin names it: for its owner, for
// anyone else on it, and once named, by its name.
func TestMeNamesTheAccountForPeople(t *testing.T) {
	ctx := context.Background()
	store := tenant.NewMemoryStore()
	subject := "user_ana"
	acct, err := tenant.EnsureForSubject(ctx, store, nopProvisioner{}, tenant.NewMemorySubjectStore(), subject)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewMeHandler(store, WithMeEmails(nameEmails{subject: "ana@example.com"}, nil)).Register(mux)
	me := func(id auth.Identity) string {
		t.Helper()
		id.Tenant = acct.ID
		r := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
		r = r.WithContext(auth.WithIdentity(r.Context(), id))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, r)
		if rr.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
		}
		var got MeResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got.DisplayName
	}

	// The owner, signed in on the web with their email: no lookup needed.
	if got := me(auth.Identity{Subject: subject, Email: "ana@web.example", MemberRole: "admin"}); got != "ana@web.example" {
		t.Fatalf("owner sees %q, want their email", got)
	}
	// Someone else on the account never sees the owner's email (the shared-tafs design
	// decision 12): an account nobody named is "Unnamed account" to them.
	if got := me(auth.Identity{Subject: "user_other", Email: "leo@example.com", MemberRole: "viewer"}); got != Unnamed || strings.Contains(got, "ana") {
		t.Fatalf("a viewer sees %q, want %q", got, Unnamed)
	}
	if err := store.SetMetadata(ctx, acct.ID, tenant.MetadataKeyAccountName, "Kiff Agents"); err != nil {
		t.Fatal(err)
	}
	if got := me(auth.Identity{Subject: "user_other", MemberRole: "viewer"}); got != "Kiff Agents" {
		t.Fatalf("named: %q, want Kiff Agents", got)
	}
}

// Invariant: /v1/me says an account's name as a name only where an admin gave it
// Category: people's data, and truth
// Attack: a server writes to people outside the account in its name, and what it has for a name is the address of whoever looks,
// "Unnamed account", or the address the account was made with
// Refused: account_name is absent until an admin gives one, whoever looks and whether they ask for no address; then it's that name
func TestMeSaysAnAccountsNameOnlyWhereSomebodyGaveIt(t *testing.T) {
	ctx := context.Background()
	store := tenant.NewMemoryStore()
	made, err := tenant.EnsureForSubject(ctx, store, nopProvisioner{}, tenant.NewMemorySubjectStore(), "user_ana")
	if err != nil {
		t.Fatal(err)
	}
	older := tenant.Tenant{ID: tenant.NewID(), Slug: "older", DisplayName: "ana@example.com", Status: tenant.StatusActive}
	if err := store.Create(ctx, older); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewMeHandler(store, WithMeEmails(nameEmails{"user_ana": "ana@example.com"}, nil)).Register(mux)
	for _, account := range []string{made.ID, older.ID} {
		if err := store.SetMetadata(ctx, account, tenant.MetadataKeyAccountKind, string(tenant.AccountCompany)); err != nil {
			t.Fatal(err)
		}
		said := func(id auth.Identity, path string) any {
			t.Helper()
			id.Tenant = account
			r := httptest.NewRequest(http.MethodGet, path, nil)
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, r.WithContext(auth.WithIdentity(r.Context(), id)))
			var got map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK {
				t.Fatalf("%d %s", rr.Code, rr.Body)
			}
			return got["account_name"]
		}
		maker := auth.Identity{Subject: "user_ana", Method: auth.MethodDeveloper, DeviceKey: []byte{1}, MemberRole: "admin"}
		colleague := auth.Identity{Subject: "user_leo", Email: "leo@example.com", MemberRole: "viewer"}
		for _, id := range []auth.Identity{maker, colleague} {
			for _, path := range []string{"/v1/me", "/v1/me?email=no"} {
				if got := said(id, path); got != nil {
					t.Errorf("%s, %s: account_name %q, where nobody gave one", id.Subject, path, got)
				}
			}
		}
		if err := store.SetMetadata(ctx, account, tenant.MetadataKeyAccountName, "Kiff Agents"); err != nil {
			t.Fatal(err)
		}
		for _, id := range []auth.Identity{maker, colleague} {
			if got := said(id, "/v1/me?email=no"); got != "Kiff Agents" {
				t.Errorf("%s: account_name %v, want the one given", id.Subject, got)
			}
		}
	}
}

func TestAccountLabelNeverAnID(t *testing.T) {
	ctx := context.Background()
	store := tenant.NewMemoryStore()
	subject := "user_ana"
	acct, err := tenant.EnsureForSubject(ctx, store, nopProvisioner{}, tenant.NewMemorySubjectStore(), subject)
	if err != nil {
		t.Fatal(err)
	}
	if got := accountLabel(ctx, acct, nameEmails{subject: "ana@example.com"}, subject); got != "ana@example.com" {
		t.Fatalf("label %q, want the owner's own email", got)
	}
	// No email to be had: the slug, still not the sign-in id.
	if got := accountLabel(ctx, acct, nameEmails{}, subject); got != acct.Slug || strings.Contains(got, subject) {
		t.Fatalf("label %q, want the slug %q", got, acct.Slug)
	}
	// Anyone else, or no one in particular (a notice): never the owner's email.
	for _, viewer := range []string{"user_other", ""} {
		if got := accountLabel(ctx, acct, nameEmails{subject: "ana@example.com"}, viewer); got != Unnamed {
			t.Fatalf("%q sees %q, want %q", viewer, got, Unnamed)
		}
	}
}

type nopProvisioner struct{}

func (nopProvisioner) Provision(context.Context, string) error   { return nil }
func (nopProvisioner) Deprovision(context.Context, string) error { return nil }

func TestShownNamePermissionsValidationAndMe(t *testing.T) {
	for _, tc := range []struct {
		name   string
		id     auth.Identity
		before string
		body   string
		status int
		want   string
	}{
		{"owner sets", owner(), "", `{"name":"  Maria Lopez  "}`, 200, "Maria Lopez"},
		{"admin sets", auth.Identity{Tenant: "t1", Roles: []string{"admin"}}, "", `{"name":"Lopez Trading"}`, 200, "Lopez Trading"},
		{"owner clears", owner(), "Maria Lopez", `{"name":""}`, 200, ""},
		{"owner clears with spaces", owner(), "Maria Lopez", `{"name":"   "}`, 200, ""},
		{"viewer", auth.Identity{Tenant: "t1", MemberRole: "viewer"}, "Maria Lopez", `{"name":"Other"}`, 403, "Maria Lopez"},
		{"runtime key", runtimeKey(), "Maria Lopez", `{"name":"Other"}`, 403, "Maria Lopez"},
		{"agent-bound admin", auth.Identity{Tenant: "t1", AgentID: "agent", MemberRole: "admin", Roles: []string{"admin"}}, "Maria Lopez", `{"name":"Other"}`, 403, "Maria Lopez"},
		{"no name field", owner(), "Maria Lopez", `{}`, 400, "Maria Lopez"},
		{"too long", owner(), "", `{"name":"` + strings.Repeat("a", 81) + `"}`, 400, ""},
		{"two lines", owner(), "", `{"name":"Maria\nLopez"}`, 400, ""},
		{"direction mark", owner(), "", `{"name":"Maria\u202eLopez"}`, 400, ""},
		{"isolate", owner(), "", `{"name":"Maria\u2066Lopez"}`, 400, ""},
		{"unknown field", owner(), "", `{"name":"Maria","account":"x"}`, 400, ""},
		{"unauthenticated", auth.Identity{}, "", `{"name":"Maria"}`, 401, ""},
		// One JSON object and nothing after it: fails when the handler stops
		// reading past the first object (the trailing-data check removed).
		{"two objects", owner(), "", `{"name":"Maria"}{"name":"Other"}`, 400, ""},
		{"text after the object", owner(), "", `{"name":"Maria"} x`, 400, ""},
		// At most 4 KiB of body, whatever it holds: fails when the body cap is
		// raised or dropped.
		{"over 4 KiB", owner(), "", `{"name":"Maria"` + strings.Repeat(" ", 4096) + `}`, 400, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := tenant.NewMemoryStore()
			tenantID, otherID := tenant.NewID(), tenant.NewID()
			if tc.id.Tenant != "" {
				tc.id.Tenant = tenantID
			}
			for _, id := range []string{tenantID, otherID} {
				// The display name is an email, as a first sign-in's can be: it
				// is never served as the shown name.
				tt := tenant.Tenant{ID: id, Slug: "s-" + id, DisplayName: "someone@example.com", Status: tenant.StatusActive,
					Metadata: map[string]any{}}
				if tc.before != "" {
					tt.Metadata[tenant.MetadataKeyShownName] = tc.before
				}
				if err := store.Create(ctx, tt); err != nil {
					t.Fatal(err)
				}
			}
			mux := http.NewServeMux()
			NewMeHandler(store).Register(mux)
			r := httptest.NewRequest(http.MethodPut, "/v1/me/shown-name", strings.NewReader(tc.body))
			r = r.WithContext(auth.WithIdentity(r.Context(), tc.id))
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, r)
			if rr.Code != tc.status {
				t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
			}
			a, _ := store.Get(ctx, tenantID)
			b, _ := store.Get(ctx, otherID)
			if got := tenant.ShownNameFor(a); got != tc.want {
				t.Fatalf("shown name %q, want %q", got, tc.want)
			}
			if got := tenant.ShownNameFor(b); got != tc.before {
				t.Fatalf("changed another account: %q", got)
			}
			// What is kept is the parsed name itself, trimmed, not the body's
			// string: fails when the handler keeps *body.Name in place of the
			// name ParseShownName returns.
			if tc.status == 200 && tc.want != "" {
				if kept, _ := a.Metadata[tenant.MetadataKeyShownName].(string); kept != tc.want {
					t.Fatalf("kept %q, want %q", kept, tc.want)
				}
			}
			if tc.status == 200 && tc.want == "" {
				if _, kept := a.Metadata[tenant.MetadataKeyShownName]; kept {
					t.Fatal("a cleared name is still kept")
				}
			}
			if tc.id.Tenant == "" {
				return
			}
			// /v1/me serves what is kept, and nothing when nothing is.
			me := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
			me = me.WithContext(auth.WithIdentity(me.Context(), tc.id))
			mr := httptest.NewRecorder()
			mux.ServeHTTP(mr, me)
			var body map[string]any
			_ = json.Unmarshal(mr.Body.Bytes(), &body)
			got, has := body["shown_name"]
			if tc.want == "" && has {
				t.Fatalf("/v1/me serves shown_name %v with none set", got)
			}
			if tc.want != "" && got != tc.want {
				t.Fatalf("/v1/me shown_name %v, want %q", got, tc.want)
			}
		})
	}
}
