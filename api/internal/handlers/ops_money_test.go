package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
)

// opsKey is a money operator's account passkey in a browser on app.kiff.dev:
// it approves one /ops request at a time, as navigator.credentials.get does.
type opsKey struct {
	key     *ecdsa.PrivateKey
	cred    []byte
	tenant  string
	subject string
	count   uint32
	store   *auth.MemoryPasskeyStore
	used    *auth.MemorySignedRequests
	mu      sync.Mutex
}

func newOpsKey(t *testing.T) *opsKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	o := &opsKey{key: k, cred: []byte("ops-cred-1"), tenant: "t_ops", subject: opsSubject, store: auth.NewMemoryPasskeyStore(), used: auth.NewMemorySignedRequests()}
	if err := o.store.Insert(context.Background(), auth.StoredPasskey{Passkey: auth.Passkey{ID: o.cred, Tenant: o.tenant, PublicKey: der},
		Subject: o.subject, KeyID: "pk_ops", Name: "Mac"}); err != nil {
		t.Fatal(err)
	}
	return o
}

// moneyOps is one money operator per top-level test, shared by its fixture
// and its posts (a plan change, a store billing reset): pass its option to
// the handler, and post with its post. Each test has its own key, so tests
// running in parallel never sign out of order under one sign count.
var moneyOps struct {
	mu   sync.Mutex
	keys map[string]*opsKey
}

func testMoneyOps(t *testing.T) *opsKey {
	name, _, _ := strings.Cut(t.Name(), "/")
	moneyOps.mu.Lock()
	defer moneyOps.mu.Unlock()
	if moneyOps.keys == nil {
		moneyOps.keys = map[string]*opsKey{}
	}
	if k := moneyOps.keys[name]; k != nil {
		return k
	}
	k := newOpsKey(t)
	moneyOps.keys[name] = k
	return k
}

// option is the money gate for this operator.
func (o *opsKey) option() OpsOption {
	return WithOpsMoney([]string{o.subject}, o.store, o.used, auth.OpsRelyingParty)
}

// header approves method uri with body, signed at at, on origin.
func (o *opsKey) header(t *testing.T, method, uri string, body []byte, at time.Time, origin string) string {
	t.Helper()
	sum := sha256.Sum256(body)
	signedAt := at.UTC().Format(time.RFC3339)
	m := strings.Join([]string{"kiff.request.v1", o.tenant, method, uri, hex.EncodeToString(sum[:]), signedAt}, "\n")
	digest := sha256.Sum256([]byte(m))
	e := base64.RawURLEncoding.EncodeToString
	client, _ := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": e(digest[:]), "origin": origin, "crossOrigin": false})
	rp := sha256.Sum256([]byte("kiff.dev"))
	o.mu.Lock()
	o.count++
	count := o.count
	o.mu.Unlock()
	authData := binary.BigEndian.AppendUint32(append(append([]byte(nil), rp[:]...), 0x05), count)
	ch := sha256.Sum256(client)
	signed := sha256.Sum256(append(append([]byte(nil), authData...), ch[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, o.key, signed[:])
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(auth.Assertion{CredentialID: e(o.cred), ClientDataJSON: e(client), AuthenticatorData: e(authData), Signature: e(sig)})
	return "t=" + signedAt + ",a=" + e(a)
}

// request is a POST to path as this operator, approved with header.
func (o *opsKey) request(path, body, header string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{Tenant: o.tenant, Subject: o.subject, Method: auth.MethodSession}))
	if header != "" {
		req.Header.Set(auth.PasskeyAssertionHeader, header)
	}
	return req
}

// post is a POST to path as this operator, approved with their passkey now.
func (o *opsKey) post(t *testing.T, mux *http.ServeMux, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, o.request(path, body, o.header(t, http.MethodPost, path, []byte(body), time.Now(), "https://app.kiff.dev")))
	return rec
}

type httptestRecorder = httptest.ResponseRecorder

func newRecorder() *httptest.ResponseRecorder { return httptest.NewRecorder() }

// doOpsAs is a GET to path as subject.
func doOpsAs(mux *http.ServeMux, path, subject string) *httptest.ResponseRecorder {
	return doOps(mux, path, subject)
}
