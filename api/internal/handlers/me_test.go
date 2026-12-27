package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tenant"
)

// meRig wraps the MeHandler under a synthetic auth so we can
// drive it from tests. Returns the wrapped mux so tests can hit
// /v1/me directly with the configured identity already on the
// context.
type meRig struct {
	mux      http.Handler
	tenantID string
	tenant   tenant.Tenant
	store    tenant.Store
}

// newMeRig provisions a tenant with the given metadata, mounts
// the MeHandler under a fake-identity wrapper, and returns the
// rig. Metadata is the operator-controlled bag tenant.PlanFor
// reads from; pass nil for the free_dev default, or
// {"plan": "builder"} / {"plan": "agency_team"} to exercise the
// paid tiers.
func newMeRig(t *testing.T, metadata map[string]any, opts ...handlers.MeOption) *meRig {
	t.Helper()
	store := tenant.NewMemoryStore()
	tnt := tenant.Tenant{
		ID:          tenant.NewID(),
		Slug:        "tenant-me",
		DisplayName: "Tenant Me",
		Status:      tenant.StatusActive,
		Metadata:    metadata,
	}
	if err := store.Create(context.Background(), tnt); err != nil {
		t.Fatalf("create tenant: %v", err)
	}

	h := handlers.NewMeHandler(store, opts...)
	innerMux := http.NewServeMux()
	h.Register(innerMux)

	wrapped := http.NewServeMux()
	wrapped.Handle("/", withFakeIdentity(innerMux, auth.Identity{
		Tenant:  tnt.ID,
		Subject: "principal-me",
		Email:   "ops@example.test",
		Method:  auth.MethodAPIKey,
		APIKey:  true,
	}))

	return &meRig{mux: wrapped, tenantID: tnt.ID, tenant: tnt, store: store}
}

// newMeRigAs is newMeRig with id (its tenant set to the rig's) as the caller.
func newMeRigAs(t *testing.T, id auth.Identity, opts ...handlers.MeOption) *meRig {
	t.Helper()
	rig := newMeRig(t, nil, opts...)
	inner := http.NewServeMux()
	handlers.NewMeHandler(rig.store, opts...).Register(inner)
	id.Tenant = rig.tenantID
	rig.mux = withFakeIdentity(inner, id)
	return rig
}

// driveGetMe hits GET /v1/me on the rig and returns the parsed
// JSON body for assertion. Fails the test on any non-200.
func driveGetMe(t *testing.T, rig *meRig) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	rec := httptest.NewRecorder()
	rig.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v; body = %s", err, rec.Body.String())
	}
	return got
}

// TestMe_FreeDevTenantWireShape pins the JSON tags for the new
// plan + monthly_proposal_limit fields against a tenant with no
// plan metadata (defaults to free_dev). If a future change
// renames either tag the dashboard's apiclient.Me unmarshal
// silently zeroes the field, the dashboard renders free_dev for
// every tenant, and no end-to-end test catches it. This test
// asserts the wire shape directly so the regression surfaces
// immediately.
func TestMe_FreeDevTenantWireShape(t *testing.T) {
	t.Parallel()
	rig := newMeRig(t, nil)
	got := driveGetMe(t, rig)

	if got["plan"] != "trial" {
		t.Errorf(`got["plan"] = %v, want "trial"`, got["plan"])
	}
	if got["monthly_proposal_limit"] != float64(5000) {
		t.Errorf(`got["monthly_proposal_limit"] = %v, want the trial's 5000`, got["monthly_proposal_limit"])
	}
	// Sanity: tenant fields are still on the wire under their
	// existing tags. Catches an accidental rename of either.
	if got["tenant_id"] != rig.tenantID {
		t.Errorf(`got["tenant_id"] = %v, want %s`, got["tenant_id"], rig.tenantID)
	}
	if got["tenant_slug"] != "tenant-me" {
		t.Errorf(`got["tenant_slug"] = %v, want "tenant-me"`, got["tenant_slug"])
	}
}

