package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A passkey added in a browser on kiff.dev (POST /v1/me/passkeys/browser)
// goes through one flow, from its start to its one use: the start fixes the
// registration challenge's issued_at and how the add is approved, and a code
// for the email path; the add takes the flow once. KIFF keeps the flow id and
// the code only as hashes, and never logs either.

// The two ways a browser's add is approved.
const (
	// BrowserFlowPasskey: one of the person's own account passkeys signs the
	// add request.
	BrowserFlowPasskey = "passkey"
	// BrowserFlowEmail: a code sent to the account's own email, for an
	// account where nobody can sign. Its passkey is held (PasskeyEmailHold).
	BrowserFlowEmail = "email"
)

const (
	// BrowserFlowTTL is how long a flow, and its code, can be used.
	BrowserFlowTTL = 10 * time.Minute
	// BrowserFlowTries is how many wrong codes spend a flow.
	BrowserFlowTries = 5
	// PasskeyEmailHold is how long a passkey added by an email code
	// approves nothing.
	PasskeyEmailHold = 24 * time.Hour
)

var (
	// ErrBrowserFlow is a flow that isn't there to take: unknown, another
	// person's or account's, spent or expired.
	ErrBrowserFlow = errors.New("auth: this passkey add has expired or was used: start again")
	// ErrBrowserFlowCode is a wrong code; the flow stays, until its tries
	// run out (ErrBrowserFlowSpent).
	ErrBrowserFlowCode = errors.New("auth: this code is wrong or has expired")
	// ErrBrowserFlowSpent is the wrong code that used a flow's last try.
	ErrBrowserFlowSpent = errors.New("auth: too many tries: ask for a new code")
	// ErrBrowserCodeCap is an email-path start past BrowserCodesADay codes
	// in 24 hours: refused in the same transaction that would keep it.
	ErrBrowserCodeCap = errors.New("auth: too many codes in 24 hours")
)

// BrowserFlow is one start of a browser's passkey add.
type BrowserFlow struct {
	// FlowHash is the SHA-256 of the flow id the browser holds.
	FlowHash []byte
	Tenant   string
	Subject  string
	// IssuedAt is the registration challenge's issued_at
	// (RegistrationMessage), the server's clock at the start.
	IssuedAt string
	Path     string
	// CodeHash is the SHA-256 of the email code, salted with the flow id
	// (BrowserCodeHash); nil on the passkey path.
	CodeHash  []byte
	Tries     int
	ExpiresAt time.Time
}

// BrowserFlows keeps the browser's passkey adds.
type BrowserFlows interface {
	// Start keeps a flow and spends the person's earlier ones, so a new
	// code spends the old.
	Start(ctx context.Context, f BrowserFlow) error
	// Take uses the flow whose id hashes to flowHash, once, for that person
	// on that account, at now. On the email path code is checked first: a
	// wrong one counts a try (ErrBrowserFlowCode), and the last try spends
	// it (ErrBrowserFlowSpent). Anything not there to take is
	// ErrBrowserFlow.
	Take(ctx context.Context, flowHash []byte, tenant, subject, code string, now time.Time) (BrowserFlow, error)
	// CodesSent counts the person's email-path starts since then, each one a
	// code sent: what the code cap reads (BrowserCodesADay).
	CodesSent(ctx context.Context, tenant, subject string, since time.Time) (int, error)
}

// BrowserCodesADay is how many codes a person can be sent in a day: each
// opens BrowserFlowTries tries, so it bounds the guesses and the mail.
const BrowserCodesADay = 3

// NewBrowserFlowID makes a flow id: 32 random bytes, base64url. It goes to
// the browser alone; KIFF keeps its hash.
func NewBrowserFlowID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// NewBrowserCode makes an email code: six digits.
func NewBrowserCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// BrowserFlowHash is how a flow id is kept.
func BrowserFlowHash(flowID string) []byte {
	h := sha256.Sum256([]byte("kiff.passkey-browser-flow.v1\n" + flowID))
	return h[:]
}

