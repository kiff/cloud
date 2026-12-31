// Package invocation records the tool calls the gateway has seen and
// the state each one is in.
//
// It is the gateway's only guard against doing an action twice: apps/api
// answers `allowed` to every retry of an approved proposal, so "forward at
// most once" holds only because exactly one caller can move an invocation
// into StateForwarding.
package invocation

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// State is where an invocation is.
type State string

const (
	StateDeciding   State = "deciding"
	StateHeld       State = "held"
	StateRefused    State = "refused"
	StateForwarding State = "forwarding"
	StateForwarded  State = "forwarded"
	StateFailed     State = "failed"
	// StateUnknown: sent to the tool, response lost. Never re-sent.
	StateUnknown State = "unknown"
)

// ErrOperationReused: the same kiff_operation_id with other arguments.
var ErrOperationReused = errors.New("invocation: operation id reused with different arguments")

// ErrNotFound: no invocation with that key.
var ErrNotFound = errors.New("invocation: not found")

// Invocation is one tool call.
type Invocation struct {
	Key          string
	TenantID     string
	CredentialID string
	AgentID      string
	Tool         string
	OperationID  string
	ArgsHash     string
	Arguments    json.RawMessage
	State        State
	ExceptionID  string
	ReviewURL    string
	Message      string
	// Reasons are the machine-readable codes for how the call ended:
	// apps/api's for a refusal, the gateway's own for a failure.
	Reasons []string
	// HoldExpiresAt is when a held call stops waiting for the owner,
	// as apps/api reported it.
	HoldExpiresAt *time.Time
	Result        json.RawMessage
	// ToolError is the tool's own error message when a delivered call
	// came back as an error; empty otherwise. Kept after the
	// result is purged.
	ToolError string
	// ToolOutcome is "done" or "error" once the gateway recorded how a
	// delivered call ended; "" when it was not recorded.
	ToolOutcome      string
	NoEffectEvidence json.RawMessage
	CreatedAt        time.Time
	ExecutionBinding json.RawMessage
	UpdatedAt        time.Time
	// VerifyEvidence is the verify read of a sent write, or nil.
	VerifyEvidence json.RawMessage
	// ConnectionRefusal is the connection's code for a call it refused
	// before sending anything (a relay tool's answer saying so); ""
	// otherwise.
	ConnectionRefusal string
	// ConnectionStopped is its code for a call it stopped part of the way: what came before ran, and nothing after; "" otherwise.
	ConnectionStopped string
	// ConnectionHeld is the connection's code for a call whose send it held
	// and handed to the person, who may still send it (planque's held_send,
	// handed); "" otherwise. Never also a refusal: nothing is known to have
	// left or not.
	ConnectionHeld string
	// HeldHand is the hand planque gave the person for a held call
	// (ConnectionHeld), and HeldEnd how it ended, as planque later answered
	// for that hand: "sent", "declined" or "expired"; "" until then. Set once.
	HeldHand, HeldEnd string
	// ProfileRevision is the connection profile the call was decided
	// under (connection profiles: a call keeps the profile it was decided under), or nil for a tool without one.
	ProfileRevision *int64
	// StatusEvidence is what the profile's status read found when the
	// call's outcome wasn't known, or nil (kiff/tafs#498).
	StatusEvidence json.RawMessage
	// KiffClass is the call's class (K4) as KIFF was told it when the call
	// was decided ("" for a call from before it was kept).
	KiffClass string
	// CheckoutBlock is a pay's checkout block as planque signed it at its
	// latest describe ({block, sig}), or nil.
	CheckoutBlock json.RawMessage
}

// Call identifies a tool call before it has a key.
type Call struct {
	TenantID     string
	CredentialID string
	AgentID      string
	Tool         string
	// OperationID is the agent's kiff_operation_id, or "".
	OperationID string
	// Arguments are the tool's arguments without kiff_operation_id.
	Arguments json.RawMessage
	// Afresh is a call KIFF knows only looks. Without an operation id it
	// joins an identical call only while that call is unfinished; after it
	// finishes, an identical call is a new invocation, so it is never
	// answered with a stale result. Any other is a retry of the first for
	// the length of the window, whatever its connection marks the tool.
	Afresh bool
	// ProfileRevision is the tool's profile in force when the call began.
	ProfileRevision *int64
	// Measure is what its amount means as decided: {unit, scale, title}.
	Measure json.RawMessage
	// KiffClass is the class (K4) the decision is asked with, kept so the
	// call's outcome line says the class KIFF was told, never one worked out
	// again later.
	KiffClass string
	// Alike is what says later that another call asks for the same change, or zero for one that's never compared.
	Alike Alike
}

