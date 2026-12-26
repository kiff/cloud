package e2e

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
)

// The owner issues a Card from the tafs app on their phone, signed with its
// approval key behind the fingerprint: a Card that opens money or what can't
// be undone, or one beside a Card in force, is refused from a session with no
// device (critical_key_required). issueCard issues one the same way: from
// the owner's phone, a device sign-in bound to its key and approved once in
// the owner's browser session, signed with its approval key. One phone per
// owner and API, made on first use.
func issueCard(t *testing.T, api, owner, tenantID string, card any) (int, map[string]any) {
	t.Helper()
	return approved(t, api, owner, tenantID, "/v1/me/mandates", card)
}

// approved sends sent to path from the owner's phone, signed with its approval key.
func approved(t *testing.T, api, owner, tenantID, path string, sent any) (int, map[string]any) {
	t.Helper()
	p := ownerPhoneOf(t, api, owner)
	body, err := json.Marshal(sent)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(api + path)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Format(time.RFC3339)
	digest := sha256.Sum256(auth.RequestMessage(tenantID, http.MethodPost, u.RequestURI(), body, at))
	sig, err := ecdsa.SignASN1(rand.Reader, p.approval, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, u.String(), bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.DeviceSignatureHeader, "t="+at+",v1="+base64.StdEncoding.EncodeToString(sig))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	if out == nil {
		out = map[string]any{"raw": string(b)}
	}
	return resp.StatusCode, out
}

type ownerPhone struct {
	token    string
	approval *ecdsa.PrivateKey
}

var (
	phonesMu sync.Mutex
	phones   = map[string]*ownerPhone{}
)

func ownerPhoneOf(t *testing.T, api, owner string) *ownerPhone {
	t.Helper()
	phonesMu.Lock()
	defer phonesMu.Unlock()
	if p, ok := phones[api+" "+owner]; ok {
		return p
	}
	deviceKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	devicePub, _ := x509.MarshalPKIXPublicKey(&deviceKey.PublicKey)
	approvalKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	approvalPub, _ := x509.MarshalPKIXPublicKey(&approvalKey.PublicKey)
	code, started := call(t, http.MethodPost, api+"/v1/auth/device/start", "", map[string]any{"public_key": base64.StdEncoding.EncodeToString(devicePub),
		"approval_public_key": base64.StdEncoding.EncodeToString(approvalPub), "device_name": "E2E owner's phone", "platform": "ios", "kind": "iphone"})
	if code != http.StatusOK {
		t.Fatalf("the owner's phone, device start: %d %v", code, started)
	}
	if code, out := call(t, http.MethodPost, api+"/v1/auth/device/approve", owner, map[string]any{"user_code": started["user_code"]}); code != http.StatusOK {
		t.Fatalf("the owner's phone, approved in the browser: %d %v", code, out)
	}
	code, tok := call(t, http.MethodPost, api+"/v1/auth/device/token", "", map[string]any{"device_code": started["device_code"]})
	token, _ := tok["access_token"].(string)
	if code != http.StatusOK || token == "" {
		t.Fatalf("the owner's phone, device token: %d %v", code, tok)
	}
	p := &ownerPhone{token: token, approval: approvalKey}
	phones[api+" "+owner] = p
	return p
}
