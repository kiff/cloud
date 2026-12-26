package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// ApprovalDevice is a device a person approves with: its key lives
// in the device's own secure hardware (the Secure Enclave, Android's
// Keystore, a TPM), behind its biometric or PIN, and signs every answer
// that device gives. KIFF makes its id. A device without such
// hardware isn't meant to be enrolled, and approves nothing: it can read.
// Until KIFF verifies a key's attestation, that the key
// is in hardware is the app's word.
type ApprovalDevice struct {
	ID      string
	Tenant  string
	Subject string
	// Name is what the person calls it, as the device said at sign-in.
	Name string
	// Platform is ios, ipados, macos, android, windows or linux.
	Platform string
	// Kind is what the device is (DeviceKindOf), its name in the list drawn
	// from it in the reader's language; "" for one kept before kinds, whose
	// name says it.
	Kind string
	// PublicKey is the device's P-256 key (SPKI DER).
	PublicKey []byte
	// Attestation is the attestation format KIFF verified for the key, or
	// "" when none was (every device today).
	Attestation string
	// HasApprovalKey says a session of the device was given an approval key:
	// at sign-in, at a pairing's claim, or registered or re-linked later. It
	// stays set once the device is removed (HasApprovalDevice).
	HasApprovalKey bool
	// SaysWhoAsks: its app can tell its person that a computer it never
	// paired is asking, and take "This wasn't me". The app says so each time
	// it reads its asks (SetSays); a phone that didn't is asked only by
	// the computers it paired.
	SaysWhoAsks bool
	// DrawsVersions: its app draws a held version of a taf that a computer asks
	// for, with the version's Card, and signs the whole in one yes. Said as
	// SaysWhoAsks is; a phone that didn't answers such a hold in its own Needs
	// you, and no computer asks it.
	DrawsVersions bool
	// Draws are the further acts its app says it draws when a computer asks (signedroutes.DrawnActs), said the same way.
	Draws []string
	// KeyStore is KeyStoreSoftware for a device whose key isn't in hardware,
	// "" when it is or when the device didn't say.
	KeyStore   string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// ApprovalDeviceKept is how long a removed device that held an approval key
// still counts as the person's approval device (HasApprovalDevice): losing
// the last phone doesn't reopen the browser's first-device enrolment.
const ApprovalDeviceKept = 30 * 24 * time.Hour

// IsRevoked reports whether the device was removed.
func (d ApprovalDevice) IsRevoked() bool { return d.RevokedAt != nil }

// Platforms a device may name.
var devicePlatforms = map[string]bool{"ios": true, "ipados": true, "macos": true, "android": true, "windows": true, "linux": true}

// ValidDevicePlatform reports whether p is a platform KIFF knows.
func ValidDevicePlatform(p string) bool { return devicePlatforms[p] }

// storedDevicePlatform reports whether a device may be kept with platform p:
// one ValidDevicePlatform names, or none, for a device that didn't say. A
// device with none is never taken for a phone.
// The browser extension's "chrome" is kept too: it only ever pairs view-only,
// and isn't a platform a device names to sign in.
func storedDevicePlatform(p string) bool {
	return p == "" || p == "chrome" || p == WebPlatform || ValidDevicePlatform(p)
}

// WebPlatform is tafs on the web: a browser that signs in through its own
// page only (appsignin.WebRedirectURI), with a software key and no approval
// key, so it's always view-only. It isn't a platform the device flow takes.
const WebPlatform = "web"

// NewDeviceID makes a device id: "dev_" and 26 base32 characters (130
// random bits).
func NewDeviceID() string {
	b := make([]byte, 17)
	if _, err := rand.Read(b); err != nil {
		panic("auth: no randomness for a device id: " + err.Error())
	}
	return "dev_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:26]
}

// Errors surfaced by DeviceStore implementations.
var (
	ErrDeviceNotFound  = errors.New("auth: device not found")
	ErrDeviceDuplicate = errors.New("auth: device already exists")
)

// DeviceStore keeps the approval devices.
type DeviceStore interface {
	// Insert stores a new device. ErrDeviceDuplicate on an id collision.
	Insert(ctx context.Context, d ApprovalDevice) error
	// Get returns a device, revoked or not. ErrDeviceNotFound when absent.
	Get(ctx context.Context, id string) (ApprovalDevice, error)
	// ListActive returns a person's devices on an account that aren't
	// revoked, newest first.
	ListActive(ctx context.Context, tenant, subject string) ([]ApprovalDevice, error)
	// ListBySubject returns a person's devices on an account, removed ones
	// too, newest first: what their own export lists.
	ListBySubject(ctx context.Context, tenant, subject string) ([]ApprovalDevice, error)
	// ListActiveInTenant returns every person's devices on an account that
	// aren't revoked: what the proofs' boot check reads (a test tenant may
	// hold only proof test keys).
	ListActiveInTenant(ctx context.Context, tenant string) ([]ApprovalDevice, error)
	// Revoke removes a device. Idempotent; ErrDeviceNotFound when unknown.
	Revoke(ctx context.Context, id string, at time.Time) error
	// Touch records the device's latest use, by any of its sessions, at
	// most once a minute. Best-effort.
	Touch(ctx context.Context, id string, at time.Time) error
	// FindByKey returns a person's active device on an account with this
	// key, so a device signing in again is the same device.
	// ErrDeviceNotFound when there's none.
	FindByKey(ctx context.Context, tenant, subject string, key []byte) (ApprovalDevice, error)
	// FindByKeyInTenant returns any person's active device on an account
	// with this key, so a pairing can't enrol a key already in use there.
	// ErrDeviceNotFound when there's none.
	FindByKeyInTenant(ctx context.Context, tenant string, key []byte) (ApprovalDevice, error)
	// Relabel sets a device's name, platform and kind, as a later sign-in
	// of the same key says them. ErrDeviceNotFound when unknown.
	Relabel(ctx context.Context, id, name, platform, kind string) error
	// MarkApprovalKey records that a session of the device holds an approval
	// key (HasApprovalKey). Idempotent; ErrDeviceNotFound when unknown.
	MarkApprovalKey(ctx context.Context, id string) error
	// SetSays records what the device's app says it can do with a computer's
	// ask (SaysWhoAsks, DrawsVersions). ErrDeviceNotFound when unknown.
	SetSays(ctx context.Context, id string, whoAsks, drawsVersions bool, draws []string) error
	// HasApprovalDevice reports whether the person has, on the account, a
	// device that holds an approval key: an active one, or one removed at or
	// after since (now less ApprovalDeviceKept).
	HasApprovalDevice(ctx context.Context, tenant, subject string, since time.Time) (bool, error)
	// HasOtherApprovalDevice is HasApprovalDevice leaving out the live
	// device with this key: whether a device other than the one signing in
	// approves, so a phone is never its own "another device". A removed
	// device with this key still counts: its key coming back is told.
	HasOtherApprovalDevice(ctx context.Context, tenant, subject string, since time.Time, key []byte) (bool, error)
}

// MemoryDeviceStore is the in-memory DeviceStore for tests and dev.
type MemoryDeviceStore struct {
	mu   sync.RWMutex
	byID map[string]ApprovalDevice
}

// NewMemoryDeviceStore returns an empty store.
func NewMemoryDeviceStore() *MemoryDeviceStore {
	return &MemoryDeviceStore{byID: map[string]ApprovalDevice{}}
}

func (s *MemoryDeviceStore) Insert(_ context.Context, d ApprovalDevice) error {
	if err := d.check(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.byID[d.ID]; dup {
		return fmt.Errorf("%w: %q", ErrDeviceDuplicate, d.ID)
	}
	// One active device per person, account and key, as Postgres's index.
	for _, o := range s.byID {
		if o.Tenant == d.Tenant && o.Subject == d.Subject && !o.IsRevoked() && string(o.PublicKey) == string(d.PublicKey) {
			return fmt.Errorf("%w: this key is device %q", ErrDeviceDuplicate, o.ID)
		}
	}
	d.PublicKey = append([]byte(nil), d.PublicKey...)
	s.byID[d.ID] = d
	return nil
}

func (s *MemoryDeviceStore) Get(_ context.Context, id string) (ApprovalDevice, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.byID[id]
	if !ok {
		return ApprovalDevice{}, ErrDeviceNotFound
	}
	return d, nil
}

func (s *MemoryDeviceStore) ListActive(_ context.Context, tenant, subject string) ([]ApprovalDevice, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []ApprovalDevice{}
	for _, d := range s.byID {
		if d.Tenant == tenant && d.Subject == subject && !d.IsRevoked() {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryDeviceStore) ListBySubject(_ context.Context, tenant, subject string) ([]ApprovalDevice, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []ApprovalDevice{}
	for _, d := range s.byID {
		if d.Tenant == tenant && d.Subject == subject {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryDeviceStore) ListActiveInTenant(_ context.Context, tenant string) ([]ApprovalDevice, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []ApprovalDevice{}
	for _, d := range s.byID {
		if d.Tenant == tenant && !d.IsRevoked() {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryDeviceStore) Revoke(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.byID[id]
	if !ok {
		return ErrDeviceNotFound
	}
	if d.RevokedAt == nil {
		at = at.UTC()
		d.RevokedAt = &at
		s.byID[id] = d
	}
	return nil
}

func (s *MemoryDeviceStore) Touch(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.byID[id]
	if !ok {
		return ErrDeviceNotFound
	}
	at = at.UTC()
	if d.LastUsedAt != nil && at.Sub(*d.LastUsedAt) < time.Minute {
		return nil
	}
	d.LastUsedAt = &at
	s.byID[id] = d
	return nil
}

func (s *MemoryDeviceStore) Relabel(_ context.Context, id, name, platform, kind string) error {
	if !storedDevicePlatform(platform) {
		return fmt.Errorf("auth: unknown device platform %q", platform)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.byID[id]
	if !ok {
		return ErrDeviceNotFound
	}
	d.Name, d.Platform, d.Kind = name, platform, kind
	s.byID[id] = d
	return nil
}

func (s *MemoryDeviceStore) MarkApprovalKey(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.byID[id]
	if !ok {
		return ErrDeviceNotFound
	}
	d.HasApprovalKey = true
	s.byID[id] = d
	return nil
}

func (s *MemoryDeviceStore) SetSays(_ context.Context, id string, whoAsks, drawsVersions bool, draws []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.byID[id]
	if !ok {
		return ErrDeviceNotFound
	}
	d.SaysWhoAsks, d.DrawsVersions, d.Draws = whoAsks, drawsVersions, slices.Clone(draws)
	s.byID[id] = d
	return nil
}

func (s *MemoryDeviceStore) HasApprovalDevice(_ context.Context, tenant, subject string, since time.Time) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, d := range s.byID {
		if d.Tenant == tenant && d.Subject == subject && d.HasApprovalKey && (d.RevokedAt == nil || !d.RevokedAt.Before(since)) {
			return true, nil
		}
	}
	return false, nil
}

func (s *MemoryDeviceStore) HasOtherApprovalDevice(_ context.Context, tenant, subject string, since time.Time, key []byte) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, d := range s.byID {
		if d.Tenant == tenant && d.Subject == subject && d.HasApprovalKey && (d.RevokedAt == nil || !d.RevokedAt.Before(since)) && !(d.RevokedAt == nil && bytes.Equal(d.PublicKey, key)) {
			return true, nil
		}
	}
	return false, nil
}

func (s *MemoryDeviceStore) FindByKey(_ context.Context, tenant, subject string, key []byte) (ApprovalDevice, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var found *ApprovalDevice
	for _, d := range s.byID {
		if d.Tenant == tenant && d.Subject == subject && !d.IsRevoked() && string(d.PublicKey) == string(key) &&
			(found == nil || d.CreatedAt.Before(found.CreatedAt)) {
			d := d
			found = &d
		}
	}
	if found == nil {
		return ApprovalDevice{}, ErrDeviceNotFound
	}
	return *found, nil
}

func (s *MemoryDeviceStore) FindByKeyInTenant(_ context.Context, tenant string, key []byte) (ApprovalDevice, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, d := range s.byID {
		if d.Tenant == tenant && !d.IsRevoked() && string(d.PublicKey) == string(key) {
			return d, nil
		}
	}
	return ApprovalDevice{}, ErrDeviceNotFound
}

func (d ApprovalDevice) check() error {
	switch {
	case !strings.HasPrefix(d.ID, "dev_"):
		return errors.New("auth: a device id starts with dev_")
	case strings.TrimSpace(d.Tenant) == "" || strings.TrimSpace(d.Subject) == "":
		return errors.New("auth: a device needs its tenant and subject")
	case !storedDevicePlatform(d.Platform):
		return fmt.Errorf("auth: unknown device platform %q", d.Platform)
	}
	if _, err := deviceKey(d.PublicKey); err != nil {
		return err
	}
	return nil
}