// CanonicalJSON re-encodes v with object keys sorted (encoding/json
// sorts map keys), so equal arguments hash equally whatever their order.
func CanonicalJSON(raw json.RawMessage) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return []byte("{}"), nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("invocation: arguments: %w", err)
	}
	return json.Marshal(v)
}

func hash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// operationKey is the key of a call that carries an operation id. It
// never expires: a retry with the same id is the same call at any time.
func operationKey(c Call) string {
	return "tc-" + hash("op", c.CredentialID, c.Tool, c.OperationID)[:40]
}

// windowKey is the key of a call without an operation id, opened at t.
func windowKey(c Call, argsHash string, t time.Time) string {
	return "tc-" + hash("dd", c.CredentialID, c.Tool, argsHash, t.UTC().Format(time.RFC3339Nano))[:40]
}

//go:embed sql/schema.sql
var schemaSQL string

// ApplySchema creates the gateway's tables. Idempotent.
//
// The schema is created only when it is missing: CREATE SCHEMA IF NOT
// EXISTS still needs CREATE on the database, which the production gateway
// role does not hold. There the schema already exists and the role owns it
// (internal/dbrole).
func ApplySchema(ctx context.Context, pool *pgxpool.Pool) error {
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'gateway')`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := pool.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS gateway`); err != nil {
			return err
		}
	}
	_, err := pool.Exec(ctx, schemaSQL)
	return err
}

// Store is the Postgres-backed invocation store.
type Store struct {
	pool *pgxpool.Pool
	// Window is how long an identical call without an operation id is
	// treated as a retry of the first.
	Window time.Duration
	now    func() time.Time
}

// DefaultWindow is the default dedup window.
const DefaultWindow = 10 * time.Minute

// NewStore returns a store over pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, Window: DefaultWindow, now: time.Now}
}

// Pool is the store's pool (tests read raw rows through it).
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// SetClock replaces the clock (tests).
func (s *Store) SetClock(now func() time.Time) { s.now = now }

const cols = `key, tenant_id, credential_id, agent_id, tool, operation_id, args_hash, arguments,
	state, exception_id, review_url, message, reasons, result, created_at, updated_at, hold_expires_at, tool_error, tool_outcome, no_effect_evidence, execution_binding, profile_revision, verify_evidence, connection_refusal, status_evidence, kiff_class, checkout_block, connection_held, held_hand, held_end, connection_stopped`

func scan(row pgx.Row) (Invocation, error) {
	var in Invocation
	var args, result []byte
	var pins *string
	err := row.Scan(&in.Key, &in.TenantID, &in.CredentialID, &in.AgentID, &in.Tool, &in.OperationID,
		&in.ArgsHash, &args, &in.State, &in.ExceptionID, &in.ReviewURL, &in.Message, &in.Reasons, &result,
		&in.CreatedAt, &in.UpdatedAt, &in.HoldExpiresAt, &in.ToolError, &in.ToolOutcome, &in.NoEffectEvidence, &in.ExecutionBinding, &in.ProfileRevision, &in.VerifyEvidence, &in.ConnectionRefusal, &in.StatusEvidence, &in.KiffClass, &pins, &in.ConnectionHeld, &in.HeldHand, &in.HeldEnd, &in.ConnectionStopped)
	if errors.Is(err, pgx.ErrNoRows) {
		return Invocation{}, ErrNotFound
	}
	in.Arguments = args
	in.Result = result
	if pins != nil {
		in.CheckoutBlock = json.RawMessage(*pins)
	}
	return in, err
}

// PendingStates are the states kiff_pending lists: waiting on the
// owner, being sent, or sent with the outcome unknown.
var PendingStates = []string{string(StateHeld), string(StateForwarding), string(StateUnknown)}

// PendingPage is where a Pending listing goes on: after the call created
// at At with key Key, in its newest-first order.
type PendingPage struct {
	At  time.Time
	Key string
}