// TestMe_BuilderTenantWireShape pins the wire shape for a paid
// tenant. The dashboard renders the "paid" pill iff
// apiclient.Me.Plan unmarshals to "builder" (or another
// non-free_dev tier), so a JSON-tag rename here would silently
// downgrade every paid tenant's UI to the free_dev experience.
func TestMe_BuilderTenantWireShape(t *testing.T) {
	t.Parallel()
	rig := newMeRig(t, map[string]any{tenant.MetadataKeyPlan: "builder"})
	got := driveGetMe(t, rig)

	if got["plan"] != "builder" {
		t.Errorf(`got["plan"] = %v, want "builder"`, got["plan"])
	}
	if got["monthly_proposal_limit"] != float64(5000) {
		t.Errorf(`got["monthly_proposal_limit"] = %v, want the trial's 5000 (a legacy plan is the trial's)`, got["monthly_proposal_limit"])
	}
}

// TestMe_CanonicalAndBillingFields pins the additions: the web
// reads canonical_plan + billing_status + has_billing directly off
// /v1/me. A legacy alias ("builder") must surface its canonical plan
// ("growth"); the billing fields come from the webhook-written tenant
// metadata. A JSON-tag rename here silently breaks the dashboard's
// plan card and the past_due banner, so assert the wire shape.
func TestMe_CanonicalAndBillingFields(t *testing.T) {
	t.Parallel()
	rig := newMeRig(t, map[string]any{
		tenant.MetadataKeyPlan: "builder",
		"billing_status":       "past_due",
		"stripe_customer_id":   "cus_test123",
	})
	got := driveGetMe(t, rig)

	if got["plan"] != "builder" {
		t.Errorf(`got["plan"] = %v, want "builder" (raw alias preserved)`, got["plan"])
	}
	if got["canonical_plan"] != "trial" {
		t.Errorf(`got["canonical_plan"] = %v, want "trial" (a legacy plan is the trial's)`, got["canonical_plan"])
	}
	if got["billing_status"] != "past_due" {
		t.Errorf(`got["billing_status"] = %v, want "past_due"`, got["billing_status"])
	}
	if got["has_billing"] != true {
		t.Errorf(`got["has_billing"] = %v, want true`, got["has_billing"])
	}
}

// TestMe_NoBillingOmitsFields confirms a tenant that never carried a
// subscription reports no billing_status and has_billing false/absent,
// so the dashboard shows no banner and hides the Manage-billing action.
func TestMe_NoBillingOmitsFields(t *testing.T) {
	t.Parallel()
	rig := newMeRig(t, nil)
	got := driveGetMe(t, rig)

	if _, present := got["billing_status"]; present {
		t.Errorf(`billing_status should be omitted for a never-subscribed tenant, got %v`, got["billing_status"])
	}
	if v, present := got["has_billing"]; present && v == true {
		t.Errorf(`has_billing should be false/omitted, got %v`, v)
	}
	if got["canonical_plan"] != "trial" {
		t.Errorf(`got["canonical_plan"] = %v, want "trial"`, got["canonical_plan"])
	}
}

// A key bound to an agent names that agent, so a caller holding only
// the key can build proposals for it; an unbound key names none.
func TestMe_AgentID(t *testing.T) {
	t.Parallel()
	store := tenant.NewMemoryStore()
	tnt := tenant.Tenant{ID: tenant.NewID(), Slug: "tenant-agent", Status: tenant.StatusActive}
	if err := store.Create(context.Background(), tnt); err != nil {
		t.Fatal(err)
	}
	inner := http.NewServeMux()
	handlers.NewMeHandler(store).Register(inner)
	for _, agent := range []string{"coding-agent", ""} {
		mux := withFakeIdentity(inner, auth.Identity{Tenant: tnt.ID, Subject: "k", Method: auth.MethodAPIKey, APIKey: true, AgentID: agent})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me", nil))
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		if v, ok := got["agent_id"]; agent == "" && ok || agent != "" && v != agent {
			t.Errorf("agent %q: agent_id = %v", agent, v)
		}
	}
}

func TestMe_TimeZone(t *testing.T) {
	for _, tc := range []struct {
		name     string
		metadata map[string]any
		want     string
	}{
		{"legacy", nil, "UTC"},
		{"saved", map[string]any{"time_zone": "Europe/Paris"}, "Europe/Paris"},
		{"invalid", map[string]any{"time_zone": "Local"}, "UTC"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := driveGetMe(t, newMeRig(t, tc.metadata))
			if got["time_zone"] != tc.want {
				t.Fatalf("time_zone=%v want %s", got["time_zone"], tc.want)
			}
		})
	}
}

