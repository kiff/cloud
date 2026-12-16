package auth

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

// A pairing is a computer a person's phone approved with its approval key
// (the desktop client contract, §5): the computer showed its keys in a QR, the
// phone sent them to KIFF, and the computer claims them once, proving it
// holds the device key, for a session bound to both keys. KIFF keeps the
// nonce's hash, never the nonce, and no token: the session is minted at
// the claim.
type Pairing struct {
	// ID is "pair_" and 26 base32 characters.
	ID      string
	Tenant  string
	Subject string
	// ApprovedBy is the device whose approval key approved it.
	ApprovedBy string
	// PublicKey and ApprovalKey are the computer's device and approval keys
	// (SPKI DER), as the phone approved them.
	PublicKey   []byte
	ApprovalKey []byte
	Name        string
	Platform    string
	// Kind is the QR's: hello or enclave, keystore for an Android phone or
	// tablet, or passkey for a computer that approves with its own platform
	// passkey (no ApprovalKey).
	Kind string
	// CredentialID and CredentialKey are a passkey computer's own credential
	// (its id, and its P-256 key as SPKI DER), registered for the device at
	// the claim. Nil for hello and enclave.
	CredentialID  []byte
	CredentialKey []byte
	// DeviceKind is a phone or tablet's (iphone, ipad, android_phone,
	// android_tablet), "" for a computer.
	DeviceKind string
	// KeyStore is "software" for a computer whose device key isn't in
	// hardware: it pairs view-only, never approving (§5.1, §2.6). "" otherwise.
	KeyStore string
	// LateClaimedAt is when a computer whose claim answer was lost finished
	// this pairing with a later code (claimPairing's late claim): it may
	// happen once. Nil until then.
	LateClaimedAt *time.Time
	NonceHash     []byte
	Expires       time.Time
	CreatedAt     time.Time
	ClaimedAt     *time.Time
}

// PairingMessage is the QR's v.
const PairingMessage = "kiff.pair.v1"

// MaxPairingAhead is how far after the phone's signed_at a pairing may
// expire.
const MaxPairingAhead = 5 * time.Minute

var (
	ErrPairingNotFound = errors.New("auth: no such pairing")
	ErrPairingUsed     = errors.New("auth: this pairing's nonce was already approved")
	ErrPairingClaimed  = errors.New("auth: this pairing was already claimed")
	ErrPairingProof    = errors.New("auth: the claim's proof does not verify")
	// ErrPairingNotRefused is RefusalByNonce's answer when no live refusal
	// is kept for the nonce.
	ErrPairingNotRefused = errors.New("auth: no refusal is kept for this pairing")
)

// PairingRefusal is a phone's approve that KIFF refused for a valid nonce,
// kept so the computer's claim can say so
// instead of waiting until its code expires. KIFF keeps the nonce's hash, the
// refused computer key's hash and a reason code, nothing else: no account, no
// person, no key.
type PairingRefusal struct {
	NonceHash []byte
	// PubHash is sha256 of the computer's device key (the QR's pub) the
	// refused approve named. The claim is answered pairing_refused only when
	// it proves that key (VerifyPairClaim), so a refusal planted with another
	// key never reaches the computer that showed the QR.
	PubHash []byte
	// Reason is the approve's refusal code, such as "key_registered".
	Reason string
	// PairingID is, for already_paired only, the claimed pairing that made
	// the computer's device: a claim proving the key may finish it late
	// (claimPairing). "" otherwise.
	PairingID string
	// Expires is no later than the QR's own exp: a refusal never outlives
	// its code.
	Expires   time.Time
	CreatedAt time.Time
}

// PairingStore keeps the pairings.
type PairingStore interface {
	// Insert stores an approved pairing. ErrPairingUsed when its nonce
	// hash is already kept.
	Insert(ctx context.Context, p Pairing) error
	// ByNonce returns the pairing with this nonce hash, claimed or not.
	// ErrPairingNotFound when there's none.
	ByNonce(ctx context.Context, nonceHash []byte) (Pairing, error)
	// Claim marks it claimed, only if it isn't yet. ErrPairingClaimed
	// otherwise.
	Claim(ctx context.Context, id string, at time.Time) error
	// Unclaim gives a claim back when its device or session couldn't be
	// kept, so the computer can claim it again.
	Unclaim(ctx context.Context, id string) error
	// DropUnclaimedBy deletes the pairings a device approved that no
	// computer has claimed yet: removing the device takes them back.
	DropUnclaimedBy(ctx context.Context, deviceID string) error
	// Refuse keeps a refusal for its nonce hash, replacing any earlier one.
	Refuse(ctx context.Context, r PairingRefusal) error
	// RefusalByNonce returns the refusal kept for this nonce hash that hasn't
	// expired at now. ErrPairingNotRefused when there's none.
	RefusalByNonce(ctx context.Context, nonceHash []byte, now time.Time) (PairingRefusal, error)
	// ApproverOf is the device whose approval paired the computer with
	// publicKey on tenant: the newest claimed pairing's approved_by.
	// ErrPairingNotFound when there's none.
	ApproverOf(ctx context.Context, tenant string, publicKey []byte) (string, error)
	// ByID returns the pairing with this id. ErrPairingNotFound when there's
	// none.
	ByID(ctx context.Context, id string) (Pairing, error)
	// LatestClaimed is the newest claimed pairing of the computer with
	// publicKey on tenant. ErrPairingNotFound when there's none.
	LatestClaimed(ctx context.Context, tenant string, publicKey []byte) (Pairing, error)
	// ClaimLate marks a claimed pairing finished late, only if it isn't yet.
	// ErrPairingClaimed otherwise.
	ClaimLate(ctx context.Context, id string, at time.Time) error
	// UnclaimLate gives a late claim back when its session couldn't be kept.
	UnclaimLate(ctx context.Context, id string) error
}

