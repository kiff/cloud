package auth

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// An approval window (kiff/tafs#494): one fingerprint, then taps. The
// phone's approval key, whose own access control asks for the person's
// fingerprint or face on every use, signs kiff.window.v1 once; KIFF records
// the window, server side. While it is open, a routine action (one that
// widens nothing a Card in force allows: connecting an app, a tools Card,
// a held call within its Card, a version) is signed with the device key,
// which asks for nothing, with the window's id inside the signed message.
// A critical action (anything that widens, extra room, resume, adding a
// person) never accepts a window: the approval key, every time.
//
// The window is the server's, not the phone's: a hardware timeout on either
// platform counts any fingerprint on the phone, unlocking it included, so
// only a record opened by KIFF's own prompt proves the fingerprint was the
// app's. It is the person's session: it ends after WindowIdle with no use
// (KIFF's clock, slid by each use KIFF verifies: a routine approval inside
// it, or the app's renewal while the person uses it), with no other cap,
// and earlier on sign-out, when the session or device is revoked, on a
// halt, and when the app closes it (the screen locked).

const (
	// WindowIdle is how long a window lasts with no use: from the
	// fingerprint that opened it, then from each use that slides it
	// (Slid). The owner's line: 5 minutes with no use, and no other cap.
	WindowIdle = 5 * time.Minute
	// windowSlideEvery is the least time between two slides: a use closer
	// than that to the last leaves the window as it is, so a renewing app
	// writes at most once in it.
	windowSlideEvery = 30 * time.Second
	// WindowMessage names the message the approval key signs to open one.
	WindowMessage = "kiff.window.v1"
	// windowExpiresSkew is how far past now + WindowIdle a phone's
	// `expires` may fall, for its clock; the server's own expiry never does.
	windowExpiresSkew = 30 * time.Second
)

// The keys that sign a phone's request, as KIFF names them to the services
// that ask (SignedWith, /v1/devices/verify, /v1/me/device-signature).
const (
	// KeyDevice is the device key: no prompt. Alone it signs the safe
	// direction; inside a window, routine actions too.
	KeyDevice = "device"
	// KeyCritical is the approval key, behind the person's fingerprint or
	// face on every use: what the words call the critical key.
	KeyCritical = "critical"
)

// Why a window closed, as its record says.
const (
	WindowClosedByApp      = "app"      // the app's own Close (backgrounded, locked, signing out)
	WindowClosedBySignOut  = "sign_out" // the session that opened it ended
	WindowClosedByHalt     = "halt"
	WindowClosedByRevoked  = "revoked"  // the device, or the session, was revoked
	WindowClosedByReplaced = "replaced" // a new window on the same device took its place
	// WindowClosedByKeyChange: the session's approval key was set or
	// re-linked, so the fingerprint that opened the window is no longer its key.
	WindowClosedByKeyChange = "key_changed"
)

// ApprovalWindow is one window, as KIFF keeps it.
type ApprovalWindow struct {
	ID       string
	Tenant   string
	Subject  string
	DeviceID string
	// SessionID is the phone's session that opened it: sign-out of that
	// session ends it.
	SessionID string
	OpenedAt  time.Time
	// ExpiresAt is WindowIdle after its last use (Slid), or its opening's.
	ExpiresAt time.Time
	// OpenedBy is the fingerprint of the approval key that opened it, as
	// receipts name keys: a window counts only while that key is the
	// session's, so a new enrolment and re-link end it.
	OpenedBy string
	// Agent is the taf whose step opened the window (the opening's agent):
	// inside it a tap confirms or issues Cards for that taf only, and a
	// window opened for no taf confirms or issues none (window_scope).
	Agent    string
	ClosedAt *time.Time
	ClosedBy string
}

// OpenAt reports whether the window is open at now.
func (w ApprovalWindow) OpenAt(now time.Time) bool {
	return w.ClosedAt == nil && now.Before(w.ExpiresAt)
}

// Slid is the expiry a use at now leaves an open window: WindowIdle from
// now, never earlier than it was. A use within windowSlideEvery of the
// last slide leaves it as it is (ok false: nothing to write). A window
// that isn't open at now is never slid: only a fingerprint opens one.
func (w ApprovalWindow) Slid(now time.Time) (expires time.Time, ok bool) {
	if !w.OpenAt(now) {
		return w.ExpiresAt, false
	}
	next := now.Add(WindowIdle)
	if next.Sub(w.ExpiresAt) < windowSlideEvery {
		return w.ExpiresAt, false
	}
	return next, true
}