// /v1/me says when the caller is a phone's session bound to its key, so
// the gateway lets it read but not change the account.
func TestMe_SaysWhenTheCallerIsAPhone(t *testing.T) {
	t.Parallel()
	rig := newMeRig(t, nil)
	h := handlers.NewMeHandler(tenantStoreWith(t, rig.tenant))
	inner := http.NewServeMux()
	h.Register(inner)
	for name, id := range map[string]auth.Identity{
		"phone":   {Tenant: rig.tenantID, Subject: "p", Method: auth.MethodDeveloper, DeviceKey: []byte{0x30}, DeviceSessionID: "s"},
		"browser": {Tenant: rig.tenantID, Subject: "p", Method: auth.MethodSession},
	} {
		rec := httptest.NewRecorder()
		withFakeIdentity(inner, id).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me", nil))
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if phone, _ := got["device_session"].(bool); rec.Code != http.StatusOK || phone != (name == "phone") {
			t.Errorf("%s: %d device_session=%v", name, rec.Code, got["device_session"])
		}
	}
}

// /v1/me says how a device's session approves (approval_mode), so a
// computer that approves with a passkey isn't shown as view-only, and says
// nothing of it to a browser or a key.
func TestMe_SaysHowADeviceSessionApproves(t *testing.T) {
	t.Parallel()
	rig := newMeRig(t, nil)
	h := handlers.NewMeHandler(tenantStoreWith(t, rig.tenant))
	inner := http.NewServeMux()
	h.Register(inner)
	device := func(mode string, approvalKey []byte, keyStore string) auth.Identity {
		return auth.Identity{Tenant: rig.tenantID, Subject: "p", Method: auth.MethodDeveloper, DeviceKey: []byte{0x30}, DeviceSessionID: "s",
			ApprovalMode: mode, ApprovalKey: approvalKey, KeyStore: keyStore}
	}
	for name, c := range map[string]struct {
		id   auth.Identity
		want string
	}{
		"approval key":           {device(auth.ApprovalModeKey, []byte{1}, ""), "key"},
		"passkey":                {device(auth.ApprovalModePasskey, nil, ""), "passkey"},
		"view":                   {device(auth.ApprovalModeView, nil, ""), "view"},
		"software key store":     {device(auth.ApprovalModeKey, nil, auth.KeyStoreSoftware), "view"},
		"software, security key": {device(auth.ApprovalModePasskey, nil, auth.KeyStoreSoftware), "passkey"},
		"before modes, key":      {device("", []byte{1}, ""), "key"},
		"before modes, no key":   {device("", nil, ""), "device_key"},
		"browser":                {auth.Identity{Tenant: rig.tenantID, Subject: "p", Method: auth.MethodSession}, ""},
		"cli":                    {auth.Identity{Tenant: rig.tenantID, Subject: "p", Method: auth.MethodDeveloper}, ""},
	} {
		rec := httptest.NewRecorder()
		withFakeIdentity(inner, c.id).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me", nil))
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		mode, present := got["approval_mode"]
		if rec.Code != http.StatusOK || (c.want == "" && present) || (c.want != "" && mode != c.want) {
			t.Errorf("%s: %d approval_mode=%v, want %q", name, rec.Code, mode, c.want)
		}
	}
}

type unreadPasskeys struct{ auth.PasskeyStore }

func (unreadPasskeys) ListForPerson(context.Context, string, string) ([]auth.StoredPasskey, error) {
	return nil, errors.New("down")
}