// BrowserCodeHash is how an email code is kept: salted with its flow's
// hash, so one code's hash names no other flow.
func BrowserCodeHash(flowHash []byte, code string) []byte {
	h := sha256.New()
	h.Write([]byte("kiff.passkey-browser-code.v1\n"))
	h.Write(flowHash)
	h.Write([]byte("\n" + code))
	return h.Sum(nil)
}

// CancelTokenHash is how a held passkey's cancel token is kept.
func CancelTokenHash(token string) []byte {
	h := sha256.Sum256([]byte("kiff.passkey-cancel.v1\n" + token))
	return h[:]
}

// codeMatches checks code against a flow's, in constant time.
func codeMatches(f BrowserFlow, code string) bool {
	return len(f.CodeHash) > 0 && subtle.ConstantTimeCompare(f.CodeHash, BrowserCodeHash(f.FlowHash, code)) == 1
}

// MemoryBrowserFlows is the in-memory BrowserFlows for tests and dev.
type MemoryBrowserFlows struct {
	mu    sync.Mutex
	flows []memoryFlow
}

type memoryFlow struct {
	BrowserFlow
	spent   bool
	started time.Time
}

func (s *MemoryBrowserFlows) CodesSent(_ context.Context, tenant, subject string, since time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, f := range s.flows {
		if f.Tenant == tenant && f.Subject == subject && f.Path == BrowserFlowEmail && !f.started.Before(since) {
			n++
		}
	}
	return n, nil
}

// NewMemoryBrowserFlows returns an empty store.
func NewMemoryBrowserFlows() *MemoryBrowserFlows { return &MemoryBrowserFlows{} }

func (s *MemoryBrowserFlows) Start(_ context.Context, f BrowserFlow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	started := f.ExpiresAt.Add(-BrowserFlowTTL)
	if f.Path == BrowserFlowEmail {
		n := 0
		for _, o := range s.flows {
			if o.Tenant == f.Tenant && o.Subject == f.Subject && o.Path == BrowserFlowEmail && o.started.After(started.Add(-24*time.Hour)) {
				n++
			}
		}
		if n >= BrowserCodesADay {
			return ErrBrowserCodeCap
		}
	}
	for i := range s.flows {
		if s.flows[i].Tenant == f.Tenant && s.flows[i].Subject == f.Subject {
			s.flows[i].spent = true
		}
	}
	// A flow starts BrowserFlowTTL before it expires.
	s.flows = append(s.flows, memoryFlow{BrowserFlow: f, started: f.ExpiresAt.Add(-BrowserFlowTTL)})
	return nil
}

func (s *MemoryBrowserFlows) Take(_ context.Context, flowHash []byte, tenant, subject, code string, now time.Time) (BrowserFlow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.flows {
		f := &s.flows[i]
		if !bytes.Equal(f.FlowHash, flowHash) {
			continue
		}
		if f.spent || f.Tenant != tenant || f.Subject != subject || !now.Before(f.ExpiresAt) {
			return BrowserFlow{}, ErrBrowserFlow
		}
		if f.Path == BrowserFlowEmail && !codeMatches(f.BrowserFlow, code) {
			f.Tries++
			if f.Tries >= BrowserFlowTries {
				f.spent = true
				return BrowserFlow{}, ErrBrowserFlowSpent
			}
			return BrowserFlow{}, ErrBrowserFlowCode
		}
		f.spent = true
		return f.BrowserFlow, nil
	}
	return BrowserFlow{}, ErrBrowserFlow
}

// PostgresBrowserFlows keeps the flows in cloud_meta.passkey_browser_flows
// (passkeys.sql).
type PostgresBrowserFlows struct {
	pool *pgxpool.Pool
}

// NewPostgresBrowserFlows wraps pool; the caller ran ApplyPasskeysSchema.
func NewPostgresBrowserFlows(pool *pgxpool.Pool) *PostgresBrowserFlows {
	return &PostgresBrowserFlows{pool: pool}
}

