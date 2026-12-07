package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/notify"
	"github.com/kiff/cloud/api/internal/receipt"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

const restoreOwner = "owner@example.com"

type restoreOwners struct{}

func (restoreOwners) Email(context.Context, string) (string, error) { return restoreOwner, nil }

// restoreMails records the two restore emails as they're sent.
type restoreMails struct {
	mu       sync.Mutex
	links    []notify.RestoreLink
	to       []string
	restored chan string
	linked   chan string
}

func newRestoreMails() *restoreMails {
	return &restoreMails{restored: make(chan string, 4), linked: make(chan string, 4)}
}

func (m *restoreMails) RestoreLink(_ context.Context, to string, l notify.RestoreLink) error {
	m.mu.Lock()
	m.links, m.to = append(m.links, l), append(m.to, to)
	m.mu.Unlock()
	m.linked <- l.URL
	return nil
}

func (m *restoreMails) AccountRestored(_ context.Context, to string, _ words.Lang) error {
	m.restored <- to
	return nil
}

func waitFor(t *testing.T, ch chan string, what string) string {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(2 * time.Second):
		t.Fatalf("no %s email", what)
		return ""
	}
}

type countReset struct {
	mu  sync.Mutex
	ids []string
}

func (c *countReset) ResetTenant(id string) { c.mu.Lock(); c.ids = append(c.ids, id); c.mu.Unlock() }

type restoreRig struct {
	authed, public http.Handler
	tenants        *tenant.MemoryStore
	mails          *restoreMails
	kicks          chan string
	reset          *countReset
	id             string
}

func newRestoreRig(t *testing.T) *restoreRig {
	t.Helper()
	tenants := tenant.NewMemoryStore()
	tnt := tenant.Tenant{ID: tenant.NewID(), Slug: "tenant-restore", Status: tenant.StatusActive}
	if err := tenants.Create(context.Background(), tnt); err != nil {
		t.Fatal(err)
	}
	rig := &restoreRig{tenants: tenants, mails: newRestoreMails(), kicks: make(chan string, 4), reset: &countReset{}, id: tnt.ID}
	h := handlers.NewAccountHandler(tenants, auth.NewMemoryAPIKeyStore(), receipt.NewMemoryStore()).
		WithDeletionKick(func(id string) { rig.kicks <- id }).WithRuntimeReset(rig.reset).
		WithRestoreEmail(restoreOwners{}, rig.mails, "https://kiff.dev/", nil)
	inner := http.NewServeMux()
	h.Register(inner)
	rig.authed = withFakeIdentity(inner, auth.Identity{Tenant: tnt.ID, Subject: "principal-restore", Method: auth.MethodAPIKey,
		APIKey: true, Roles: []string{"admin"}})
	public := http.NewServeMux()
	h.RegisterPublic(public)
	rig.public = public
	return rig
}

// deleteFromDashboard deletes the account and returns the token its email's link carries.
func (rig *restoreRig) deleteFromDashboard(t *testing.T) string {
	t.Helper()
	rec := httptest.NewRecorder()
	rig.authed.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/delete", nil))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, rig.kicks, "deletion halt") // the deletion's halt
	link := waitFor(t, rig.mails.linked, "restore link")
	token, ok := strings.CutPrefix(link, "https://kiff.dev/account/restore/")
	if !ok || token == "" {
		t.Fatalf("link %q isn't the restore page", link)
	}
	return token
}

func (rig *restoreRig) restore(token string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"token": token})
	rec := httptest.NewRecorder()
	rig.public.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/account-deletions/restore", strings.NewReader(string(body))))
	return rec
}

// The dashboard's delete emails the owner a link; the link restores the
// account once, with no session; the restore resumes it at tafs cloud and
// planque, evicts its cache and emails the owner; the same link then says
// it's not valid.
func TestRestoreLinkRestoresOnce(t *testing.T) {
	rig := newRestoreRig(t)
	token := rig.deleteFromDashboard(t)

	rig.mails.mu.Lock()
	if len(rig.mails.to) != 1 || rig.mails.to[0] != restoreOwner {
		t.Fatalf("the link went to %v, want only the owner's address", rig.mails.to)
	}
	l := rig.mails.links[0]
	rig.mails.mu.Unlock()
	got, _ := rig.tenants.Get(context.Background(), rig.id)
	ends, _ := got.Metadata[tenant.MetadataKeyGraceWindowEnds].(string)
	if l.Until.Format(time.RFC3339) != ends {
		t.Errorf("the email says %v, the window ends %s", l.Until, ends)
	}
	kept, _ := got.Metadata[tenant.MetadataKeyRestoreLink].(string)
	if kept == "" || strings.Contains(kept, token) || kept != tenant.RestoreLinkHash(token) {
		t.Fatalf("KIFF keeps %q, want only the token's hash", kept)
	}

	rec := rig.restore(token)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body.String())
	}
	if c := rec.Header().Values("Set-Cookie"); len(c) != 0 {
		t.Fatalf("a restore set cookies: %v", c)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if len(body) != 1 || body["status"] != "active" {
		t.Fatalf("the restore answered %v, want only its status: no session, no key", body)
	}
	got, _ = rig.tenants.Get(context.Background(), rig.id)
	if got.Status != tenant.StatusActive {
		t.Fatalf("status %s", got.Status)
	}
	if _, ok := got.Metadata[tenant.MetadataKeyRestoreLink]; ok {
		t.Fatal("the link's hash outlived its use")
	}
	if id := waitFor(t, rig.kicks, "restore resume"); id != rig.id {
		t.Fatalf("resumed %s", id)
	}
	if to := waitFor(t, rig.mails.restored, "restored"); to != restoreOwner {
		t.Fatalf("the confirmation went to %s", to)
	}
	if len(rig.reset.ids) != 1 {
		t.Fatalf("cache evicted %d times", len(rig.reset.ids))
	}

	again := rig.restore(token)
	if again.Code != http.StatusGone || !strings.Contains(again.Body.String(), "link_not_valid") {
		t.Fatalf("a used link: %d %s", again.Code, again.Body.String())
	}
}

