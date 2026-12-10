package agentdrafts

import (
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// A sealed claim hands a draft's claim secret to tafs cloud through a device
// that may not hold it: a view-only session starts Coach (Setup's first
// no_tools draft), and only tafs cloud, which holds the private key, can read
// the secret and claim the draft's key.
//
// The seal is HPKE (RFC 9180), base mode, with a fresh ephemeral key on every
// seal: KEM DHKEM(X25519, HKDF-SHA256) 0x0020, KDF HKDF-SHA256 0x0001, AEAD
// AES-256-GCM 0x0002. The info string is SealedClaimInfo followed by the key
// id, so a blob opened under another key id fails. The plaintext is the JSON
// object SealedClaimBody: it names the account, the draft, its agent (Setup)
// and an expiry no later than the draft's, and the opener checks all four.
//
// On the wire a sealed claim is "<kid>.<b64>", where b64 is base64url without
// padding of enc (32 bytes) followed by the ciphertext.
const SealedClaimInfo = "kiff/sealed-claim/v1 "

// kidPattern keeps the key id free of the "." that ends it.
var kidPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// SealedClaimBody is what a sealed claim holds.
type SealedClaimBody struct {
	V           int    `json:"v"`
	KID         string `json:"kid"`
	TenantID    string `json:"tenant_id"`
	DraftID     string `json:"draft_id"`
	AgentID     string `json:"agent_id"`
	ClaimSecret string `json:"claim_secret"`
	// ExpiresAt is RFC 3339 in UTC, to the second.
	ExpiresAt string `json:"expires_at"`
}

// The suite's KEM is DHKEM(X25519, HKDF-SHA256): the key type ParseClaimSealKey
// and OpenSealedClaim take.
var (
	suiteKDF  = hpke.HKDFSHA256()
	suiteAEAD = hpke.AES256GCM()
)

// ClaimSealKey is tafs cloud's public key, as KIFF's config names it.
type ClaimSealKey struct {
	KID string
	pub hpke.PublicKey
}

// ParseClaimSealKey reads "<kid>:<base64url of the 32-byte X25519 public
// key>" (padding optional). An empty string is no key: nil, nil.
func ParseClaimSealKey(s string) (*ClaimSealKey, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	kid, b64, ok := strings.Cut(s, ":")
	if !ok || !kidPattern.MatchString(kid) {
		return nil, errors.New("sealed claim key: want <kid>:<base64url public key>, kid of letters, digits, _ and -")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(b64, "="))
	if err != nil {
		return nil, fmt.Errorf("sealed claim key: %w", err)
	}
	ek, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil {
		return nil, fmt.Errorf("sealed claim key: %w", err)
	}
	pub, err := hpke.NewDHKEMPublicKey(ek)
	if err != nil {
		return nil, fmt.Errorf("sealed claim key: %w", err)
	}
	return &ClaimSealKey{KID: kid, pub: pub}, nil
}

// Seal seals a draft's claim secret for tafs cloud.
func (k *ClaimSealKey) Seal(tenantID, draftID, agentID, secret string, expires time.Time) (string, error) {
	if k == nil || secret == "" || tenantID == "" || draftID == "" || agentID == "" {
		return "", errors.New("sealed claim: nothing to seal")
	}
	body, err := json.Marshal(SealedClaimBody{V: 1, KID: k.KID, TenantID: tenantID, DraftID: draftID,
		AgentID: agentID, ClaimSecret: secret, ExpiresAt: expires.UTC().Truncate(time.Second).Format(time.RFC3339)})
	if err != nil {
		return "", err
	}
	ct, err := hpke.Seal(k.pub, suiteKDF, suiteAEAD, []byte(SealedClaimInfo+k.KID), body)
	if err != nil {
		return "", err
	}
	return k.KID + "." + base64.RawURLEncoding.EncodeToString(ct), nil
}

// ErrSealedClaim is every refusal OpenSealedClaim gives: which check failed
// is not told to the sender.
var ErrSealedClaim = errors.New("sealed claim refused")

// OpenSealedClaim is the opener's side, as tafs cloud does it: it returns the
// claim secret only for this account and draft, before the expiry, under the
// named key, for the named agent. KIFF never opens one; it is here for the tests and the shared
// vector.
func OpenSealedClaim(kid string, priv *ecdh.PrivateKey, sealed, tenantID, draftID, agentID string, now time.Time) (string, error) {
	gotKID, b64, ok := strings.Cut(sealed, ".")
	if !ok || gotKID != kid {
		return "", ErrSealedClaim
	}
	ct, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		return "", ErrSealedClaim
	}
	k, err := hpke.NewDHKEMPrivateKey(priv)
	if err != nil {
		return "", ErrSealedClaim
	}
	plain, err := hpke.Open(k, suiteKDF, suiteAEAD, []byte(SealedClaimInfo+kid), ct)
	if err != nil {
		return "", ErrSealedClaim
	}
	var b SealedClaimBody
	if json.Unmarshal(plain, &b) != nil || b.V != 1 || b.KID != kid || b.ClaimSecret == "" {
		return "", ErrSealedClaim
	}
	exp, err := time.Parse(time.RFC3339, b.ExpiresAt)
	if err != nil || !now.Before(exp) || b.TenantID != tenantID || b.DraftID != draftID || b.AgentID != agentID {
		return "", ErrSealedClaim
	}
	return b.ClaimSecret, nil
}