func (s *PostgresBrowserFlows) Start(ctx context.Context, f BrowserFlow) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("start passkey add: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// One start at a time per person, so the code cap is read and kept in one
	// step: two starts at once can't both pass it.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('passkey-browser-flow:' || $1 || ':' || $2, 0))`, f.Tenant, f.Subject); err != nil {
		return fmt.Errorf("start passkey add: %w", err)
	}
	if f.Path == BrowserFlowEmail {
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM cloud_meta.passkey_browser_flows
WHERE tenant_id = $1 AND subject = $2 AND path = 'email' AND created_at > $3`, f.Tenant, f.Subject, f.ExpiresAt.Add(-BrowserFlowTTL-24*time.Hour).UTC()).Scan(&n); err != nil {
			return fmt.Errorf("count codes sent: %w", err)
		}
		if n >= BrowserCodesADay {
			return ErrBrowserCodeCap
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE cloud_meta.passkey_browser_flows SET spent_at = NOW()
WHERE tenant_id = $1 AND subject = $2 AND spent_at IS NULL`, f.Tenant, f.Subject); err != nil {
		return fmt.Errorf("spend earlier passkey adds: %w", err)
	}
	var code []byte
	if len(f.CodeHash) > 0 {
		code = f.CodeHash
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cloud_meta.passkey_browser_flows (flow_hash, tenant_id, subject, issued_at, path, code_hash, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, f.FlowHash, f.Tenant, f.Subject, f.IssuedAt, f.Path, code, f.ExpiresAt.Add(-BrowserFlowTTL).UTC(), f.ExpiresAt.UTC()); err != nil {
		return fmt.Errorf("start passkey add: %w", err)
	}
	return tx.Commit(ctx)
}

func (s *PostgresBrowserFlows) Take(ctx context.Context, flowHash []byte, tenant, subject, code string, now time.Time) (BrowserFlow, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BrowserFlow{}, fmt.Errorf("take passkey add: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	f := BrowserFlow{FlowHash: flowHash}
	var spent *time.Time
	err = tx.QueryRow(ctx, `SELECT tenant_id, subject, issued_at, path, code_hash, tries, expires_at, spent_at
FROM cloud_meta.passkey_browser_flows WHERE flow_hash = $1 FOR UPDATE`, flowHash).
		Scan(&f.Tenant, &f.Subject, &f.IssuedAt, &f.Path, &f.CodeHash, &f.Tries, &f.ExpiresAt, &spent)
	if errors.Is(err, pgx.ErrNoRows) {
		return BrowserFlow{}, ErrBrowserFlow
	}
	if err != nil {
		return BrowserFlow{}, fmt.Errorf("take passkey add: %w", err)
	}
	if spent != nil || f.Tenant != tenant || f.Subject != subject || !now.Before(f.ExpiresAt) {
		return BrowserFlow{}, ErrBrowserFlow
	}
	if f.Path == BrowserFlowEmail && !codeMatches(f, code) {
		f.Tries++
		last := f.Tries >= BrowserFlowTries
		if _, err := tx.Exec(ctx, `UPDATE cloud_meta.passkey_browser_flows SET tries = $2,
spent_at = CASE WHEN $3 THEN $4::timestamptz ELSE NULL END WHERE flow_hash = $1`, flowHash, f.Tries, last, now.UTC()); err != nil {
			return BrowserFlow{}, fmt.Errorf("count a wrong code: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return BrowserFlow{}, err
		}
		if last {
			return BrowserFlow{}, ErrBrowserFlowSpent
		}
		return BrowserFlow{}, ErrBrowserFlowCode
	}
	if _, err := tx.Exec(ctx, `UPDATE cloud_meta.passkey_browser_flows SET spent_at = $2 WHERE flow_hash = $1`, flowHash, now.UTC()); err != nil {
		return BrowserFlow{}, fmt.Errorf("take passkey add: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return BrowserFlow{}, err
	}
	return f, nil
}

func (s *PostgresBrowserFlows) CodesSent(ctx context.Context, tenant, subject string, since time.Time) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM cloud_meta.passkey_browser_flows
WHERE tenant_id = $1 AND subject = $2 AND path = 'email' AND created_at >= $3`, tenant, subject, since.UTC()).Scan(&n); err != nil {
		return 0, fmt.Errorf("count codes sent: %w", err)
	}
	return n, nil
}
