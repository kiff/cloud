package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
	jose "github.com/go-jose/go-jose/v4"
	josejwt "github.com/go-jose/go-jose/v4/jwt"
)

// Real tokens, signed as Clerk signs them, through clerkVerifier.Verify and
// the SDK's jwt.Verify under it, with the key set served by fetch as Clerk's
// JSON. The verifier's other tests stop at key(), and ClerkSessions' tests
// use a fake verifier; these check the signature itself.

const testIssuer = "https://clerk.example.test"

// published is Clerk's key set as its JSON reads, parsed the way a fetch
// parses it.
func published(t *testing.T, keys map[string]crypto.PublicKey) *clerk.JSONWebKeySet {
	t.Helper()
	set := jose.JSONWebKeySet{}
	for kid, pub := range keys {
		alg := jose.RS256
		if _, ok := pub.(*ecdsa.PublicKey); ok {
			alg = jose.ES256
		}
		set.Keys = append(set.Keys, jose.JSONWebKey{Key: pub, KeyID: kid, Algorithm: string(alg), Use: "sig"})
	}
	raw, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	out := &clerk.JSONWebKeySet{}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
	return out
}

func sign(t *testing.T, key crypto.Signer, alg jose.SignatureAlgorithm, kid string, exp time.Time) string {
	t.Helper()
	opts := (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", kid)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: key}, opts)
	if err != nil {
		t.Fatal(err)
	}
	claims := josejwt.Claims{
		Subject:  "user_test",
		Issuer:   testIssuer,
		IssuedAt: josejwt.NewNumericDate(issued(exp)),
		Expiry:   josejwt.NewNumericDate(exp),
	}
	token, err := josejwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func verifierServing(set *clerk.JSONWebKeySet) *clerkVerifier {
	v := newClerkVerifier()
	v.fetch = func(context.Context) (*clerk.JSONWebKeySet, error) { return set, nil }
	return v
}

func TestClerkVerifier_ChecksTheRealSignature(t *testing.T) {
	t.Parallel()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherRSA, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	set := published(t, map[string]crypto.PublicKey{"kid-rsa": rsaKey.Public(), "kid-ec": ecKey.Public()})
	ctx := context.Background()
	soon := time.Now().Add(5 * time.Minute)

	for name, token := range map[string]string{
		"RS256, Clerk's key": sign(t, rsaKey, jose.RS256, "kid-rsa", soon),
		"ES256, Clerk's key": sign(t, ecKey, jose.ES256, "kid-ec", soon),
	} {
		claims, err := verifierServing(set).Verify(ctx, token)
		if err != nil || claims == nil || claims.Subject != "user_test" {
			t.Errorf("%s: claims %v, err %v, want it accepted", name, claims, err)
		}
	}

	refused := map[string]string{
		"another key under Clerk's kid":       sign(t, otherRSA, jose.RS256, "kid-rsa", soon),
		"expired":                             sign(t, rsaKey, jose.RS256, "kid-rsa", time.Now().Add(-10*time.Minute)),
		"ES256 under the RSA key's kid":       sign(t, ecKey, jose.ES256, "kid-rsa", soon),
		"RS256 under the EC key's kid":        sign(t, rsaKey, jose.RS256, "kid-ec", soon),
		"HS256 keyed with the RSA public key": hmacWithPublicKey(t, &rsaKey.PublicKey, "kid-rsa", soon),
		"a kid Clerk doesn't publish":         sign(t, rsaKey, jose.RS256, "kid-unknown", soon),
		"alg none, unsigned":                  unsigned(t, "kid-rsa", soon),
	}
	for name, token := range refused {
		if claims, err := verifierServing(set).Verify(ctx, token); err == nil {
			t.Errorf("%s: accepted (subject %q), want it refused", name, claims.Subject)
		}
	}

	// A token whose signature was changed after signing.
	good := sign(t, rsaKey, jose.RS256, "kid-rsa", soon)
	parts := strings.Split(good, ".")
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sig[0] ^= 0xff
	tampered := parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(sig)
	if _, err := verifierServing(set).Verify(ctx, tampered); err == nil {
		t.Error("a token with a changed signature: accepted, want it refused")
	}
}

// hmacWithPublicKey is the old algorithm-confusion token: HS256, keyed with
// the bytes of the RSA public key a verifier holds.
func hmacWithPublicKey(t *testing.T, pub *rsa.PublicKey, kid string, exp time.Time) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	header, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT", "kid": kid})
	payload, _ := json.Marshal(map[string]any{"sub": "user_test", "iss": testIssuer, "exp": exp.Unix(), "iat": issued(exp).Unix()})
	in := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, der)
	mac.Write([]byte(in))
	return in + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// issued is when a token expiring at exp was issued: a minute before now or
// before exp, whichever is earlier.
func issued(exp time.Time) time.Time {
	if now := time.Now(); now.Before(exp) {
		return now.Add(-time.Minute)
	}
	return exp.Add(-time.Minute)
}

// unsigned is a token with alg "none" and an empty signature.
func unsigned(t *testing.T, kid string, exp time.Time) string {
	t.Helper()
	header, _ := json.Marshal(map[string]string{"alg": "none", "typ": "JWT", "kid": kid})
	payload, _ := json.Marshal(map[string]any{"sub": "user_test", "iss": testIssuer, "exp": exp.Unix(), "iat": issued(exp).Unix()})
	return base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload) + "."
}