// NewPairingID makes a pairing id: "pair_" and 26 base32 characters.
func NewPairingID() string {
	b := make([]byte, 17)
	if _, err := rand.Read(b); err != nil {
		panic("auth: no randomness for a pairing id: " + err.Error())
	}
	return "pair_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:26]
}

// pairingB64 is the QR's encoding: base64url without padding, strict, so
// each value has one spelling.
var pairingB64 = base64.RawURLEncoding.Strict()

// MaxCredentialID is the longest WebAuthn credential id KIFF keeps.
const MaxCredentialID = 1023

// ParsePairingCredentialID decodes a QR credential id (base64url): 1 to
// MaxCredentialID bytes.
func ParsePairingCredentialID(s string) ([]byte, bool) {
	b, err := pairingB64.DecodeString(s)
	if err != nil || len(b) == 0 || len(b) > MaxCredentialID {
		return nil, false
	}
	return b, true
}

// ParsePairingKey decodes a QR key (base64url SPKI DER) and accepts only
// P-256. It returns the DER bytes.
func ParsePairingKey(s string) ([]byte, error) {
	der, err := pairingB64.DecodeString(s)
	if err != nil || len(der) == 0 || len(der) > 512 {
		return nil, ErrDeviceKey
	}
	if _, err := deviceKey(der); err != nil {
		return nil, err
	}
	return der, nil
}

// PairingNonceHash decodes a QR nonce, 32 bytes in base64url, and returns
// its SHA-256, which is all KIFF keeps of it.
func PairingNonceHash(nonce string) ([]byte, bool) {
	b, err := pairingB64.DecodeString(nonce)
	if err != nil || len(b) != 32 {
		return nil, false
	}
	sum := sha256.Sum256(b)
	return sum[:], true
}

// PairingCode is the 6 characters both screens show:
// base32(sha256(pub ‖ approval_pub)), RFC 4648 alphabet, its first 6. For a
// passkey computer, its credential's key takes approval_pub's place, so the
// code covers the passkey the phone registers.
func PairingCode(pub, approvalPub []byte) string {
	sum := sha256.Sum256(append(append([]byte(nil), pub...), approvalPub...))
	return base32.StdEncoding.EncodeToString(sum[:])[:6]
}

// PairClaimMessage is what a computer's device key signs to claim a
// pairing, one field per line:
//
//	kiff.pair.claim.v1
//	<nonce, as in the QR>
//	<sha256(pub SPKI DER) hex>
func PairClaimMessage(nonce string, pub []byte) []byte {
	sum := sha256.Sum256(pub)
	return []byte(strings.Join([]string{"kiff.pair.claim.v1", nonce, hex.EncodeToString(sum[:])}, "\n"))
}

// VerifyPairClaim checks a claim's proof, a base64 DER ECDSA signature
// over PairClaimMessage, with pub.
func VerifyPairClaim(pub []byte, nonce, proofB64 string) error {
	k, err := deviceKey(pub)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(proofB64))
	if err != nil || len(sig) == 0 {
		return ErrPairingProof
	}
	digest := sha256.Sum256(PairClaimMessage(nonce, pub))
	if !ecdsa.VerifyASN1(k, digest[:], sig) {
		return ErrPairingProof
	}
	return nil
}

// MemoryPairingStore is the in-memory PairingStore for tests and dev.
type MemoryPairingStore struct {
	mu      sync.Mutex
	byID    map[string]Pairing
	refused map[string]PairingRefusal // by nonce hash
}

// NewMemoryPairingStore returns an empty store.
func NewMemoryPairingStore() *MemoryPairingStore {
	return &MemoryPairingStore{byID: map[string]Pairing{}, refused: map[string]PairingRefusal{}}
}