// NewWindowID makes a window id: "win_" and 26 base32 characters.
func NewWindowID() string {
	b := make([]byte, 17)
	if _, err := rand.Read(b); err != nil {
		panic("auth: no randomness for a window id: " + err.Error())
	}
	return "win_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:26]
}

// ErrWindowNotFound is a window that isn't there, or isn't the device's.
var ErrWindowNotFound = errors.New("auth: no such window")

// OpenWindow is the body of POST /v1/me/window: the kiff.window.v1 message
// the approval key signed (the request's signature covers the body). The
// session and device, when the phone names them, are the signer's own,
// which KIFF checks against the session; a phone that doesn't know its
// session's id leaves them out, and KIFF takes its own. The nonce keeps two
// openings apart; expires says how long the phone asked for, which the
// server caps at WindowIdle from its own clock.
type OpenWindow struct {
	Message string `json:"message"`
	Session string `json:"session"`
	Device  string `json:"device"`
	Expires string `json:"expires"`
	Nonce   string `json:"nonce"`
	// Agent is the taf whose step the person is approving, signed with the
	// rest: the window confirms and issues Cards for it alone. Optional; a
	// window without one confirms and issues no Card.
	Agent string `json:"agent,omitempty"`
}

// ErrOpenWindow is an opening that isn't kiff.window.v1 for this session.
var ErrOpenWindow = errors.New("auth: not a kiff.window.v1 opening for this session")

// Check validates the opening for the session id at now and returns the
// expiry the window gets: the phone's, or now + WindowIdle when the
// phone's is later. An `expires` in the past, malformed, or more than
// WindowIdle (and a little skew) ahead is refused.
func (o OpenWindow) Check(id Identity, now time.Time) (time.Time, error) {
	if o.Message != WindowMessage || id.DeviceSessionID == "" || id.DeviceID == "" ||
		(o.Session != "" && o.Session != id.DeviceSessionID) || (o.Device != "" && o.Device != id.DeviceID) {
		return time.Time{}, ErrOpenWindow
	}
	if n := len(strings.TrimSpace(o.Nonce)); n < 16 || n > 128 {
		return time.Time{}, errors.New("auth: the opening's nonce is 16 to 128 characters")
	}
	if len(o.Agent) > 128 || strings.TrimSpace(o.Agent) != o.Agent || strings.ContainsFunc(o.Agent, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return time.Time{}, errors.New("auth: the opening's agent is an agent id, at most 128 characters")
	}
	at, err := time.Parse(time.RFC3339, o.Expires)
	if err != nil {
		return time.Time{}, errors.New("auth: expires must be RFC 3339")
	}
	if !at.After(now) {
		return time.Time{}, errors.New("auth: expires is in the past")
	}
	if at.After(now.Add(WindowIdle + windowExpiresSkew)) {
		return time.Time{}, errors.New("auth: expires is more than 5 minutes ahead")
	}
	if most := now.Add(WindowIdle); at.After(most) {
		at = most
	}
	return at, nil
}

// WindowStore keeps the windows, shared by every API process.
type WindowStore interface {
	// Open records w, closing any other open window of its device
	// (WindowClosedByReplaced).
	Open(ctx context.Context, w ApprovalWindow) error
	// Get returns a window, closed or not. ErrWindowNotFound when absent.
	Get(ctx context.Context, id string) (ApprovalWindow, error)
	// OpenFor returns the device's window that is open at now.
	// ErrWindowNotFound when there's none.
	OpenFor(ctx context.Context, device string, now time.Time) (ApprovalWindow, error)
	// Slide records a use of window id at now (ApprovalWindow.Slid), read
	// and written as one, and returns the window as it stands. A window
	// closed or expired at now is returned as it is, never reopened;
	// ErrWindowNotFound when absent.
	Slide(ctx context.Context, id string, now time.Time) (ApprovalWindow, error)
	// Close ends a window at at, for why. Idempotent: a closed one keeps
	// its first closing. ErrWindowNotFound when absent.
	Close(ctx context.Context, id string, at time.Time, why string) error
	// CloseAll ends every open window matching the fields that are set
	// (tenant, subject, device, session; "" matches any) and reports how
	// many it closed. A halt passes the tenant; a sign-out, the session; a
	// revoked device, the device.
	CloseAll(ctx context.Context, match WindowMatch, at time.Time, why string) (int, error)
}

// WindowMatch names the windows CloseAll ends: each field set narrows it.
type WindowMatch struct {
	Tenant, Subject, Device, Session string
}

