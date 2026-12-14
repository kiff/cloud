package handlers_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/tenant"
)

// signedExportRig is the whole account's export behind the route policy, as
// the API serves it, for a device session: a phone, or a desktop that
// approves nothing. The device key signs each request.
type signedExportRig struct {
	policed http.Handler
	tenant  string
	key     *ecdsa.PrivateKey
	der     []byte
	at      time.Time
}

func newSignedExportRig(t *testing.T) *signedExportRig {
	t.Helper()
	tenants := tenant.NewMemoryStore()
	tnt := tenant.Tenant{ID: tenant.NewID(), Slug: "tenant-signed-export", DisplayName: "Signed Export", Status: tenant.StatusActive}
	if err := tenants.Create(context.Background(), tnt); err != nil {
		t.Fatal(err)
	}
	inner := http.NewServeMux()
	handlers.NewAccountHandler(tenants, auth.NewMemoryAPIKeyStore(), nil).Register(inner)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return &signedExportRig{policed: auth.DefaultRoutePolicy().Wrap(inner), tenant: tnt.ID, key: key, der: der, at: time.Now()}
}

// device is a session on a device holding the rig's key, with role's rights.
func (r *signedExportRig) device(role membership.Role) auth.Identity {
	return auth.Identity{Subject: "user-export", Tenant: r.tenant, Method: auth.MethodDeveloper,
		Roles: membership.IdentityRoles(role), MemberRole: role, DeviceKey: r.der, DeviceSessionID: "sess-device"}
}

// sign is a KIFF-Device-Signature over method and path, a second after the
// last one, so no two are the same signed request.
func (r *signedExportRig) sign(t *testing.T, method, path string) string {
	t.Helper()
	r.at = r.at.Add(time.Second)
	ts := r.at.UTC().Format(time.RFC3339)
	digest := sha256.Sum256(auth.RequestMessage(r.tenant, method, path, nil, ts))
	sig, err := ecdsa.SignASN1(rand.Reader, r.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return "t=" + ts + ",v1=" + base64.StdEncoding.EncodeToString(sig)
}

func (r *signedExportRig) get(id auth.Identity, path, signature string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if signature != "" {
		req.Header.Set(auth.DeviceSignatureHeader, signature)
	}
	rec := httptest.NewRecorder()
	withFakeIdentity(r.policed, id).ServeHTTP(rec, req)
	return rec
}

// From a device, the whole account's export needs the device key's signature:
// the session's token alone exports nothing, whoever holds it.
func TestADevicesUnsignedWholeExportIsRefused(t *testing.T) {
	t.Parallel()
	r := newSignedExportRig(t)
	rec := r.get(r.device(membership.RoleAdmin), "/v1/me/export", "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "signature_required") {
		t.Fatalf("unsigned export from a device: %d %s", rec.Code, rec.Body.String())
	}
}

// Signed, an admin's device gets the export. The route keeps its own rule:
// a member without account.export is refused, signed or not.
func TestASignedWholeExportStillNeedsTheExportRight(t *testing.T) {
	t.Parallel()
	r := newSignedExportRig(t)
	if rec := r.get(r.device(membership.RoleAdmin), "/v1/me/export", r.sign(t, http.MethodGet, "/v1/me/export")); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), r.tenant) {
		t.Fatalf("signed export by an admin: %d %s", rec.Code, rec.Body.String())
	}
	for _, role := range []membership.Role{membership.RoleEditor, membership.RoleApprover, membership.RoleViewer} {
		if rec := r.get(r.device(role), "/v1/me/export", r.sign(t, http.MethodGet, "/v1/me/export")); rec.Code != http.StatusForbidden {
			t.Errorf("signed export by %s, who can't export: %d %s", role, rec.Code, rec.Body.String())
		}
	}
}

// A signed export is made once: the same signature sent again is refused.
func TestASignedWholeExportIsMadeOnce(t *testing.T) {
	t.Parallel()
	r := newSignedExportRig(t)
	admin, sig := r.device(membership.RoleAdmin), r.sign(t, http.MethodGet, "/v1/me/export")
	if rec := r.get(admin, "/v1/me/export", sig); rec.Code != http.StatusOK {
		t.Fatalf("first: %d %s", rec.Code, rec.Body.String())
	}
	if rec := r.get(admin, "/v1/me/export", sig); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "signature_replayed") {
		t.Fatalf("the same signature again: %d %s", rec.Code, rec.Body.String())
	}
}

// The signature binds the path: one made for the person's own part doesn't
// open the whole account's.
func TestASignatureForTheOwnPartDoesntOpenTheWholeExport(t *testing.T) {
	t.Parallel()
	r := newSignedExportRig(t)
	rec := r.get(r.device(membership.RoleAdmin), "/v1/me/export", r.sign(t, http.MethodGet, "/v1/me/export/mine"))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "signature_required") {
		t.Fatalf("own part's signature on the whole export: %d %s", rec.Code, rec.Body.String())
	}
}

// A desktop that approves nothing (the desktop client contract, §2.6) may
// still export, signed, when its person is an admin: exporting approves
// nothing. Unsigned, it's refused as from any device.
func TestAViewOnlyDesktopExportsSignedOnly(t *testing.T) {
	t.Parallel()
	r := newSignedExportRig(t)
	for name, desktop := range map[string]auth.Identity{
		"view only": func() auth.Identity {
			id := r.device(membership.RoleAdmin)
			id.ApprovalMode = auth.ApprovalModeView
			return id
		}(),
		"software key": func() auth.Identity {
			id := r.device(membership.RoleAdmin)
			id.KeyStore = auth.KeyStoreSoftware
			return id
		}(),
	} {
		if !desktop.ViewOnly() {
			t.Fatalf("%s: the rig's desktop isn't view-only", name)
		}
		if rec := r.get(desktop, "/v1/me/export", ""); rec.Code != http.StatusForbidden {
			t.Errorf("%s, unsigned: %d %s", name, rec.Code, rec.Body.String())
		}
		if rec := r.get(desktop, "/v1/me/export", r.sign(t, http.MethodGet, "/v1/me/export")); rec.Code != http.StatusOK {
			t.Errorf("%s, signed: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}