// Pending lists credentialID's calls in PendingStates created at or after
// since, newest first by (created_at, key), at most limit, after page when
// it is set. Only that credential's: an agent sees its own calls and no
// other's. Paging by position, not by count, never skips or repeats a call
// whatever the newer ones do between reads.
func (s *Store) Pending(ctx context.Context, credentialID string, since time.Time, page *PendingPage, limit int) ([]Invocation, error) {
	var afterAt *time.Time
	afterKey := ""
	if page != nil {
		at := page.At.UTC()
		afterAt, afterKey = &at, page.Key
	}
	rows, err := s.pool.Query(ctx, `SELECT `+cols+` FROM gateway.invocations
		WHERE credential_id = $1 AND state = ANY($2) AND created_at >= $3
		  AND ($4::timestamptz IS NULL OR (created_at, key) < ($4::timestamptz, $5::text))
		ORDER BY created_at DESC, key DESC LIMIT $6`, credentialID, PendingStates, since.UTC(), afterAt, afterKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invocation
	for rows.Next() {
		in, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// Get loads one invocation.
func (s *Store) Get(ctx context.Context, key string) (Invocation, error) {
	return scan(s.pool.QueryRow(ctx, `SELECT `+cols+` FROM gateway.invocations WHERE key = $1`, key))
}

// Begun says c's operation id names a call already begun, as Begin would find it: its own, one that joined a waiting question,
// or the key of this credential's call made without one. Whether its arguments are the same is Begin's to say.
func (s *Store) Begun(ctx context.Context, c Call) (bool, error) {
	var is bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM gateway.invocations WHERE key = $1)
		OR EXISTS (SELECT 1 FROM gateway.joined_operations WHERE key = $1)
		OR EXISTS (SELECT 1 FROM gateway.invocations WHERE key = $2 AND credential_id = $3 AND tool = $4 AND operation_id = '')`,
		operationKey(c), c.OperationID, c.CredentialID, c.Tool).Scan(&is)
	return is, err
}

// Begin returns the invocation for c: a new one in StateDeciding
// (created true), or the existing one this call is a retry of (created
// false), whatever its state. Concurrent identical calls get one
// invocation and exactly one of them gets created true.
func (s *Store) Begin(ctx context.Context, c Call) (Invocation, bool, error) {
	canon, err := CanonicalJSON(c.Arguments)
	if err != nil {
		return Invocation{}, false, err
	}
	argsHash := hash(string(canon))
	now := s.now().UTC()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Invocation{}, false, err
	}
	defer tx.Rollback(ctx)

	var key string
	if c.OperationID != "" {
		// An operation id that joined a waiting question names that call for
		// good, sent or not: its retry never becomes a call of its own.
		in, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM gateway.invocations
			WHERE key = (SELECT invocation_key FROM gateway.joined_operations WHERE key = $1)`, operationKey(c)))
		switch {
		case err == nil && in.ArgsHash != argsHash:
			return Invocation{}, false, ErrOperationReused
		case err == nil:
			return in, false, tx.Commit(ctx)
		case !errors.Is(err, ErrNotFound):
			return Invocation{}, false, err
		}
		// An operation id that is the key of this credential's own
		// call made without one names that call, so a hold kiff_pending
		// lists can be collected after the identical-call window has
		// passed. Same tool and same arguments, or it is a reused id.
		if strings.HasPrefix(c.OperationID, "tc-") {
			in, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM gateway.invocations
				WHERE key = $1 AND credential_id = $2 AND tool = $3 AND operation_id = ''`,
				c.OperationID, c.CredentialID, c.Tool))
			switch {
			case err == nil && in.ArgsHash != argsHash:
				return Invocation{}, false, ErrOperationReused
			case err == nil:
				return in, false, tx.Commit(ctx)
			case !errors.Is(err, ErrNotFound):
				return Invocation{}, false, err
			}
		}
		key = operationKey(c)
	} else {
		if c.Afresh {
			k, joined, err := s.afreshSlot(ctx, tx, c, argsHash, now)
			if err != nil {
				return Invocation{}, false, err
			}
			if joined != nil {
				return *joined, false, tx.Commit(ctx)
			}
			key = k
		} else {
			// Open a slot, or take over one whose window has passed. A
			// concurrent identical call blocks on the row lock and then
			// sees the committed slot, so it gets no row back here.
			fresh := windowKey(c, argsHash, now)
			err = tx.QueryRow(ctx, `
				INSERT INTO gateway.dedup_slots (credential_id, tool, args_hash, invocation_key, opened_at, tenant_id)
				VALUES ($1, $2, $3, $4, $5, $7)
				ON CONFLICT (credential_id, tool, args_hash) DO UPDATE
				   SET invocation_key = EXCLUDED.invocation_key, opened_at = EXCLUDED.opened_at
				 WHERE gateway.dedup_slots.opened_at <= $6
				RETURNING invocation_key`,
				c.CredentialID, c.Tool, argsHash, fresh, now, now.Add(-s.Window), c.TenantID).Scan(&key)
			if errors.Is(err, pgx.ErrNoRows) {
				if err := tx.QueryRow(ctx, `SELECT invocation_key FROM gateway.dedup_slots
					WHERE credential_id = $1 AND tool = $2 AND args_hash = $3`,
					c.CredentialID, c.Tool, argsHash).Scan(&key); err != nil {
					return Invocation{}, false, err
				}
				in, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM gateway.invocations WHERE key = $1`, key))
				if err != nil {
					return Invocation{}, false, err
				}
				return in, false, tx.Commit(ctx)
			}
			if err != nil {
				return Invocation{}, false, err
			}
		}
	}

	in, err := scan(tx.QueryRow(ctx, `
		INSERT INTO gateway.invocations
		  (key, tenant_id, credential_id, agent_id, tool, operation_id, args_hash, arguments, state, created_at, updated_at, profile_revision, measure, kiff_class, alike)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10, $11, $12, $13, $14)
		ON CONFLICT (key) DO NOTHING
		RETURNING `+cols,
		key, c.TenantID, c.CredentialID, c.AgentID, c.Tool, c.OperationID, argsHash, canon, StateDeciding, now, c.ProfileRevision, nullableJSON(c.Measure), c.KiffClass, c.Alike.hashed(c.TenantID)))
	if err == nil {
		return in, true, tx.Commit(ctx)
	}
	if !errors.Is(err, ErrNotFound) {
		return Invocation{}, false, err
	}
	// The operation id was used before.
	in, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM gateway.invocations WHERE key = $1`, key))
	if err != nil {
		return Invocation{}, false, err
	}
	if in.ArgsHash != argsHash {
		return Invocation{}, false, ErrOperationReused
	}
	return in, false, tx.Commit(ctx)
}

// maxWaiting is the most waiting calls Waiting answers: one person's, or
// one that is over and not collected yet, can stand before another's.
const maxWaiting = 5

// Waiting is the credential's held calls c is the very same call as (its
// tool and its arguments), newest first, when c is new: one with an
// operation id already begun or joined is its own call's retry, and has none.
// Whether c joins one is KIFF's to say (Join).
func (s *Store) Waiting(ctx context.Context, c Call) ([]Invocation, error) {
	if c.OperationID == "" {
		return nil, nil
	}
	canon, err := CanonicalJSON(c.Arguments)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+cols+` FROM gateway.invocations
		WHERE credential_id = $1 AND tool = $2 AND args_hash = $3 AND tenant_id = $4 AND state = 'held' AND exception_id <> ''
		  AND key <> $5
		  AND NOT EXISTS (SELECT 1 FROM gateway.invocations WHERE key = $6)
		  AND NOT EXISTS (SELECT 1 FROM gateway.joined_operations WHERE key = $6)
		ORDER BY created_at DESC, key DESC LIMIT $7`,
		c.CredentialID, c.Tool, hash(string(canon)), c.TenantID, c.OperationID, operationKey(c), maxWaiting)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invocation
	for rows.Next() {
		in, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// Alike is what tells that two calls of one operation ask for one change, once their arguments are gone: a finished call keeps
// none (Transition). Change is the whole of it; Record and Amount are the record it acts on and how much, "" where a call names
// none. Kept as hashes of the account's own.
type Alike struct {
	Change string `json:"change,omitempty"`
	Record string `json:"record,omitempty"`
	Amount string `json:"amount,omitempty"`
}

// hashed is a as it's kept, or nil for a call that isn't compared.
func (a Alike) hashed(tenant string) *Alike {
	if a == (Alike{}) {
		return nil
	}
	of := func(kind, v string) string {
		if v == "" {
			return ""
		}
		return hash("alike", kind, tenant, v)
	}
	return &Alike{Change: of("change", a.Change), Record: of("record", a.Record), Amount: of("amount", a.Amount)}
}

// Lost is the keys of the account's calls to tools that were sent, whose answer was lost, and that ask for the change a does,
// newest first, whichever agent made them: the same change whole, or the same record and amount. An amount that one of the two
// leaves out is taken for the same: what's left out is the app's to fill. in is the call that asks, never one of them.
func (s *Store) Lost(ctx context.Context, in Invocation, tools []string, a Alike) ([]string, error) {
	h := a.hashed(in.TenantID)
	if h == nil {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT key FROM gateway.invocations
		WHERE tenant_id = $1 AND state = 'unknown' AND tool = ANY($2) AND key <> $3
		  AND (alike->>'change' = $4 OR args_hash = $5
		       OR ($6 <> '' AND alike->>'record' = $6 AND ($7 = '' OR COALESCE(alike->>'amount', '') IN ('', $7))))
		ORDER BY updated_at DESC, key DESC`, in.TenantID, tools, in.Key, h.Change, in.ArgsHash, h.Record, h.Amount)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Join keeps that c, by its operation id, is the call in: every later try of
