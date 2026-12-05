// Package gatewaysig signs what KIFF's gateway sends the API to decide a
// call, so the API can tell the gateway's own calls from anyone else's.
//
// The gateway decides each call with the agent's own credential, and adds
// facts only it can know (the tool's class, whether its owner asks each
// call, the unit it read). An agent holding that credential could send the
// same request itself, with facts of its choosing. A signature over the
// exact body, made with a key only the gateway holds, closes that: the API
// reads those facts only from a body the gateway signed, and refuses a
// gateway call that isn't signed.
//
// What is signed: the API route, the time it was signed, the SHA-256 of the
// credential the call is sent with (its Authorization header), and the
// body's SHA-256, nothing parsed. The body and the header reach the API byte
// for byte, so no canonical form is needed on either side. The credential
// binds the signature to the caller it was made for: a signed body sent
// under another credential doesn't verify.
package gatewaysig

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Header carries the signature: "kid=<id>,t=<unix seconds>,sig=<base64url>".
const Header = "Kiff-Gateway-Signature"

// The routes the gateway signs for.
const (
	RouteDecide = "POST /v1/proposals/decide"
	RouteTrial  = "POST /v1/gateway/trial"
)

// MaxAge is how old a signature may be; MaxAhead how far ahead of the API's
// clock its time may be.
const (
	MaxAge   = 5 * time.Minute
	MaxAhead = time.Minute
)

// Key is the gateway's signing key and its id.
type Key struct {
	ID   string
	Priv ed25519.PrivateKey
}

// PublicKey is a key the API verifies with.
type PublicKey struct {
	ID  string
	Pub ed25519.PublicKey
}

// ParseKey reads a signing key as "kid:base64url(32-byte seed)".
func ParseKey(s string) (Key, error) {
	id, enc, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok || !validKID(id) {
		return Key{}, errors.New("gatewaysig: the signing key must be kid:base64url(seed)")
	}
	seed, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(enc, "="))
	if err != nil || len(seed) != ed25519.SeedSize {
		return Key{}, errors.New("gatewaysig: the signing key's seed must be 32 bytes, base64url")
	}
	return Key{ID: id, Priv: ed25519.NewKeyFromSeed(seed)}, nil
}

// ParsePublicKeys reads "kid:base64url(public key),…": the key the
// gateway signs with, and during a rotation the next or the last one.
func ParsePublicKeys(s string) ([]PublicKey, error) {
	var out []PublicKey
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, enc, ok := strings.Cut(part, ":")
		pub, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(enc, "="))
		if !ok || !validKID(id) || err != nil || len(pub) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("gatewaysig: verify key %q must be kid:base64url(32-byte public key)", id)
		}
		out = append(out, PublicKey{ID: id, Pub: pub})
	}
	return out, nil
}

// Public is the key's public half, as the API is given it.
func (k Key) Public() PublicKey {
	return PublicKey{ID: k.ID, Pub: k.Priv.Public().(ed25519.PublicKey)}
}

// String is the public key as ParsePublicKeys reads it.
func (p PublicKey) String() string {
	return p.ID + ":" + base64.RawURLEncoding.EncodeToString(p.Pub)
}

// Sign is the Header value for body sent to route at now, with the
// Authorization header credential.
func (k Key) Sign(route, credential string, body []byte, now time.Time) string {
	t := now.Unix()
	sig := ed25519.Sign(k.Priv, message(route, t, credential, body))
	return "kid=" + k.ID + ",t=" + strconv.FormatInt(t, 10) + ",sig=" + base64.RawURLEncoding.EncodeToString(sig)
}

// ErrUnsigned: the request carries no signature.
var ErrUnsigned = errors.New("gatewaysig: not signed")

// ErrInvalid: the signature isn't one of keys' over this body, route and
// credential, or it is too old or ahead of now.
var ErrInvalid = errors.New("gatewaysig: signature not valid")

// Verify checks header (the Header value) over body sent to route with the
// Authorization header credential.
func Verify(header, route, credential string, body []byte, keys []PublicKey, now time.Time) error {
	header = strings.TrimSpace(header)
	if header == "" {
		return ErrUnsigned
	}
	var kid, ts, sig string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			return ErrInvalid
		}
		switch k {
		case "kid":
			kid = v
		case "t":
			ts = v
		case "sig":
			sig = v
		default:
			return ErrInvalid
		}
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || kid == "" {
		return ErrInvalid
	}
	at := time.Unix(t, 0)
	if now.Sub(at) > MaxAge || at.Sub(now) > MaxAhead {
		return ErrInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || len(raw) != ed25519.SignatureSize {
		return ErrInvalid
	}
	msg := message(route, t, credential, body)
	for _, k := range keys {
		if k.ID == kid && ed25519.Verify(k.Pub, msg, raw) {
			return nil
		}
	}
	return ErrInvalid
}

func message(route string, t int64, credential string, body []byte) []byte {
	cred := sha256.Sum256([]byte(credential))
	sum := sha256.Sum256(body)
	return []byte("kiff-gateway-call/v1\n" + route + "\n" + strconv.FormatInt(t, 10) + "\n" +
		hex.EncodeToString(cred[:]) + "\n" + hex.EncodeToString(sum[:]))
}

func validKID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}
