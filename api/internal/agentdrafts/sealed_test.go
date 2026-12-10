package agentdrafts

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"
	"time"
)

var updateVector = flag.Bool("update-sealed-claim-vector", false, "rewrite testdata/sealed-claim-v1.json with a new throwaway key")

func throwawayKey(t *testing.T, kid string) (*ecdh.PrivateKey, *ClaimSealKey) {
	t.Helper()
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ParseClaimSealKey(kid + ":" + base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	return priv, k
}

// A sealed claim opens to its secret only for the account, draft and key it names, before its expiry, and not once a
// byte of it changed. Every refusal is the same error.
// Category: authority
// Attack: a view-only device reuses or edits a sealed claim to claim a key it was never meant to
func TestASealedClaimOpensOnlyForWhatItNames(t *testing.T) {
	priv, k := throwawayKey(t, "tc-test")
	exp := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	now := exp.Add(-time.Hour)
	sealed, err := k.Seal("t1", "drf_1", "setup", "kiff_claim_s3cret", exp)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "kiff_claim_s3cret") {
		t.Fatal("the secret shows in the sealed claim")
	}
	if got, err := OpenSealedClaim("tc-test", priv, sealed, "t1", "drf_1", "setup", now); err != nil || got != "kiff_claim_s3cret" {
		t.Fatalf("open: %q %v", got, err)
	}
	again, _ := k.Seal("t1", "drf_1", "setup", "kiff_claim_s3cret", exp)
	if again == sealed {
		t.Fatal("two seals of the same claim are the same: the ephemeral key isn't fresh")
	}

	otherPriv, _ := throwawayKey(t, "tc-test")
	_, otherKID := throwawayKey(t, "tc-next")
	underOther, _ := otherKID.Seal("t1", "drf_1", "setup", "kiff_claim_s3cret", exp)
	kid, b64, _ := strings.Cut(sealed, ".")
	raw, _ := base64.RawURLEncoding.DecodeString(b64)
	flip := func(i int) string {
		b := append([]byte(nil), raw...)
		b[i] ^= 0x01
		return kid + "." + base64.RawURLEncoding.EncodeToString(b)
	}
	refusals := []struct {
		what, kid         string
		priv              *ecdh.PrivateKey
		sealed, tenant, d string
		agent             string
		now               time.Time
	}{
		{"another account", "tc-test", priv, sealed, "t2", "drf_1", "setup", now},
		{"another agent", "tc-test", priv, sealed, "t1", "drf_1", "nora", now},
		{"a swapped draft id", "tc-test", priv, sealed, "t1", "drf_2", "setup", now},
		{"at its expiry", "tc-test", priv, sealed, "t1", "drf_1", "setup", exp},
		{"past its expiry", "tc-test", priv, sealed, "t1", "drf_1", "setup", exp.Add(time.Second)},
		{"a byte flipped in enc", "tc-test", priv, flip(0), "t1", "drf_1", "setup", now},
		{"a byte flipped in the ciphertext", "tc-test", priv, flip(40), "t1", "drf_1", "setup", now},
		{"a byte flipped in the tag", "tc-test", priv, flip(len(raw) - 1), "t1", "drf_1", "setup", now},
		{"another private key", "tc-test", otherPriv, sealed, "t1", "drf_1", "setup", now},
		{"its key id relabelled", "tc-next", priv, "tc-next." + b64, "t1", "drf_1", "setup", now},
		{"sealed under another key id", "tc-test", priv, "tc-test." + strings.SplitN(underOther, ".", 2)[1], "t1", "drf_1", "setup", now},
		{"no key id", "tc-test", priv, b64, "t1", "drf_1", "setup", now},
		{"not base64url", "tc-test", priv, "tc-test.!!", "t1", "drf_1", "setup", now},
		{"cut short", "tc-test", priv, kid + "." + base64.RawURLEncoding.EncodeToString(raw[:31]), "t1", "drf_1", "setup", now},
	}
	for _, c := range refusals {
		if got, err := OpenSealedClaim(c.kid, c.priv, c.sealed, c.tenant, c.d, c.agent, c.now); err != ErrSealedClaim || got != "" {
			t.Errorf("%s: opened %q, %v", c.what, got, err)
		}
	}
}

// KIFF's config names the key as "<kid>:<base64url public key>"; anything else is refused, and nothing is no key.
func TestTheClaimSealKeyReadsOnlyItsForm(t *testing.T) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub := base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
	if k, err := ParseClaimSealKey(""); k != nil || err != nil {
		t.Fatalf("empty: %v %v", k, err)
	}
	if k, err := ParseClaimSealKey("tc-2026-12:" + pub + "="); err != nil || k.KID != "tc-2026-12" {
		t.Fatalf("padded: %v %v", k, err)
	}
	for _, bad := range []string{pub, "tc.1:" + pub, ":" + pub, "tc:" + pub[:20], "tc:not base64", strings.Repeat("k", 65) + ":" + pub} {
		if k, err := ParseClaimSealKey(bad); err == nil {
			t.Errorf("%q read as %v", bad, k)
		}
	}
	var nilKey *ClaimSealKey
	if _, err := nilKey.Seal("t1", "d", "setup", "s", time.Now()); err == nil {
		t.Error("a nil key sealed")
	}
}