// it answers with that call's, so what runs asked for twice is done once.
func (s *Store) Join(ctx context.Context, c Call, in Invocation) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO gateway.joined_operations (key, invocation_key, tenant_id, joined_at)
		VALUES ($1, $2, $3, $4) ON CONFLICT (key) DO NOTHING`, operationKey(c), in.Key, in.TenantID, s.now().UTC())
	return err
}

// afreshSlot resolves the dedup slot for a look (Call.Afresh) without an
// operation id. An identical one joins the slot's call only
// while that call is unfinished (deciding, held, forwarding), whatever
// the time; otherwise the call gets a new key. It returns the call to
// join, or the key for a new call with the slot already pointing at it.
//
// Each step is its own statement, after the slot row is locked, so the
// state read sees what a concurrent identical call committed. (A
// condition inside ON CONFLICT DO UPDATE would read the statement's
// older snapshot and miss it.)
func (s *Store) afreshSlot(ctx context.Context, tx pgx.Tx, c Call, argsHash string, now time.Time) (string, *Invocation, error) {
	fresh := windowKey(c, argsHash, now)
	var key string
	err := tx.QueryRow(ctx, `
		INSERT INTO gateway.dedup_slots (credential_id, tool, args_hash, invocation_key, opened_at, tenant_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (credential_id, tool, args_hash) DO NOTHING
		RETURNING invocation_key`,
		c.CredentialID, c.Tool, argsHash, fresh, now, c.TenantID).Scan(&key)
	if err == nil {
		return key, nil, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT invocation_key FROM gateway.dedup_slots
		WHERE credential_id = $1 AND tool = $2 AND args_hash = $3 FOR UPDATE`,
		c.CredentialID, c.Tool, argsHash).Scan(&key); err != nil {
		return "", nil, err
	}
	in, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM gateway.invocations WHERE key = $1`, key))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return "", nil, err
	}
	if err == nil {
		switch in.State {
		case StateDeciding, StateHeld, StateForwarding:
			return "", &in, nil
		}
	}
	// Derived from the key it replaces, so it differs from it even when
	// both calls carry the same timestamp.
	next := "tc-" + hash("ro-next", key, now.UTC().Format(time.RFC3339Nano))[:40]
	if _, err := tx.Exec(ctx, `UPDATE gateway.dedup_slots SET invocation_key = $4, opened_at = $5
		WHERE credential_id = $1 AND tool = $2 AND args_hash = $3`,
		c.CredentialID, c.Tool, argsHash, next, now); err != nil {
		return "", nil, err
	}
	return next, nil, nil
}

// Update is what a transition writes besides the state.
type Update struct {
	ExceptionID string
	ReviewURL   string
	Message     string
	// Reasons replace the recorded ones when non-nil.
	Reasons []string
	// HoldExpiresAt replaces the recorded one when non-nil.
	HoldExpiresAt *time.Time
	Result        json.RawMessage
	// ToolError replaces the recorded one when non-empty.
	ToolError string
	// ToolOutcome ("done" or "error") replaces the recorded one when
	// non-empty.
	ToolOutcome      string
	NoEffectEvidence json.RawMessage
	ExecutionBinding json.RawMessage
	// VerifyPending marks, with the transition itself, a sent write whose
	// verify read hasn't been recorded yet: until it is, its operation
	// counts as paused once the read is overdue (connection profiles: the verify read).
	VerifyPending bool
	// ConnectionRefusal replaces the recorded one when non-empty: the
	// connection's code for a call it refused before sending anything.
	ConnectionRefusal string
	// ConnectionStopped replaces the recorded one when non-empty: its code for a call it stopped part of the way.
	ConnectionStopped string
	// ConnectionHeld replaces the recorded one when non-empty: the
	// connection's code for a call whose send it handed to the person.
	ConnectionHeld string
	// HeldHand replaces the recorded one when non-empty: the hand it gave.
	HeldHand string
	// StatusEvidence is what the profile's status read found, kept once:
	// the call was found at the vendor by its operation id (kiff/tafs#498).
	StatusEvidence json.RawMessage
	// Made is the hash of the id of the record the call made (contract.MadeRecord), kept once: "" where it made none, or that can't
	// be said.
	Made string
}

// ReasonGatewayRestarted is recorded when a stale in-flight invocation
// is resolved.
const ReasonGatewayRestarted = "gateway_restarted"

// Messages recorded when a stale in-flight invocation is resolved.
const (
	StaleDecidingMessage = "KIFF lost track of this call before sending it (the gateway restarted), so it was not sent to the tool. " +
		"Retry with a new kiff_operation_id."
	StaleForwardingMessage = "This call was being sent to the tool when the gateway restarted, so whether the tool received it is unknown. " +
		"KIFF will not send it again; check the tool before retrying with a new kiff_operation_id."
)

// RecoverStale resolves in-flight invocations whose last update is at or
// before staleBefore, which only happens when the process handling them
// died: deciding becomes failed (nothing was sent), forwarding becomes
// unknown (it may have been sent; it is never re-sent). key "" sweeps
// every stale row. A live handler that later tries to move the row loses
// the conditional update, so nothing is overwritten silently.
func (s *Store) RecoverStale(ctx context.Context, key string, staleBefore time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE gateway.invocations
		   SET state = CASE state WHEN 'deciding' THEN 'failed' ELSE 'unknown' END,
		       arguments = '{}'::jsonb,
		       message = CASE state WHEN 'deciding' THEN $3 ELSE $4 END,
		       reasons = ARRAY[$6::text],
		       updated_at = $5
		 WHERE state IN ('deciding', 'forwarding') AND updated_at <= $1 AND ($2 = '' OR key = $2)`,
		staleBefore, key, StaleDecidingMessage, StaleForwardingMessage, s.now().UTC(), ReasonGatewayRestarted)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// finishedStates are the states a call never leaves. A finished call is