func (s *MemoryPairingStore) Refuse(_ context.Context, r PairingRefusal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.NonceHash = append([]byte(nil), r.NonceHash...)
	r.PubHash = append([]byte(nil), r.PubHash...)
	r.Expires, r.CreatedAt = r.Expires.UTC(), r.CreatedAt.UTC()
	s.refused[string(r.NonceHash)] = r
	return nil
}

func (s *MemoryPairingStore) RefusalByNonce(_ context.Context, nonceHash []byte, now time.Time) (PairingRefusal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.refused[string(nonceHash)]
	if !ok || now.After(r.Expires) {
		return PairingRefusal{}, ErrPairingNotRefused
	}
	return r, nil
}

func (s *MemoryPairingStore) Insert(_ context.Context, p Pairing) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.byID {
		if string(o.NonceHash) == string(p.NonceHash) {
			return ErrPairingUsed
		}
	}
	s.byID[p.ID] = p
	return nil
}

func (s *MemoryPairingStore) ByNonce(_ context.Context, nonceHash []byte) (Pairing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.byID {
		if string(p.NonceHash) == string(nonceHash) {
			return p, nil
		}
	}
	return Pairing{}, ErrPairingNotFound
}

// ApproverOf returns the device whose approval paired the computer with
// publicKey on tenant: the newest claimed pairing's approved_by.
// ErrPairingNotFound when there's none.
func (s *MemoryPairingStore) ApproverOf(_ context.Context, tenant string, publicKey []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *Pairing
	for _, p := range s.byID {
		if p.Tenant != tenant || p.ClaimedAt == nil || len(publicKey) == 0 || !bytes.Equal(p.PublicKey, publicKey) {
			continue
		}
		if best == nil || p.ClaimedAt.After(*best.ClaimedAt) {
			best = &p
		}
	}
	if best == nil {
		return "", ErrPairingNotFound
	}
	return best.ApprovedBy, nil
}

func (s *MemoryPairingStore) ByID(_ context.Context, id string) (Pairing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byID[id]
	if !ok {
		return Pairing{}, ErrPairingNotFound
	}
	return p, nil
}

func (s *MemoryPairingStore) LatestClaimed(_ context.Context, tenant string, publicKey []byte) (Pairing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *Pairing
	for _, p := range s.byID {
		if p.Tenant != tenant || p.ClaimedAt == nil || len(publicKey) == 0 || !bytes.Equal(p.PublicKey, publicKey) {
			continue
		}
		if best == nil || p.ClaimedAt.After(*best.ClaimedAt) {
			best = &p
		}
	}
	if best == nil {
		return Pairing{}, ErrPairingNotFound
	}
	return *best, nil
}

func (s *MemoryPairingStore) ClaimLate(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byID[id]
	if !ok {
		return ErrPairingNotFound
	}
	if p.ClaimedAt == nil || p.LateClaimedAt != nil {
		return ErrPairingClaimed
	}
	at = at.UTC()
	p.LateClaimedAt = &at
	s.byID[id] = p
	return nil
}

func (s *MemoryPairingStore) UnclaimLate(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.byID[id]; ok {
		p.LateClaimedAt = nil
		s.byID[id] = p
	}
	return nil
}

func (s *MemoryPairingStore) Claim(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byID[id]
	if !ok {
		return ErrPairingNotFound
	}
	if p.ClaimedAt != nil {
		return ErrPairingClaimed
	}
	at = at.UTC()
	p.ClaimedAt = &at
	s.byID[id] = p
	return nil
}

func (s *MemoryPairingStore) DropUnclaimedBy(_ context.Context, deviceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, p := range s.byID {
		if p.ApprovedBy == deviceID && p.ClaimedAt == nil {
			delete(s.byID, id)
		}
	}
	return nil
}

// PairingKeptAfterExpiry is how long an unclaimed pairing is kept once its exp has passed. Nothing reads
// it then: it can't be claimed (expired_token), and its QR can't be approved again, since the
// approval's signed exp is checked. The day is a margin for a claim in flight. A claimed pairing is
// kept, since it is KIFF's only record of which phone let that computer in (approved_by); account
// erasure deletes it with the rest.
const PairingKeptAfterExpiry = 24 * time.Hour

// DeleteExpired deletes, on every account, the unclaimed pairings whose exp is before before, and
// returns how many went. A claimed one stays (PairingKeptAfterExpiry). Refusals that expired before
// that time go too.
func (s *MemoryPairingStore) DeleteExpired(_ context.Context, before time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for id, p := range s.byID {
		if p.ClaimedAt == nil && p.Expires.Before(before) {
			delete(s.byID, id)
			n++
		}
	}
	for k, r := range s.refused {
		if r.Expires.Before(before) {
			delete(s.refused, k)
		}
	}
	return n, nil
}

func (s *MemoryPairingStore) Unclaim(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.byID[id]; ok {
		p.ClaimedAt = nil
		s.byID[id] = p
	}
	return nil
}