// Invariant: a session is said to approve only where it has what it would approve with
// Category: authority
// Attack: a computer says "passkey" with none registered, or with one that was removed, is another device's, or waits in its hold
// Refused: each is false; a passkey store that can't be read says nothing, which a reader takes for no
func TestMe_SaysWhetherASessionHasWhatItApprovesWith(t *testing.T) {
	t.Parallel()
	rig, now := newMeRig(t, nil), time.Now()
	later := now.Add(time.Hour)
	session := func(mode, store string, approvalKey []byte) auth.Identity {
		return auth.Identity{Tenant: rig.tenantID, Subject: "p", Method: auth.MethodDeveloper, DeviceKey: []byte{0x30}, DeviceSessionID: "s", DeviceID: "pc", ApprovalMode: mode, ApprovalKey: approvalKey, KeyStore: store}
	}
	passkey := session(auth.ApprovalModePasskey, "", nil)
	synced := true
	key := func(subject, device string, change func(*auth.StoredPasskey)) *auth.StoredPasskey {
		k := auth.StoredPasskey{Passkey: auth.Passkey{ID: []byte("c1"), Tenant: rig.tenantID, PublicKey: []byte{4}}, Subject: subject, DeviceID: device, KeyID: "pk_1", CreatedAt: now}
		if change != nil {
			change(&k)
		}
		return &k
	}
	yes, no := true, false
	for name, c := range map[string]struct {
		id   auth.Identity
		key  *auth.StoredPasskey
		want *bool
	}{
		"an approval key":                      {session(auth.ApprovalModeKey, "", []byte{1}), nil, &yes},
		"its device's passkey":                 {passkey, key("p", "pc", nil), &yes},
		"its person's passkey for the account": {passkey, key("p", "", nil), &yes},
		"none registered":                      {passkey, nil, &no},
		"one removed":                          {passkey, key("p", "pc", func(k *auth.StoredPasskey) { k.RevokedAt = &now }), &no},
		"another device's":                     {passkey, key("p", "phone", nil), &no},
		"another person's":                     {passkey, key("q", "", nil), &no},
		"one in its hold":                      {passkey, key("p", "", func(k *auth.StoredPasskey) { k.HoldUntil = &later }), &no},
		"its own, synced":                      {passkey, key("p", "pc", func(k *auth.StoredPasskey) { k.Synced = &synced }), &no},
		"a key in software, the account's":     {session(auth.ApprovalModePasskey, auth.KeyStoreSoftware, nil), key("p", "", nil), &no},
		"a key in software, its security key":  {session(auth.ApprovalModePasskey, auth.KeyStoreSoftware, nil), key("p", "pc", nil), &yes},
		"view":                                 {session(auth.ApprovalModeView, "", nil), key("p", "pc", nil), &no},
		"asks its phone":                       {session(auth.ApprovalModePhone, "", nil), key("p", "pc", nil), &no},
		"before modes, by its device key":      {session("", "", nil), nil, &yes},
		"before modes, a key in software":      {session("", auth.KeyStoreSoftware, nil), nil, &no},
		"a browser":                            {auth.Identity{Tenant: rig.tenantID, Subject: "p", Method: auth.MethodSession}, key("p", "", nil), nil},
	} {
		store := auth.NewMemoryPasskeyStore()
		if c.key != nil {
			if err := store.Insert(t.Context(), *c.key); err != nil {
				t.Fatal(name, err)
			}
		}
		if got := canApprove(t, rig, c.id, store); (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := canApprove(t, rig, passkey, unreadPasskeys{}); got != nil {
		t.Errorf("a store that can't be read: %v", *got)
	}
}

func canApprove(t *testing.T, rig *meRig, id auth.Identity, store auth.PasskeyStore) *bool {
	t.Helper()
	inner := http.NewServeMux()
	handlers.NewMeHandler(tenantStoreWith(t, rig.tenant), handlers.WithMePasskeys(store)).Register(inner)
	rec := httptest.NewRecorder()
	withFakeIdentity(inner, id).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me", nil))
	var got struct {
		CanApprove *bool `json:"can_approve"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatal(rec.Code, err)
	}
	return got.CanApprove
}

func tenantStoreWith(t *testing.T, tnt tenant.Tenant) *tenant.MemoryStore {
	t.Helper()
	store := tenant.NewMemoryStore()
	if err := store.Create(context.Background(), tnt); err != nil {
		t.Fatal(err)
	}
	return store
}

// emailLookup is Clerk's lookup, faked: one email by subject, or an error.
type emailLookup struct {
	email string
	err   error
	asked []string
}

func (e *emailLookup) EmailForSubject(_ context.Context, subject string) (string, error) {
	e.asked = append(e.asked, subject)
	return e.email, e.err
}

// meAs serves GET /v1/me as id, with emails resolving the email.
func meAs(t *testing.T, id auth.Identity, emails *emailLookup) map[string]any {
	t.Helper()
	store := tenant.NewMemoryStore()
	tnt := tenant.Tenant{ID: tenant.NewID(), Slug: "tenant-me", DisplayName: "Tenant Me", Status: tenant.StatusActive}
	if err := store.Create(context.Background(), tnt); err != nil {
		t.Fatal(err)
	}
	id.Tenant = tnt.ID
	inner := http.NewServeMux()
	handlers.NewMeHandler(store, handlers.WithMeEmails(emails, nil)).Register(inner)
	wrapped := http.NewServeMux()
	wrapped.Handle("/", withFakeIdentity(inner, id))
	return driveGetMe(t, &meRig{mux: wrapped, tenantID: tnt.ID, tenant: tnt})
}

// A phone's developer session carries no email, so /v1/me reads it from
// Clerk. It's never stored. A failed lookup leaves the email out and
// /v1/me still answers. A browser session isn't looked up (the dashboard has
// the email from its own sign-in), and nor is a key's caller.
func TestMe_EmailIsResolvedForAPhone(t *testing.T) {
	phone := auth.Identity{Subject: "user_1", Method: auth.MethodDeveloper, DeviceKey: []byte{1}}
	emails := &emailLookup{email: "owner@example.test"}
	if got := meAs(t, phone, emails); got["email"] != "owner@example.test" || len(emails.asked) != 1 || emails.asked[0] != "user_1" {
		t.Fatalf("phone: email %v, asked %v", got["email"], emails.asked)
	}
	browser := &emailLookup{email: "owner@example.test"}
	if got := meAs(t, auth.Identity{Subject: "user_1", Method: auth.MethodSession}, browser); got["email"] != nil || len(browser.asked) != 0 {
		t.Fatalf("browser: email %v, asked %v; want no lookup", got["email"], browser.asked)
	}

	failing := &emailLookup{err: errors.New("clerk down")}
	if got := meAs(t, phone, failing); got["email"] != nil || got["tenant_slug"] != "tenant-me" {
		t.Fatalf("a failed lookup: %v; want 200 without email", got)
	}

	carried := &emailLookup{email: "other@example.test"}
	if got := meAs(t, auth.Identity{Subject: "user_1", Method: auth.MethodSession, Email: "own@example.test"}, carried); got["email"] != "own@example.test" || len(carried.asked) != 0 {
		t.Fatalf("an email the sign-in carries: %v, asked %v", got["email"], carried.asked)
	}

	key := &emailLookup{email: "owner@example.test"}
	if got := meAs(t, auth.Identity{Subject: "user_1", Method: auth.MethodAPIKey, APIKey: true}, key); got["email"] != nil || len(key.asked) != 0 {
		t.Fatalf("an API key: email %v, asked %v; want none", got["email"], key.asked)
	}
}

// Invariant: a caller that says it needs no address costs no lookup and gets none
// Category: load, and people's data
// Attack: each call of a server asks the sign-in provider for the address of the person it works for, and waits for it
// Refused: with email=no nothing is asked, no address is in the answer, not as the account's name either, and a name an admin
// gave it stays; without it, and with any other value, the answer is as ever
func TestMe_ACallerThatNeedsNoAddressAsksForNone(t *testing.T) {
	ctx := context.Background()
	store := tenant.NewMemoryStore()
	acct, err := tenant.EnsureForSubject(ctx, store, provisionsNothing{}, tenant.NewMemorySubjectStore(), "user_1")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []auth.Identity{
		{Subject: "user_1", Method: auth.MethodDeveloper, DeviceKey: []byte{1}},
		{Subject: "user_1", Method: auth.MethodSession, Email: "own@example.test"},
	} {
		id.Tenant = acct.ID
		emails := &emailLookup{email: "own@example.test"}
		inner := http.NewServeMux()
		handlers.NewMeHandler(store, handlers.WithMeEmails(emails, nil)).Register(inner)
		me := func(path string) map[string]any {
			t.Helper()
			rr := httptest.NewRecorder()
			withFakeIdentity(inner, id).ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
			var got map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", path, rr.Code, rr.Body)
			}
			if path == "/v1/me?email=no" && strings.Contains(rr.Body.String(), "own@example.test") {
				t.Errorf("%s: an address in the answer: %s", id.Method, rr.Body)
			}
			return got
		}
		if got := me("/v1/me?email=no"); got["tenant_display_name"] != handlers.Unnamed || got["subject"] != "user_1" || len(emails.asked) != 0 {
			t.Errorf("%s: %v, asked %v", id.Method, got, emails.asked)
		}
		for _, path := range []string{"/v1/me", "/v1/me?email=", "/v1/me?email=yes"} {
			if got := me(path); got["email"] != "own@example.test" || got["tenant_display_name"] != "own@example.test" {
				t.Errorf("%s %s: %v", id.Method, path, got)
			}
		}
	}
	if err := store.SetMetadata(ctx, acct.ID, tenant.MetadataKeyAccountName, "Kiff Agents"); err != nil {
		t.Fatal(err)
	}
	got := meOf(t, store, acct.ID, "/v1/me?email=no")
	if got["tenant_display_name"] != "Kiff Agents" {
		t.Errorf("a named account reads %v", got["tenant_display_name"])
	}
}

type provisionsNothing struct{}

func (provisionsNothing) Provision(context.Context, string) error   { return nil }
func (provisionsNothing) Deprovision(context.Context, string) error { return nil }

func meOf(t *testing.T, store tenant.Store, account, path string) map[string]any {
	t.Helper()
	inner := http.NewServeMux()
	handlers.NewMeHandler(store, handlers.WithMeEmails(&emailLookup{}, nil)).Register(inner)
	rr := httptest.NewRecorder()
	withFakeIdentity(inner, auth.Identity{Subject: "user_1", Tenant: account, Method: auth.MethodSession}).ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
	var got map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// /v1/me says which device a device's session belongs to and its platform
// (device_id, device_platform), from KIFF's own record of the verified
// session's device, so another service can tell a Chrome from a phone.
// A device kept from before platforms gives its id and no platform. A browser session, a session without a device, or a
// device that isn't the person's own, live, on this account gives neither,
// and nothing the request says changes what KIFF answers.
func TestMe_SaysTheSessionsDeviceAndItsPlatform(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rig := newMeRig(t, nil)
	devices := auth.NewMemoryDeviceStore()
	removed := time.Now()
	key := func() []byte { _, der := p256(t); return der }
	for _, d := range []auth.ApprovalDevice{
		{ID: "dev_phone", PublicKey: key(), Tenant: rig.tenantID, Subject: "p", Platform: "ios"},
		{ID: "dev_chrome", PublicKey: key(), Tenant: rig.tenantID, Subject: "p", Platform: "chrome"},
		{ID: "dev_old", PublicKey: key(), Tenant: rig.tenantID, Subject: "p"},
		{ID: "dev_other", PublicKey: key(), Tenant: rig.tenantID, Subject: "someone-else", Platform: "ios"},
		{ID: "dev_elsewhere", PublicKey: key(), Tenant: "another-account", Subject: "p", Platform: "chrome"},
		{ID: "dev_removed", PublicKey: key(), Tenant: rig.tenantID, Subject: "p", Platform: "chrome", RevokedAt: &removed},
	} {
		if err := devices.Insert(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	inner := http.NewServeMux()
	handlers.NewMeHandler(tenantStoreWith(t, rig.tenant), handlers.WithMeDevices(devices)).Register(inner)
	session := func(device string) auth.Identity {
		return auth.Identity{Tenant: rig.tenantID, Subject: "p", Method: auth.MethodDeveloper, DeviceKey: []byte{0x30}, DeviceSessionID: "s", DeviceID: device}
	}
	for name, c := range map[string]struct {
		id               auth.Identity
		device, platform string
	}{
		"a phone":                   {session("dev_phone"), "dev_phone", "ios"},
		"a Chrome":                  {session("dev_chrome"), "dev_chrome", "chrome"},
		"a device with no platform": {session("dev_old"), "dev_old", ""},
		"a browser":                 {auth.Identity{Tenant: rig.tenantID, Subject: "p", Method: auth.MethodSession, DeviceID: "dev_chrome"}, "", ""},
		"a session with no device":  {session(""), "", ""},
		"someone else's device":     {session("dev_other"), "", ""},
		"another account's device":  {session("dev_elsewhere"), "", ""},
		"a removed device":          {session("dev_removed"), "", ""},
		"an unknown device":         {session("dev_missing"), "", ""},
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
		// What the request claims is never read.
		req.Header.Set("X-Device-Platform", "ios")
		req.Header.Set("Device-Id", "dev_phone")
		rec := httptest.NewRecorder()
		withFakeIdentity(inner, c.id).ServeHTTP(rec, req)
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		device, _ := got["device_id"].(string)
		platform, _ := got["device_platform"].(string)
		if rec.Code != http.StatusOK || device != c.device || platform != c.platform {
			t.Errorf("%s: %d device_id=%q device_platform=%q, want %q %q", name, rec.Code, device, platform, c.device, c.platform)
		}
	}
}

// /v1/me says whether the account may have Cards that buy, with KIFF's words
// for why not, for the apps to draw as sent; a read that fails says not
// available; and nothing at all where KIFF doesn't serve purchases.
func TestMe_SaysWhetherCardsThatBuyAreAvailable(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		a    purchase.Availability
		err  error
		want map[string]any
	}{
		"a business in France":      {a: purchase.Availability{Available: true, Country: "FR"}, want: map[string]any{"available": true, "card_pays": []any{}}},
		"a business in Switzerland": {a: purchase.Availability{Country: "CH", Why: purchase.WhyCountryNotServed}, want: map[string]any{"available": false, "card_pays": []any{}, "words": "Cards that buy aren't available yet for your business's country (Switzerland)."}},
		"a country not known yet":   {a: purchase.Availability{Why: purchase.WhyCountryUnknown}, want: map[string]any{"available": false, "card_pays": []any{}, "words": "Cards that buy aren't available for this account yet."}},
		"KIFF couldn't read it":     {err: errors.New("down"), want: map[string]any{"available": false, "card_pays": []any{}, "words": "Cards that buy aren't available for this account yet."}},
	} {
		rig := newMeRig(t, nil, handlers.WithMePurchases(func(context.Context, string) (purchase.Availability, error) { return c.a, c.err }))
		if got := driveGetMe(t, rig)["purchases"]; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if _, ok := driveGetMe(t, newMeRig(t, nil))["purchases"]; ok {
		t.Error("purchases not served: still said")
	}
}

// /v1/me says in which currencies the account's Card may buy by itself, for that account alone, and none where it can't
// have a Card that buys, though it's listed: an assistant that reads it promises no more than KIFF signs.
func TestMe_SaysWhatACardMayBuyByItself(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		pays      func(string) []string
		available bool
		want      []any
	}{
		"its Card may, in euros":        {func(string) []string { return []string{"EUR"} }, true, []any{"EUR"}},
		"another account's may":         {func(tenant string) []string { return map[string][]string{"another": {"EUR"}}[tenant] }, true, []any{}},
		"listed, and it can't have one": {func(string) []string { return []string{"EUR"} }, false, []any{}},
		"nobody's may":                  {nil, true, []any{}},
	} {
		rig := newMeRig(t, nil, handlers.WithMeCardPays(c.pays), handlers.WithMePurchases(func(context.Context, string) (purchase.Availability, error) {
			return purchase.Availability{Available: c.available}, nil
		}))
		p, _ := driveGetMe(t, rig)["purchases"].(map[string]any)
		if got := p["card_pays"]; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// /v1/me's purchases list the account's open card exceptions, the facts with KIFF's words for them: [] when
// there are none, and absent when they couldn't be read, which is never read as none.
func TestMe_ListsTheCardExceptionsInFactsAndWords(t *testing.T) {
	t.Parallel()
	available := handlers.WithMePurchases(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	})
	at := time.Date(2026, 12, 4, 11, 0, 0, 0, time.UTC)
	owner := auth.Identity{Subject: "owner", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{"tenant_owner"}}
	// An agent's runtime key (the rig's own identity) reads none of them, not even "none".
	runtime := newMeRig(t, nil, available, handlers.WithMeCardExceptions(func(context.Context, string) ([]purchase.CardException, error) {
		return []purchase.CardException{{ID: "evt_g", Code: purchase.CaptureNoCase}}, nil
	}, nil))
	if p, _ := driveGetMe(t, runtime)["purchases"].(map[string]any); p["exceptions"] != nil {
		t.Fatalf("a runtime key read them: %v", p["exceptions"])
	}
	for name, c := range map[string]struct {
		x    []purchase.CardException
		err  error
		want any
	}{
		"none": {x: []purchase.CardException{}, want: []any{}},
		"one in another currency": {x: []purchase.CardException{{ID: "evt_g", Code: purchase.CaptureNoCase, Card: purchase.AllCards, Merchant: "GADGETS INC",
			Amount: 4620, Currency: "eur", MerchantAmount: 4990, MerchantCurrency: "usd", At: at}},
			want: []any{map[string]any{"id": "evt_g", "code": "capture_no_case", "card": "*", "merchant": "GADGETS INC", "amount": float64(4620),
				"currency": "EUR", "merchant_amount": float64(4990), "merchant_currency": "USD", "at": "2026-12-04T11:00:00Z", "scale": float64(2),
				"words": map[string]any{"title": "GADGETS INC charged €46.20 on a payment card made for buying, and no purchase goes with it.",
					"line":   "GADGETS INC charged €46.20 on a payment card made for buying, and no purchase goes with it.",
					"paused": "Every taf asks you before every purchase until you let them buy by themselves again.",
					"ask":    "If you don't know what it's for, ask GADGETS INC for the money back.", "resume": "Let them buy by themselves again"}}}},
		"one on a purchase that didn't go through": {x: []purchase.CardException{{ID: "evt_nb", Code: purchase.CaptureAfterEnd, Card: "card_9f2c",
			Case: "pc_nb", Agent: "agt_supplies", Merchant: "PAPETERIE", Amount: 1200, Currency: "eur", At: at}},
			want: []any{map[string]any{"id": "evt_nb", "code": "capture_after_end", "card": "card_9f2c", "case": "pc_nb", "agent": "agt_supplies",
				"merchant": "PAPETERIE", "amount": float64(1200), "currency": "EUR", "at": "2026-12-04T11:00:00Z", "scale": float64(2),
				"words": map[string]any{"title": "PAPETERIE charged €12.00 after a purchase was over", "line": "PAPETERIE charged €12.00 after this purchase was over.",
					"paused": "This taf asks you before every purchase until you let it buy by itself again.",
					"ask":    "If you don't know what it's for, ask PAPETERIE for the money back.", "resume": "Let it buy by itself again"}}}},
		"KIFF couldn't read them": {err: errors.New("down")},
	} {
		rig := newMeRigAs(t, owner, available, handlers.WithMeCardExceptions(func(context.Context, string) ([]purchase.CardException, error) { return c.x, c.err }, nil))
		p, _ := driveGetMe(t, rig)["purchases"].(map[string]any)
		got, ok := p["exceptions"]
		if c.want == nil {
			if ok {
				t.Errorf("%s: said %v", name, got)
			}
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %#v, want %#v", name, got, c.want)
		}
	}
}

// /v1/me gives a session a device signed in the id of KIFF's record of it,
// so the app backend can stop that phone's alerts when the session ends. It
// is never given to a voice call's session, a browser or a key, and nothing
// in /v1/me is the token or its hash.
func TestMe_GivesADevicesSessionItsOwnIDAndNoHash(t *testing.T) {
	t.Parallel()
	rig := newMeRig(t, nil)
	inner := http.NewServeMux()
	handlers.NewMeHandler(tenantStoreWith(t, rig.tenant)).Register(inner)
	phone := auth.Identity{Tenant: rig.tenantID, Subject: "p", Method: auth.MethodDeveloper, DeviceKey: []byte{0x30}, DeviceSessionID: "sess_01PHONE"}
	voice := phone
	voice.SessionPurpose, voice.SessionTaf, voice.SessionAgent = auth.SessionPurposeVoice, "taf-1", "agent-1"
	for name, c := range map[string]struct {
		id   auth.Identity
		want string
	}{
		"a phone's session":        {phone, "sess_01PHONE"},
		"a voice call's session":   {voice, ""},
		"a session with no device": {auth.Identity{Tenant: rig.tenantID, Subject: "p", Method: auth.MethodDeveloper}, ""},
		"a browser":                {auth.Identity{Tenant: rig.tenantID, Subject: "p", Method: auth.MethodSession, DeviceSessionID: "sess_01PHONE"}, ""},
		"a key":                    {auth.Identity{Tenant: rig.tenantID, Subject: "svc", Method: auth.MethodAPIKey, APIKey: true, DeviceSessionID: "sess_01PHONE"}, ""},
	} {
		rec := httptest.NewRecorder()
		withFakeIdentity(inner, c.id).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me", nil))
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
		if id, _ := got["session_id"].(string); id != c.want {
			t.Errorf("%s: session_id=%q, want %q", name, id, c.want)
		}
		var walk func(path string, v any)
		walk = func(path string, v any) {
			switch v := v.(type) {
			case map[string]any:
				for k, x := range v {
					if strings.Contains(strings.ToLower(k), "hash") {
						t.Errorf("%s: /v1/me carries %s.%s", name, path, k)
					}
					walk(path+"."+k, x)
				}
			case []any:
				for _, x := range v {
					walk(path, x)
				}
			}
		}
		walk("", got)
	}
}
