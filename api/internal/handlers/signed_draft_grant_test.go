package handlers_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/membership"
)

// Invariant: the grant a signed batch earns submits that batch's draft once,
// only as the bytes the device signed, and as the key that signed them: the
// approval key's signature counts as one, the device key's as the device
// key's. A tap inside an approval window earns no draft.
// Category: authority
// Attack: other bytes under the grant, the grant twice, another session's grant, a grant earned by another request, a window's tap
// Refused: 403 for other bytes (the grant unspent), another session, another request or a window; 409 for a second use
func TestABatchsGrantSubmitsItsOwnSignedDraftOnce(t *testing.T) {
	t.Parallel()
	made := auth.NewMemorySignedRequests()
	mux := http.NewServeMux()
	handlers.NewDeviceSignatureHandler(made).Register(mux)
	type seen struct {
		with   auth.SignedWith
		signed bool
		body   []byte
	}
	var got []seen
	mux.HandleFunc("POST /v1/me/agent-drafts/signed", func(w http.ResponseWriter, r *http.Request) {
		with, signed := auth.SignedWithFrom(r.Context())
		b, _ := io.ReadAll(r.Body)
		got = append(got, seen{with, signed, b})
		w.WriteHeader(http.StatusCreated)
	})
	policed := auth.DefaultRoutePolicy().WithSignedRequests(made).Wrap(mux)
	deviceKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	approvalKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	deviceDER, _ := x509.MarshalPKIXPublicKey(&deviceKey.PublicKey)
	approvalDER, _ := x509.MarshalPKIXPublicKey(&approvalKey.PublicKey)
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: deviceDER, DeviceSessionID: "sess-phone", ApprovalKey: approvalDER}
	call := func(id auth.Identity, path, grant string, body []byte) (int, []byte) {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		if grant != "" {
			req.Header.Set(auth.DeviceGrantHeader, grant)
		}
		rec := httptest.NewRecorder()
		withFakeIdentity(policed, id).ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	// grant asks KIFF about body, signed for uri by key (inside window when
	// one is named), as the gateway does, and answers the grant.
	n := 0
	grant := func(key *ecdsa.PrivateKey, uri, window string, body []byte) string {
		t.Helper()
		n++
		ts := time.Now().Add(time.Duration(n) * time.Second).UTC().Format(time.RFC3339)
		digest := sha256.Sum256(auth.RequestMessageWindow("tenant-1", http.MethodPost, uri, body, ts, window))
		sig, _ := ecdsa.SignASN1(rand.Reader, key, digest[:])
		header := "t=" + ts + ",v1=" + base64.StdEncoding.EncodeToString(sig)
		if window != "" {
			header = "t=" + ts + ",v2=" + base64.StdEncoding.EncodeToString(sig) + ",w=" + window

		}
		sum := sha256.Sum256(body)
		ask, _ := json.Marshal(map[string]string{"method": http.MethodPost, "uri": uri, "body_sha256": hex.EncodeToString(sum[:]), "signature": header})
		code, raw := call(phone, "/v1/me/device-signature", "", ask)
		var out struct {
			Grant string `json:"grant"`
		}
		if code != http.StatusOK || json.Unmarshal(raw, &out) != nil || out.Grant == "" {
			t.Fatalf("device-signature: %d %s", code, raw)
		}
		return out.Grant
	}
	batch := []byte(`{"connections": [], "draft": {"agent_id": "rae", "cards": []}, "notice": {"v": 2, "digest": "` + hex.EncodeToString(make([]byte, 32)) + `"}}`)

	// The approval key's batch: other bytes are refused and spend nothing,
	// the signed bytes are admitted once, as the approval key's.
	g := grant(approvalKey, "/v1/connections/batch", "", batch)
	if c, _ := call(phone, "/v1/me/agent-drafts/signed", g, bytes.Replace(batch, []byte(`"rae"`), []byte(`"sam"`), 1)); c != http.StatusForbidden {
		t.Fatalf("other bytes under the grant: %d", c)
	}
	other := phone
	other.DeviceSessionID = "sess-other"
	if c, _ := call(other, "/v1/me/agent-drafts/signed", g, batch); c != http.StatusForbidden {
		t.Fatalf("another session's grant: %d", c)
	}
	if c, raw := call(phone, "/v1/me/agent-drafts/signed", g, batch); c != http.StatusCreated {
		t.Fatalf("the signed bytes: %d %s", c, raw)
	}
	if len(got) != 1 || !got[0].signed || !got[0].with.Critical() || !bytes.Equal(got[0].body, batch) {
		t.Fatalf("the handler saw %+v", got)
	}
	if c, _ := call(phone, "/v1/me/agent-drafts/signed", g, batch); c != http.StatusConflict {
		t.Fatalf("a second draft under the same grant: %d", c)
	}

	// The device key's batch counts as the device key's, never the approval key's.
	g = grant(deviceKey, "/v1/connections/batch", "", batch)
	if c, _ := call(phone, "/v1/me/agent-drafts/signed", g, batch); c != http.StatusCreated || len(got) != 2 || got[1].with.Key != auth.KeyDevice || got[1].with.Window != "" {
		t.Fatalf("device key: %d %+v", c, got)
	}

	// A grant earned by another request, or by a window's tap, submits no draft.
	g = grant(approvalKey, "/v1/connections", "", batch)
	if c, _ := call(phone, "/v1/me/agent-drafts/signed", g, batch); c != http.StatusForbidden {
		t.Fatalf("a grant for another request: %d", c)
	}
	g = grant(deviceKey, "/v1/connections/batch", "win_abcdefghijklmnopqrstuvwxyz", batch)
	if c, _ := call(phone, "/v1/me/agent-drafts/signed", g, batch); c != http.StatusForbidden {
		t.Fatalf("a window's tap: %d", c)
	}
	if len(got) != 2 {
		t.Fatalf("refused drafts reached the handler: %d", len(got))
	}
}