// never forwarded again, so its arguments are dropped when it gets there:
// args_hash still detects a reused operation id and an identical repeat,
// and nothing else reads them (DATA_MINIMIZATION.md in kiff-plugins).
var finishedStates = []string{string(StateRefused), string(StateForwarded), string(StateFailed), string(StateUnknown)}

// PurgeResults drops the tool's own result from forwarded calls that
// finished at or before before. A retry after that is told the call was
// sent, without the result; it is still never sent again.
func (s *Store) PurgeResults(ctx context.Context, before time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE gateway.invocations SET result = NULL
		 WHERE result IS NOT NULL AND state = $2 AND updated_at <= $1`, before, string(StateForwarded))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Transition moves key from one of from to to, and reports whether this
// caller made the move. Only one concurrent caller can win a given move,
// which is what makes forwarding at most once.
func (s *Store) Transition(ctx context.Context, key string, from []State, to State, u Update) (bool, error) {
	fromS := make([]string, len(from))
	for i, f := range from {
		fromS[i] = string(f)
	}
	var result any
	if len(u.Result) > 0 {
		result = []byte(u.Result)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE gateway.invocations
		   SET state = $3,
		       exception_id = CASE WHEN $4 = '' THEN exception_id ELSE $4 END,
		       review_url   = CASE WHEN $5 = '' THEN review_url ELSE $5 END,
		       arguments = CASE WHEN $3 = ANY($11) THEN '{}'::jsonb ELSE arguments END,
		       message = $6, result = COALESCE($7::jsonb, result), updated_at = $8,
		       reasons = COALESCE($9::text[], reasons),
		       hold_expires_at = COALESCE($10::timestamptz, hold_expires_at),
		       tool_error = CASE WHEN $12 = '' THEN tool_error ELSE $12 END,
		       tool_outcome = CASE WHEN $13 = '' THEN tool_outcome ELSE $13 END,
		       no_effect_evidence = COALESCE(no_effect_evidence, $14::jsonb),
		       execution_binding = COALESCE(execution_binding, $15::jsonb),
		       verify_evidence = CASE WHEN $16 THEN COALESCE(verify_evidence, '{"result":"pending"}'::jsonb) ELSE verify_evidence END,
		       connection_refusal = CASE WHEN $17 = '' THEN connection_refusal ELSE $17 END,
		       status_evidence = COALESCE(status_evidence, $18::jsonb),
		       connection_held = CASE WHEN $19 = '' THEN connection_held ELSE $19 END,
		       held_hand = CASE WHEN $20 = '' THEN held_hand ELSE $20 END,
		       connection_stopped = CASE WHEN $21 = '' THEN connection_stopped ELSE $21 END,
		       made = CASE WHEN made = '' THEN $22 ELSE made END
		 WHERE key = $1 AND state = ANY($2)`,
		key, fromS, string(to), u.ExceptionID, u.ReviewURL, u.Message, result, s.now().UTC(), u.Reasons, u.HoldExpiresAt, finishedStates, u.ToolError, u.ToolOutcome, nullableJSON(u.NoEffectEvidence), nullableJSON(u.ExecutionBinding), u.VerifyPending, u.ConnectionRefusal, nullableJSON(u.StatusEvidence), u.ConnectionHeld, u.HeldHand, u.ConnectionStopped, u.Made)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func nullableJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return []byte(raw)
}

