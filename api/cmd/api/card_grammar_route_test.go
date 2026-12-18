package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/contract"
	"github.com/kiff/kiff/pkg/kiff/actor"
)

// KIFF serves its Card grammar to a signed-in caller as the file's exact
// bytes, with the digest of their RFC 8785 form; without a credential it's
// refused like every /v1 route.
func TestCardGrammarRouteServesTheFileAndItsDigest(t *testing.T) {
	t.Parallel()
	resolver := auth.NewMapResolver()
	resolver.Set("dev-user", actor.Actor{ID: "actor-dev-user", Type: actor.TypeHuman, DisplayName: "dev-user", Roles: []string{"admin"}}, "demo-tenant")
	h := buildTestRouter(t, resolver)

	get := func(bearer, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/contract/card-grammar", nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	if rr := get("", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("no credential: %d, want 401", rr.Code)
	}
	rr := get("dev-user", "")
	if rr.Code != http.StatusOK || !bytes.Equal(rr.Body.Bytes(), contract.CardGrammarJSON()) {
		t.Fatalf("got %d; body is the file: %v", rr.Code, bytes.Equal(rr.Body.Bytes(), contract.CardGrammarJSON()))
	}
	c, err := permit.Canonicalize(rr.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(c)
	want := hex.EncodeToString(sum[:])
	if got := rr.Header().Get("KIFF-Grammar-SHA256"); got != want {
		t.Fatalf("digest %q, want %q over the served bytes", got, want)
	}
	if etag := rr.Header().Get("ETag"); etag != `"`+want+`"` {
		t.Fatalf("etag %q", etag)
	} else if again := get("dev-user", etag); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatalf("same etag: %d with %d bytes, want 304 and none", again.Code, again.Body.Len())
	}
}