func (m WindowMatch) matches(w ApprovalWindow) bool {
	return (m.Tenant == "" || m.Tenant == w.Tenant) && (m.Subject == "" || m.Subject == w.Subject) &&
		(m.Device == "" || m.Device == w.DeviceID) && (m.Session == "" || m.Session == w.SessionID)
}

// MemoryWindowStore is the WindowStore for one process: tests and dev.
type MemoryWindowStore struct {
	mu   sync.Mutex
	byID map[string]ApprovalWindow
}

// NewMemoryWindowStore returns an empty store.
func NewMemoryWindowStore() *MemoryWindowStore {
	return &MemoryWindowStore{byID: map[string]ApprovalWindow{}}
}

func (m *MemoryWindowStore) Open(_ context.Context, w ApprovalWindow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, dup := m.byID[w.ID]; dup {
		return errors.New("auth: window id already used")
	}
	at := w.OpenedAt
	for id, o := range m.byID {
		if o.DeviceID == w.DeviceID && o.ClosedAt == nil {
			o.ClosedAt, o.ClosedBy = &at, WindowClosedByReplaced
			m.byID[id] = o
		}
	}
	m.byID[w.ID] = w
	return nil
}

func (m *MemoryWindowStore) Get(_ context.Context, id string) (ApprovalWindow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.byID[id]
	if !ok {
		return ApprovalWindow{}, ErrWindowNotFound
	}
	return w, nil
}

func (m *MemoryWindowStore) OpenFor(_ context.Context, device string, now time.Time) (ApprovalWindow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var open []ApprovalWindow
	for _, w := range m.byID {
		if w.DeviceID == device && w.OpenAt(now) {
			open = append(open, w)
		}
	}
	if len(open) == 0 {
		return ApprovalWindow{}, ErrWindowNotFound
	}
	sort.Slice(open, func(i, j int) bool { return open[i].OpenedAt.After(open[j].OpenedAt) })
	return open[0], nil
}

func (m *MemoryWindowStore) Slide(_ context.Context, id string, now time.Time) (ApprovalWindow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.byID[id]
	if !ok {
		return ApprovalWindow{}, ErrWindowNotFound
	}
	if expires, slid := w.Slid(now); slid {
		w.ExpiresAt = expires
		m.byID[id] = w
	}
	return w, nil
}

func (m *MemoryWindowStore) Close(_ context.Context, id string, at time.Time, why string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.byID[id]
	if !ok {
		return ErrWindowNotFound
	}
	if w.ClosedAt == nil {
		w.ClosedAt, w.ClosedBy = &at, why
		m.byID[id] = w
	}
	return nil
}

func (m *MemoryWindowStore) CloseAll(_ context.Context, match WindowMatch, at time.Time, why string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, w := range m.byID {
		if w.ClosedAt == nil && match.matches(w) {
			w.ClosedAt, w.ClosedBy = &at, why
			m.byID[id] = w
			n++
		}
	}
	return n, nil
}

// WindowOpenedByApprover reports whether open was opened by the session
// sessionID, the one now using it, and by that session's own approval
// authority as it stands now. A window counts only for the session that
// opened it: another session on the same device, or another session holding
// the same approval key, gets nothing from it, and so does a window kept with
// no session. The authority is the session's approval key (a new
// enrolment or re-link ends the window), or, for a session that approves with
// its device's own passkey (ApprovalModePasskey), a passkey still registered
// to that same device, never an account-wide one, and not marked synced.
// Removing that passkey ends the window. Anything else, a view-only session
// included, never counts; nor does a store that can't be read.
func WindowOpenedByApprover(ctx context.Context, passkeys PasskeyStore, open ApprovalWindow, sessionID string, approvalKey []byte, mode string) bool {
	if open.SessionID == "" || open.SessionID != sessionID {
		return false
	}
	if len(approvalKey) > 0 {
		return DeviceKeyFingerprint(approvalKey) == open.OpenedBy
	}
	if mode != ApprovalModePasskey || passkeys == nil || open.DeviceID == "" || open.OpenedBy == "" {
		return false
	}
	list, err := passkeys.ListForPerson(ctx, open.Tenant, open.Subject)
	if err != nil {
		return false
	}
	for _, p := range list {
		if p.DeviceID != open.DeviceID || (p.Synced != nil && *p.Synced) {
			continue
		}
		if DeviceKeyFingerprint(p.PublicKey) == open.OpenedBy {
			return true
		}
	}
	return false
}