// BindExecution records the executor before sending, without claiming
// forwarding a second time or extending its original recovery lease.
// ProbationCalls is how many sent calls of an untried money operation the
// owner confirms, per profile revision (connection profiles: probation).
const ProbationCalls = 3

// MarkProbation marks a sent call for the owner to confirm, while fewer
// than ProbationCalls of its tool, under its profile revision, are marked.
// A lock per account and tool keeps two calls from taking the last one.
func (s *Store) MarkProbation(ctx context.Context, key string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var tenant, tool string
	if err := tx.QueryRow(ctx, `SELECT tenant_id, tool FROM gateway.invocations WHERE key = $1`, key).Scan(&tenant, &tool); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('probation:' || $1 || ':' || $2))`, tenant, tool); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway.invocations i SET probation = true
		WHERE i.key = $1 AND i.state = 'forwarded' AND NOT i.probation
		  AND (SELECT count(*) FROM gateway.invocations p WHERE p.tenant_id = i.tenant_id AND p.tool = i.tool
		       AND p.profile_revision IS NOT DISTINCT FROM i.profile_revision AND p.probation) < $2`, key, ProbationCalls); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RecordVerify keeps a forwarded call's verify read (connection profiles: the verify read), once: a second one for the same call changes nothing.
func (s *Store) RecordVerify(ctx context.Context, key string, evidence json.RawMessage) error {
	_, err := s.pool.Exec(ctx, `UPDATE gateway.invocations SET verify_evidence = $2::jsonb
		WHERE key = $1 AND state = 'forwarded' AND (verify_evidence IS NULL OR verify_evidence->>'result' = 'pending')`, key, []byte(evidence))
	return err
}