// Every link that restores nothing gets the same answer, so it never says
// whether the account exists, was erased, or came from the app.
func TestRestoreLinkRefusalsAllReadTheSame(t *testing.T) {
	rig := newRestoreRig(t)
	token := rig.deleteFromDashboard(t)
	refused := func(name, tok string) string {
		t.Helper()
		rec := rig.restore(tok)
		if rec.Code != http.StatusGone {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	other, _, _ := tenant.NewRestoreLink(tenant.NewID())
	wrong, _, _ := tenant.NewRestoreLink(rig.id)
	want := refused("no such account", other)
	if got := refused("another secret for this account", wrong); got != want {
		t.Errorf("another secret answers %s, no account answers %s", got, want)
	}
	// Nothing shaped as a link's token is no credential at all.
	for name, tok := range map[string]string{
		"not a token": "nonsense", "empty": "", "the account's id alone": rig.id, "a short secret": rig.id + ".abc",
	} {
		if rec := rig.restore(tok); rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "token_required") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	set := func(k string, v any) {
		if err := rig.tenants.SetMetadata(context.Background(), rig.id, k, v); err != nil {
			t.Fatal(err)
		}
	}
	// Past its window, being erased, or deleted from the app: the right token is refused all the same.
	set(tenant.MetadataKeyGraceWindowEnds, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339))
	if got := refused("past its window", token); got != want {
		t.Errorf("past its window: %s", got)
	}
	set(tenant.MetadataKeyGraceWindowEnds, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	set(tenant.MetadataKeyErasingAt, time.Now().UTC().Format(time.RFC3339))
	if got := refused("being erased", token); got != want {
		t.Errorf("being erased: %s", got)
	}
	set(tenant.MetadataKeyErasingAt, nil)
	set(tenant.MetadataKeyDeletedVia, tenant.DeletedViaApp)
	if got := refused("from the app", token); got != want {
		t.Errorf("from the app: %s", got)
	}
	set(tenant.MetadataKeyDeletedVia, tenant.DeletedViaWeb)
	if rec := rig.restore(token); rec.Code != http.StatusOK {
		t.Fatalf("the right token inside its window: %d %s", rec.Code, rec.Body.String())
	}
}

// A deletion from the app makes no link and sends no email: it can't be undone.
func TestAppDeletionMakesNoRestoreLink(t *testing.T) {
	rig := newRestoreRig(t)
	h := handlers.NewAccountHandler(rig.tenants, auth.NewMemoryAPIKeyStore(), receipt.NewMemoryStore()).
		WithRestoreEmail(restoreOwners{}, rig.mails, "https://kiff.dev", nil)
	inner := http.NewServeMux()
	h.Register(inner)
	app := withFakeIdentity(inner, auth.Identity{Tenant: rig.id, Subject: "principal-restore", Method: auth.MethodAPIKey,
		APIKey: true, Roles: []string{"admin"}, DeviceKey: []byte("device")})
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/delete", nil))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	got, _ := rig.tenants.Get(context.Background(), rig.id)
	if _, ok := got.Metadata[tenant.MetadataKeyRestoreLink]; ok {
		t.Fatal("an app deletion got a restore link")
	}
	select {
	case l := <-rig.mails.linked:
		t.Fatalf("an app deletion emailed a link: %s", l)
	case <-time.After(100 * time.Millisecond):
	}
}

// A link belongs to the deletion that sent it: once the account is back by
// another way and deleted again with restore emails off, the first email's
// link restores nothing, and KIFF keeps no hash for it.
func TestRestoreLinkDoesNotOutliveItsDeletion(t *testing.T) {
	rig := newRestoreRig(t)
	ctx := context.Background()
	token := rig.deleteFromDashboard(t)

	// Back by another way (an operator's restore), the link left unused.
	if err := rig.tenants.SetStatus(ctx, rig.id, tenant.StatusActive, nil); err != nil {
		t.Fatal(err)
	}

	// Deleted again from the dashboard, by a KIFF with restore emails off.
	noMail := handlers.NewAccountHandler(rig.tenants, auth.NewMemoryAPIKeyStore(), receipt.NewMemoryStore())
	inner := http.NewServeMux()
	noMail.Register(inner)
	authed := withFakeIdentity(inner, auth.Identity{Tenant: rig.id, Subject: "principal-restore", Method: auth.MethodAPIKey,
		APIKey: true, Roles: []string{"admin"}})
	rec := httptest.NewRecorder()
	authed.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/delete", nil))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("second delete: %d %s", rec.Code, rec.Body.String())
	}
	got, _ := rig.tenants.Get(ctx, rig.id)
	if got.Status != tenant.StatusDeletedPending {
		t.Fatalf("status %s after the second delete", got.Status)
	}
	if _, ok := got.Metadata[tenant.MetadataKeyRestoreLink]; ok {
		t.Fatal("the first deletion's hash outlived it")
	}

	old := rig.restore(token)
	if old.Code != http.StatusGone || !strings.Contains(old.Body.String(), "link_not_valid") {
		t.Fatalf("the first email's link: %d %s", old.Code, old.Body.String())
	}
	got, _ = rig.tenants.Get(ctx, rig.id)
	if got.Status != tenant.StatusDeletedPending {
		t.Fatalf("the old link restored the second deletion: %s", got.Status)
	}
}
