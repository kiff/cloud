package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
)

// countingProvider counts the session tokens that reached it.
type countingProvider struct{ calls int }

func (p *countingProvider) VerifySession(context.Context, string) (Identity, error) {
	p.calls++
	return Identity{}, ErrInvalidToken
}

// A bearer longer than any real token is refused before anything decodes
// it, of any kind: every bearer is read before sign-in.
func TestABearerPastTheCapIsNeverDecoded(t *testing.T) {
	p := &countingProvider{}
	mw := NewMiddleware(p, NewMemoryAPIKeyStore(), NewMapResolver(), WithClock(fixedClock(time.Now())))
	h := mw.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("a refused bearer reached the route") }))
	for _, token := range []string{
		strings.Repeat("a", MaxBearerLength+1),
		"eyJ" + strings.Repeat("a", MaxBearerLength),
		APIKeyPrefix + strings.Repeat("a", MaxBearerLength),
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("a %d-byte bearer: %d", len(token), rec.Code)
		}
	}
	if p.calls != 0 {
		t.Fatalf("%d over-long session tokens reached the verifier", p.calls)
	}
	// At the cap, a token still reaches the verifier.
	req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("a", MaxBearerLength))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if p.calls != 1 {
		t.Fatalf("a token at the cap: %d calls, want 1", p.calls)
	}
	// ClerkSessions refuses one past the cap before its verifier is asked.
	v := &countingVerifier{}
	if _, err := NewClerkSessionsWithVerifier(v).VerifyToken(context.Background(), strings.Repeat("a", MaxBearerLength+1)); err == nil || v.calls != 0 {
		t.Fatalf("ClerkSessions with an over-long token: err %v, %d verifier calls", err, v.calls)
	}
}

// countingVerifier counts the tokens a ClerkSessions passed to it.
type countingVerifier struct{ calls int }

func (v *countingVerifier) Verify(context.Context, string) (*clerk.SessionClaims, error) {
	v.calls++
	return nil, ErrInvalidToken
}