// MaxDescribes is the most times a pay's checkout is described: planque reads
// a describe's n up to 9999.
const MaxDescribes = 9999

// ErrDescribesSpent: a pay's checkout was described MaxDescribes times.
var ErrDescribesSpent = errors.New("invocation: the pay's checkout was described as many times as it can be")

// NextDescribe counts a describe again of a pay's checkout and returns its n,
// from 2 (the first describe is the pay's own, uncounted), each n once: two
// retries at once never share one.
func (s *Store) NextDescribe(ctx context.Context, key string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `UPDATE gateway.invocations SET checkout_describes = LEAST(checkout_describes + 1, $2)
		WHERE key = $1 RETURNING checkout_describes`, key, MaxDescribes+1).Scan(&n)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, ErrNotFound
	case err != nil:
		return 0, err
	case n > MaxDescribes:
		return 0, ErrDescribesSpent
	}
	return n, nil
}

// KeepCheckoutBlock keeps a pay's checkout block from its latest describe,
// replacing an earlier one: a retry sends it again until it expires.
func (s *Store) KeepCheckoutBlock(ctx context.Context, key string, block json.RawMessage) error {
	if len(block) == 0 {
		return errors.New("invocation: a checkout block is required")
	}
	tag, err := s.pool.Exec(ctx, `UPDATE gateway.invocations SET checkout_block = $2 WHERE key = $1`, key, string(block))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) BindExecution(ctx context.Context, key string, binding json.RawMessage) (bool, error) {
	if len(binding) == 0 {
		return false, errors.New("invocation: executor binding is required")
	}
	tag, err := s.pool.Exec(ctx, `UPDATE gateway.invocations
	 SET execution_binding=COALESCE(execution_binding,$2::jsonb)
	 WHERE key=$1 AND state='forwarding'
	 AND (execution_binding IS NULL OR execution_binding=$2::jsonb)`, key, []byte(binding))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ObjectClaim is who holds an object for one kind of action
// (gateway.object_claims): Won when the asking agent holds it now; else
// the holding agent, its call and that call's state.
type ObjectClaim struct {
	Won    bool
	Agent  string
	Holder string
	State  State
}

// ClaimObject takes the claim on (tenant, kind, object) for agent's call
// key. The asking agent wins when no other agent's claim counts: one
// counts while any of its holders' calls is deciding, forwarding or held,
// taken within lease (a held call until its hold expires, when it has one).
// The same agent wins too, and its call joins the holders, so its own later
// call never hands the object away while an earlier one still counts.
// Serialized per object, so two agents asking at once can't both win.
func (s *Store) ClaimObject(ctx context.Context, tenant, kind, object, agent, key string, lease time.Duration) (ObjectClaim, error) {
	if tenant == "" || kind == "" || object == "" || agent == "" || key == "" {
		return ObjectClaim{}, errors.New("invocation: an object claim names its tenant, kind, object, agent and call")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ObjectClaim{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('object_claim' || chr(10) || $1 || chr(10) || $2 || chr(10) || $3, 0))`,
		tenant, kind, object); err != nil {
		return ObjectClaim{}, err
	}
	now := s.now().UTC()
	rows, err := tx.Query(ctx, `SELECT c.agent_id, c.holder, c.taken_at, i.state, i.hold_expires_at
		FROM gateway.object_claims c LEFT JOIN gateway.invocations i ON i.key = c.holder
		WHERE c.tenant_id = $1 AND c.kind = $2 AND c.object = $3 ORDER BY c.taken_at, c.holder`, tenant, kind, object)
	if err != nil {
		return ObjectClaim{}, err
	}
	// The holders whose call still counts: all of one agent's, while any does.
	// Never nil: holder = ANY(NULL) would keep every row.
	live := []string{}
	for rows.Next() {
		var cur ObjectClaim
		var takenAt time.Time
		var state *string
		var holdExpires *time.Time
		if err := rows.Scan(&cur.Agent, &cur.Holder, &takenAt, &state, &holdExpires); err != nil {
			rows.Close()
			return ObjectClaim{}, err
		}
		if state == nil || !claimCounts(State(*state), takenAt, holdExpires, now, lease) {
			continue
		}
		if cur.Agent != agent {
			rows.Close()
			cur.State = State(*state)
			return cur, nil
		}
		live = append(live, cur.Holder)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return ObjectClaim{}, err
	}
	// Holders that no longer count go, another agent's included: the claim is this agent's now.
	if _, err := tx.Exec(ctx, `DELETE FROM gateway.object_claims
		WHERE tenant_id = $1 AND kind = $2 AND object = $3 AND NOT (holder = ANY($4))`, tenant, kind, object, live); err != nil {
		return ObjectClaim{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO gateway.object_claims (tenant_id, kind, object, agent_id, holder, taken_at)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (tenant_id, kind, object, holder) DO NOTHING`,
		tenant, kind, object, agent, key, now); err != nil {
		return ObjectClaim{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ObjectClaim{}, err
	}
	return ObjectClaim{Won: true, Agent: agent, Holder: key, State: StateDeciding}, nil
}

// claimCounts reports whether a claim whose holder's call is in state,
// taken at taken, still holds the object at now.
func claimCounts(state State, taken time.Time, holdExpires *time.Time, now time.Time, lease time.Duration) bool {
	switch state {
	case StateHeld:
		if holdExpires != nil {
			return holdExpires.After(now)
		}
		return taken.Add(lease).After(now)
	case StateDeciding, StateForwarding:
		return taken.Add(lease).After(now)
	}
	return false
}

// HeldByHand is the tenant's held call whose send was handed to the person
// as hand, not yet ended; ErrNotFound when there is none.
func (s *Store) HeldByHand(ctx context.Context, tenant, hand string) (Invocation, error) {
	return scan(s.pool.QueryRow(ctx, `SELECT `+cols+` FROM gateway.invocations
		WHERE tenant_id = $1 AND held_hand = $2 AND held_hand <> '' AND connection_held <> '' AND held_end = '' AND state = $3
		ORDER BY updated_at DESC LIMIT 1`, tenant, hand, string(StateForwarded)))
}

// How often an open hand is asked about: first after handAskedFrom, then each time as long again has passed since it was handed (a
// minute, two, four …), so one that ends is heard of soon and one that nobody can tell the end of is asked a dozen times, and not
// once handAskedUntil has passed.
const (
	handAskedFrom  = time.Minute
	handAskedUntil = 7 * 24 * time.Hour
)

// OpenHands are at most limit handed sends, of any account, that have no end yet and are due to be asked about, the oldest first.
// Each is marked as asked now before it's returned, so that two gateways side by side don't ask about the same one.
func (s *Store) OpenHands(ctx context.Context, limit int) ([]Invocation, error) {
	now := s.now().UTC()
	rows, err := s.pool.Query(ctx, `UPDATE gateway.invocations SET held_asked_at = $1 WHERE key IN (
		SELECT key FROM gateway.invocations
		 WHERE held_hand <> '' AND held_end = '' AND connection_held <> '' AND state = $2 AND updated_at <= $3 AND updated_at > $4
		   AND (held_asked_at IS NULL OR held_asked_at < updated_at OR $1 - held_asked_at >= held_asked_at - updated_at)
		 ORDER BY updated_at LIMIT $5 FOR UPDATE SKIP LOCKED)
		RETURNING `+cols, now, string(StateForwarded), now.Add(-handAskedFrom), now.Add(-handAskedUntil), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invocation
	for rows.Next() {
		in, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// EndHeld records how key's handed send ended, once, and reports whether
// this caller recorded it. A call that isn't held for the person, or whose
// end is recorded already, is left as it is.
func (s *Store) EndHeld(ctx context.Context, key, end string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE gateway.invocations SET held_end = $2, updated_at = $3
		WHERE key = $1 AND connection_held <> '' AND held_end = '' AND state = $4`, key, end, s.now().UTC(), string(StateForwarded))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