// sealedClaimVector is the shared test vector tafs cloud opens with the same throwaway key.
type sealedClaimVector struct {
	Note       string       `json:"note"`
	Suite      string       `json:"suite"`
	Info       string       `json:"info"`
	KID        string       `json:"kid"`
	PrivateKey string       `json:"private_key_b64url"`
	PublicKey  string       `json:"public_key_b64url"`
	Now        string       `json:"now"`
	Open       vectorCase   `json:"open"`
	Refuse     []vectorCase `json:"refuse"`
}

type vectorCase struct {
	What        string `json:"what"`
	Sealed      string `json:"sealed_claim"`
	TenantID    string `json:"tenant_id"`
	DraftID     string `json:"draft_id"`
	AgentID     string `json:"agent_id"`
	ClaimSecret string `json:"claim_secret,omitempty"`
}

// The shared vector opens as it says: its open case gives its secret, and each refusal is refused. Run with
// -update-sealed-claim-vector to make a new one with a new throwaway key.
func TestTheSharedSealedClaimVector(t *testing.T) {
	const path = "testdata/sealed-claim-v1.json"
	if *updateVector {
		writeVector(t, path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v sealedClaimVector
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	pb, err := base64.RawURLEncoding.DecodeString(v.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := ecdh.X25519().NewPrivateKey(pb)
	if err != nil {
		t.Fatal(err)
	}
	if base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()) != v.PublicKey {
		t.Fatal("the vector's public key isn't its private key's")
	}
	if _, err := ParseClaimSealKey(v.KID + ":" + v.PublicKey); err != nil {
		t.Fatal(err)
	}
	if v.Info != SealedClaimInfo+v.KID {
		t.Fatalf("info %q, want %q", v.Info, SealedClaimInfo+v.KID)
	}
	now, err := time.Parse(time.RFC3339, v.Now)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := OpenSealedClaim(v.KID, priv, v.Open.Sealed, v.Open.TenantID, v.Open.DraftID, v.Open.AgentID, now); err != nil || got != v.Open.ClaimSecret {
		t.Fatalf("open case: %q %v", got, err)
	}
	if len(v.Refuse) < 5 {
		t.Fatalf("%d refusal cases", len(v.Refuse))
	}
	for _, c := range v.Refuse {
		if got, err := OpenSealedClaim(v.KID, priv, c.Sealed, c.TenantID, c.DraftID, c.AgentID, now); err == nil {
			t.Errorf("%s: opened %q", c.What, got)
		}
	}
}

func writeVector(t *testing.T, path string) {
	t.Helper()
	const kid = "tc-vector-1"
	priv, k := throwawayKey(t, kid)
	now := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	exp := now.Add(24 * time.Hour)
	seal := func(tenant, draft string, at time.Time) string {
		s, err := k.Seal(tenant, draft, "setup", "kiff_claim_vector_secret", at)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	good := seal("t_vector", "drf_vector", exp)
	_, b64, _ := strings.Cut(good, ".")
	raw, _ := base64.RawURLEncoding.DecodeString(b64)
	raw[len(raw)-1] ^= 0x01
	_, other := throwawayKey(t, kid)
	v := sealedClaimVector{
		Note:       "Throwaway key, for tests only. Made by KIFF's TestTheSharedSealedClaimVector -update-sealed-claim-vector.",
		Suite:      "HPKE RFC 9180 base mode: DHKEM(X25519, HKDF-SHA256) 0x0020, HKDF-SHA256 0x0001, AES-256-GCM 0x0002",
		Info:       SealedClaimInfo + kid,
		KID:        kid,
		PrivateKey: base64.RawURLEncoding.EncodeToString(priv.Bytes()),
		PublicKey:  base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		Now:        now.Format(time.RFC3339),
		Open:       vectorCase{What: "opens", Sealed: good, TenantID: "t_vector", DraftID: "drf_vector", AgentID: "setup", ClaimSecret: "kiff_claim_vector_secret"},
		Refuse: []vectorCase{
			{What: "another account", Sealed: good, TenantID: "t_other", DraftID: "drf_vector", AgentID: "setup"},
			{What: "another agent", Sealed: good, TenantID: "t_vector", DraftID: "drf_vector", AgentID: "nora"},
			{What: "a swapped draft id", Sealed: good, TenantID: "t_vector", DraftID: "drf_other", AgentID: "setup"},
			{What: "expired", Sealed: seal("t_vector", "drf_vector", now.Add(-time.Second)), TenantID: "t_vector", DraftID: "drf_vector", AgentID: "setup"},
			{What: "a flipped byte", Sealed: kid + "." + base64.RawURLEncoding.EncodeToString(raw), TenantID: "t_vector", DraftID: "drf_vector", AgentID: "setup"},
			{What: "sealed to another key under the same key id", Sealed: mustSeal(t, other, exp), TenantID: "t_vector", DraftID: "drf_vector", AgentID: "setup"},
			{What: "another key id", Sealed: "tc-vector-2." + b64, TenantID: "t_vector", DraftID: "drf_vector", AgentID: "setup"},
		},
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll("testdata", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustSeal(t *testing.T, k *ClaimSealKey, exp time.Time) string {
	t.Helper()
	s, err := k.Seal("t_vector", "drf_vector", "setup", "kiff_claim_vector_secret", exp)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
