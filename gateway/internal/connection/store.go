// Package connection manages the remote MCP tools an account connects to
// the gateway: adding, testing, listing and removing them,
// and storing their credentials encrypted.
package connection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/secret"
)

// ErrNotFound: the account has no connection by that name.
var ErrNotFound = errors.New("connection: not found")

// ErrExists: the account already has a connection by that name.
var ErrExists = errors.New("connection: a tool with this name is already connected")

// Connection is one connected tool, without its credential.
type Connection struct {
	Name string `json:"name"`
	// Title is the name people see: the vendor's MCP title, or its tool's
	// name in words.
	Title string `json:"title"`
	// VendorTool is the tool's own name at its vendor, when the connector
	// that relays it names it ("create_refund" behind planque's
	// "create_refund_repg"), so people read the tool, not a relay's name
	// for it (the vendor tool's own name). Empty for a tool connected directly.
	VendorTool string `json:"vendor_tool,omitempty"`
	// App is the app the tool belongs to, when the connector names it
	// (K4): its calls are classed by that app's reviewed table.
	App string `json:"app,omitempty"`
	// AppName is the app's name for people (contract.Connection.AppName).
	AppName string `json:"app_name,omitempty"`
	// DestructiveHint: the vendor marks the tool destructive (K4); it
	// only raises the tool's class.
	DestructiveHint bool `json:"destructive_hint,omitempty"`
	// VendorPins: what the relay sets in the vendor's body, signed into
	// the permit for a tenant on KIFF_SIGN_PINS.
	VendorPins []gateway.VendorPin `json:"vendor_pins,omitempty"`
	// DraftFixed: the relay's evidence that the tool creates a draft and
	// leaves nothing to send it; KIFF lowers it on its own terms (gateway
	// Tool.draftFixed). Kept only for a relay's tool, as VendorPins is.
	DraftFixed *gateway.DraftFixed `json:"draft_fixed,omitempty"`
	// VendorArgs: the relay says the arguments the tool takes are the vendor's
	// own, and all that's sent (contract.Connection.VendorArgs).
	VendorArgs bool `json:"vendor_args,omitempty"`
	// NoSignIn: the relay says that the tool's server asks no sign-in (contract.Connection.NoSignIn).
	NoSignIn bool `json:"no_sign_in,omitempty"`
	// ReachesOnly are the addresses its relay says each call goes to alone (contract.Registration.ReachesOnly).
	ReachesOnly []string `json:"reaches_only,omitempty"`
	// Calls is where its calls go, on a person's own key (contract.Registration.Calls).
	Calls        *gateway.VendorCall `json:"calls,omitempty"`
	Description  string              `json:"description"`
	URL          string              `json:"url"`
	UpstreamTool string              `json:"tool"`
	AmountArg    string              `json:"amount_argument,omitempty"`
	AmountUnit   string              `json:"amount_unit,omitempty"`
	AmountScale  int                 `json:"amount_scale,omitempty"`
	// AmountFormat is "decimal_string" for an amount the tool takes as
	// text, counted in minor units at AmountScale; "" for a whole number.
	AmountFormat   string `json:"amount_format,omitempty"`
	IdempotencyArg string `json:"idempotency_argument,omitempty"`
	// ResourceArg is the string argument naming what a call is on,
	// sent to KIFF so a Card's resource scope can read it.
	ResourceArg string `json:"resource_argument,omitempty"`
	// AmountPath and ResourcePath say where the call carries the amount and
	// the resource when they are nested ("parameters.amount"); FixedArgs are
	// arguments KIFF always sends and the agent can't set.
	AmountPath        string          `json:"amount_path,omitempty"`
	ResourcePath      string          `json:"resource_path,omitempty"`
	FixedArgs         json.RawMessage `json:"fixed_arguments,omitempty"`
	OutcomeContract   string          `json:"outcome_contract,omitempty"`
	OutcomeLookupTool string          `json:"outcome_lookup_tool,omitempty"`
	// UnitLookup is the read that says which unit a call is in, so a call
	// in another unit than AmountUnit is refused.
	UnitLookup *gateway.UnitLookup `json:"unit_lookup,omitempty"`
	// AmountLookup is the read that says a call's amount, for a tool whose
	// calls don't carry one.
	AmountLookup *gateway.UnitLookup `json:"amount_lookup,omitempty"`
	// RecipientLookup is the read that says whether a send's recipient
	// wrote in, made at the call.
	RecipientLookup *gateway.RecipientLookup `json:"recipient_lookup,omitempty"`
	// HandOver marks a read whose answer comes with the ways in it holds
	// (contract.Registration.HandOver): each of its calls asks.
	HandOver bool `json:"hand_over,omitempty"`
	// ReadOnly is the owner's declaration that the tool only reads.
	ReadOnly bool `json:"read_only"`
	// Control marks the account's own control server (kiff/tafs#206):
	// verify mode, connected by a person, and granted to setup_reader too.
	// Set only when the tool is connected.
	Control bool `json:"control,omitempty"`
	// Mode is who holds the downstream credential: sealed,
	// verify or relay. Audience is what the tool or relay expects in the
	// execution permit; empty for sealed.
	Mode          string          `json:"mode"`
	Audience      string          `json:"audience,omitempty"`
	HasCredential bool            `json:"has_credential"`
	InputSchema   json.RawMessage `json:"input_schema"`
	// OutputSchema is the output schema the tool's server listed at
	// connect, or nil: a read whose output schema hands out access asks
	// every call (gateway answerHandsOut).
	OutputSchema json.RawMessage `json:"output_schema,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
	// CreatedBy is the KIFF key that connected the tool, or "" for a
	// person. A connector key manages only its own.
	CreatedBy string `json:"-"`
	// ProfileRevision is the owner-approved profile in force (connection profiles),
	// or nil while the settings above stand alone.
	ProfileRevision *int64 `json:"profile_revision,omitempty"`
	// Paused says why its verify read paused it; nothing is sent through it
	// until the owner resumes it. "" when it runs.
	Paused string `json:"paused,omitempty"`
	// Class, ClassFloor and ClassUnknown are KIFF's class record for the tool,
	// as stored when it was connected (classOf, gateway.ClassRecord): its class,
	// the lowest kind a Card may sign for it, and whether no rule or reviewed row
	// says what it does. Served so a builder of the account's Cards reads the
	// class KIFF holds, never one it guesses from a name. A row stored before
	// the class record was kept has no floor, and is served unknown, never as
	// known with no floor. Read only: no request sets them.
	Class        string `json:"class"`
	ClassFloor   string `json:"class_floor"`
	ClassUnknown bool   `json:"class_unknown"`
}

// Store keeps connections in gateway.tools.
type Store struct {
	Pool *pgxpool.Pool
	Keys *secret.Keyring
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const cols = `name, description, upstream_url, upstream_tool, amount_arg, amount_unit, amount_scale, idempotency_arg, read_only,
	mode, audience, credential IS NOT NULL, input_schema, created_at, updated_at, outcome_contract, outcome_lookup_tool, resource_arg,
	amount_path, resource_path, fixed_args, created_by, title, unit_lookup, control, vendor_tool, amount_lookup, profile_revision, amount_format, app, app_name, destructive_hint, vendor_pins, draft_fixed, vendor_args, no_sign_in, output_schema,
	COALESCE(NULLIF(gateway.tools.paused_reason, ''),
		(SELECT CASE WHEN i.verify_evidence->>'result' = 'pending' THEN 'the check of an earlier call hasn''t finished'
		             ELSE 'a check of an earlier call didn''t hold' END
		 FROM gateway.invocations i
		 WHERE i.tenant_id = gateway.tools.tenant_id AND i.tool = gateway.tools.name AND i.verify_evidence IS NOT NULL
		   AND i.updated_at > COALESCE(gateway.tools.resumed_at, '-infinity'::timestamptz)
		   AND i.verify_evidence->>'result' IN ('mismatch', 'unreadable', 'pending')
		 ORDER BY i.updated_at DESC LIMIT 1), ''),
	class, class_floor, (class_unknown OR class_floor = ''), recipient_lookup, hand_over, calls, reaches_only`

func scanConn(row pgx.Row) (Connection, error) {
	var c Connection
	var schema, fixed, unit, amount, pins, draft, output, recipient, calls, reaches []byte
	err := row.Scan(&c.Name, &c.Description, &c.URL, &c.UpstreamTool, &c.AmountArg, &c.AmountUnit, &c.AmountScale, &c.IdempotencyArg, &c.ReadOnly,
		&c.Mode, &c.Audience, &c.HasCredential, &schema, &c.CreatedAt, &c.UpdatedAt, &c.OutcomeContract, &c.OutcomeLookupTool, &c.ResourceArg,
		&c.AmountPath, &c.ResourcePath, &fixed, &c.CreatedBy, &c.Title, &unit, &c.Control, &c.VendorTool, &amount, &c.ProfileRevision, &c.AmountFormat, &c.App, &c.AppName, &c.DestructiveHint, &pins, &draft, &c.VendorArgs, &c.NoSignIn, &output, &c.Paused,
		&c.Class, &c.ClassFloor, &c.ClassUnknown, &recipient, &c.HandOver, &calls, &reaches)
	c.InputSchema = schema
	if len(output) > 0 {
		c.OutputSchema = output
	}
	if err == nil {
		c.VendorPins, err = gateway.DecodeVendorPins(pins)
	}
	if err == nil && len(draft) > 0 {
		var d gateway.DraftFixed
		if err = json.Unmarshal(draft, &d); err == nil {
			c.DraftFixed = &d
		}
	}
	if err == nil && len(reaches) > 0 {
		err = json.Unmarshal(reaches, &c.ReachesOnly)
	}
	if err == nil && len(calls) > 0 {
		var at gateway.VendorCall
		if err = json.Unmarshal(calls, &at); err == nil {
			c.Calls = &at
		}
	}
	if len(fixed) > 0 {
		c.FixedArgs = fixed
	}
	if err == nil && len(unit) > 0 {
		var l gateway.UnitLookup
		if err = json.Unmarshal(unit, &l); err == nil {
			c.UnitLookup = &l
		}
	}
	if err == nil && len(amount) > 0 {
		var l gateway.UnitLookup
		if err = json.Unmarshal(amount, &l); err == nil {
			c.AmountLookup = &l
		}
	}
	if err == nil && len(recipient) > 0 {
		var l gateway.RecipientLookup
		if err = json.Unmarshal(recipient, &l); err == nil {
			c.RecipientLookup = &l
		}
	}
	return c, err
}

func list(ctx context.Context, q querier, tenantID string) ([]Connection, error) {
	rows, err := q.Query(ctx, `SELECT `+cols+` FROM gateway.tools WHERE tenant_id = $1 ORDER BY name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Connection{}
	for rows.Next() {
		c, err := scanConn(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// List returns the account's connections.
func (s *Store) List(ctx context.Context, tenantID string) ([]Connection, error) {
	return list(ctx, s.Pool, tenantID)
}

// Get returns one connection.
func (s *Store) Get(ctx context.Context, tenantID, name string) (Connection, error) {
	c, err := scanConn(s.Pool.QueryRow(ctx, `SELECT `+cols+` FROM gateway.tools WHERE tenant_id = $1 AND name = $2`, tenantID, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return Connection{}, ErrNotFound
	}
	return c, err
}

// Credential decrypts the account's credential for a tool, or "" when the
// tool has none. A row sealed for another account or tool does not open.
func (s *Store) Credential(ctx context.Context, tenantID, name string) (string, error) {
	var keyID string
	var sealed []byte
	err := s.Pool.QueryRow(ctx, `SELECT credential_key_id, credential FROM gateway.tools WHERE tenant_id = $1 AND name = $2`,
		tenantID, name).Scan(&keyID, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil || sealed == nil {
		return "", err
	}
	return s.Keys.Open(tenantID, name, keyID, sealed)
}

// openCredential is the tool's credential, opened, and the sealed bytes it
// was opened from, read once, so a change can check under the account's
// lock that the credential is still the one used; "" and nil for a tool
// that keeps none (verify mode).
func (s *Store) openCredential(ctx context.Context, tenantID, name string) (string, []byte, error) {
	var keyID string
	var sealed []byte
	err := s.Pool.QueryRow(ctx, `SELECT credential_key_id, credential FROM gateway.tools WHERE tenant_id = $1 AND name = $2`,
		tenantID, name).Scan(&keyID, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil || sealed == nil {
		return "", nil, err
	}
	cred, err := s.Keys.Open(tenantID, name, keyID, sealed)
	return cred, sealed, err
}

// sealedCredential is the tool's sealed credential as the change sees it,
// nil when it keeps none.
func (t *Tx) sealedCredential(ctx context.Context, name string) ([]byte, error) {
	var sealed []byte
	err := t.tx.QueryRow(ctx, `SELECT credential FROM gateway.tools WHERE tenant_id = $1 AND name = $2`, t.tenantID, name).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return sealed, err
}

// Tx is a change to an account's connections in progress.
type Tx struct {
	tx       pgx.Tx
	s        *Store
	tenantID string
}

// Change runs fn while holding the account's connection lock, then calls
// apply with the account's tools as they will be committed. If apply
// fails, nothing is committed, so the stored tools and the contract
// applied to apps/api cannot drift apart.
func (s *Store) Change(ctx context.Context, tenantID string, fn func(*Tx) error, apply func([]gateway.Tool) error) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('gateway.tools:' || $1))`, tenantID); err != nil {
		return err
	}
	t := &Tx{tx: tx, s: s, tenantID: tenantID}
	if err := fn(t); err != nil {
		return err
	}
	conns, err := list(ctx, tx, tenantID)
	if err != nil {
		return err
	}
	tools := make([]gateway.Tool, 0, len(conns))
	for _, c := range conns {
		tools = append(tools, toolOf(c))
	}
	if err := apply(tools); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Insert adds a connection, sealing credential when it is not empty.
func (t *Tx) Insert(ctx context.Context, c Connection, credential string) error {
	keyID, sealed, err := t.seal(c.Name, credential)
	if err != nil {
		return err
	}
	rec := recordOf(t.tenantID, c)
	tag, err := t.tx.Exec(ctx, `
		INSERT INTO gateway.tools (tenant_id, name, description, input_schema, upstream_url, upstream_tool,
		                           amount_arg, idempotency_arg, credential_key_id, credential, read_only,
		                           amount_unit, amount_scale, mode, audience, outcome_contract, outcome_lookup_tool, resource_arg,
		                           amount_path, resource_path, fixed_args, created_by, title, unit_lookup, control, vendor_tool, amount_lookup, amount_format, app, destructive_hint, vendor_pins, class, class_opens, class_conditioned, class_unknown, class_unproved, class_floor, class_known, output_schema, class_hands_out, draft_fixed, amount_unit_said, class_sheds, vendor_args, hand_over, app_name, class_platform, calls, reaches_only, class_reaches, class_said_of, class_plain, no_sign_in, class_runs_text, class_by_itself)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32, $33, $34, $35, $36, $37, $38, $39, $40, $41, $42, $43, $44, $45, $46, $47, $48, $49, $50, $51, $52, $53, $54, $55)
		ON CONFLICT (tenant_id, name) DO NOTHING`,
		t.tenantID, c.Name, c.Description, []byte(c.InputSchema), c.URL, c.UpstreamTool,
		c.AmountArg, c.IdempotencyArg, keyID, sealed, c.ReadOnly, c.AmountUnit, c.AmountScale, modeOrSealed(c.Mode), c.Audience, c.OutcomeContract, c.OutcomeLookupTool, c.ResourceArg,
		c.AmountPath, c.ResourcePath, nullJSON(c.FixedArgs), c.CreatedBy, c.Title, unitJSON(c.UnitLookup), c.Control, c.VendorTool, unitJSON(c.AmountLookup), c.AmountFormat, c.App, c.DestructiveHint, pinsJSON(c.VendorPins), rec.Class, rec.Opens, rec.Conditioned, rec.Unknown, rec.Unproved, rec.Floor, rec.Known, nullJSON(c.OutputSchema), rec.HandsOut, draftJSON(c.DraftFixed), rec.UnitSaid, rec.Sheds, c.VendorArgs, c.HandOver, c.AppName, rec.Platform, callsJSON(c.Calls), listJSON(c.ReachesOnly), rec.Reaches, rec.SaidOf, rec.Plain, c.NoSignIn, rec.RunsText, rec.ByItself)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrExists
	}
	if c.RecipientLookup != nil {
		b, _ := json.Marshal(c.RecipientLookup)
		if _, err := t.tx.Exec(ctx, `UPDATE gateway.tools SET recipient_lookup = $3 WHERE tenant_id = $1 AND name = $2`, t.tenantID, c.Name, b); err != nil {
			return err
		}
	}
	return nil
}

// SetCredential replaces a connection's credential; "" removes it.
func (t *Tx) SetCredential(ctx context.Context, name, credential string) error {
	keyID, sealed, err := t.seal(name, credential)
	if err != nil {
		return err
	}
	tag, err := t.tx.Exec(ctx, `UPDATE gateway.tools SET credential_key_id = $3, credential = $4, updated_at = now()
		WHERE tenant_id = $1 AND name = $2`, t.tenantID, name, keyID, sealed)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetMode changes who holds a connection's downstream credential, and
// the URL it is reached at (the relay's, in relay mode). The caller
// replaces the credential in the same change.
func (t *Tx) SetMode(ctx context.Context, name, mode, audience, url string) error {
	tag, err := t.tx.Exec(ctx, `UPDATE gateway.tools SET mode = $3, audience = $4, upstream_url = $5, updated_at = now()
		WHERE tenant_id = $1 AND name = $2`, t.tenantID, name, modeOrSealed(mode), audience, url)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Get reads one connection inside the change, under the account's lock.
func (t *Tx) Get(ctx context.Context, name string) (Connection, error) {
	c, err := scanConn(t.tx.QueryRow(ctx, `SELECT `+cols+` FROM gateway.tools WHERE tenant_id = $1 AND name = $2`, t.tenantID, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return Connection{}, ErrNotFound
	}
	return c, err
}

// SetSettings changes what KIFF checks on a connection: its
// resource argument and its no-effect outcome contract with the status
// lookup that depends on it.
func (t *Tx) SetSettings(ctx context.Context, name, resourceArg, outcomeContract, outcomeLookupTool string) error {
	tag, err := t.tx.Exec(ctx, `UPDATE gateway.tools SET resource_arg = $3, outcome_contract = $4, outcome_lookup_tool = $5, updated_at = now()
		WHERE tenant_id = $1 AND name = $2`, t.tenantID, name, resourceArg, outcomeContract, outcomeLookupTool)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func modeOrSealed(m string) string {
	if m == "" {
		return gateway.ModeSealed
	}
	return m
}

// Delete removes a connection.
func (t *Tx) Delete(ctx context.Context, name string) error {
	tag, err := t.tx.Exec(ctx, `DELETE FROM gateway.tools WHERE tenant_id = $1 AND name = $2`, t.tenantID, name)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (t *Tx) seal(name, credential string) (string, []byte, error) {
	if credential == "" {
		return "", nil, nil
	}
	return t.s.Keys.Seal(t.tenantID, name, credential)
}

// Reseal re-encrypts every stored credential not sealed with the current
// key, for key rotation: add the new key first in the keyring, run this,
// then remove the old key.
func (s *Store) Reseal(ctx context.Context) (int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT tenant_id, name, credential_key_id, credential FROM gateway.tools
		WHERE credential IS NOT NULL AND credential_key_id <> $1 FOR UPDATE`, s.Keys.Current())
	if err != nil {
		return 0, err
	}
	type row struct {
		tenant, name, keyID string
		sealed              []byte
	}
	var todo []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.tenant, &r.name, &r.keyID, &r.sealed); err != nil {
			rows.Close()
			return 0, err
		}
		todo = append(todo, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, r := range todo {
		plain, err := s.Keys.Open(r.tenant, r.name, r.keyID, r.sealed)
		if err != nil {
			return 0, fmt.Errorf("connection: %s/%s: %w", r.tenant, r.name, err)
		}
		keyID, sealed, err := s.Keys.Seal(r.tenant, r.name, plain)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `UPDATE gateway.tools SET credential_key_id = $3, credential = $4
			WHERE tenant_id = $1 AND name = $2`, r.tenant, r.name, keyID, sealed); err != nil {
			return 0, err
		}
	}
	return len(todo), tx.Commit(ctx)
}

// nullJSON stores no fixed arguments as NULL.
func nullJSON(b json.RawMessage) any {
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	return []byte(b)
}

// pinsJSON is a tool's vendor pins as stored: NULL when there are none.
func pinsJSON(p []gateway.VendorPin) any {
	if len(p) == 0 {
		return nil
	}
	b, _ := json.Marshal(p)
	return b
}

// unitJSON is a unit lookup as stored: NULL when there is none.
func unitJSON(l *gateway.UnitLookup) any {
	if l == nil {
		return nil
	}
	b, _ := json.Marshal(l)
	return b
}

// Profile is one profile the owner approved, as the gateway keeps it.
type Profile struct {
	Revision      int64
	Raw           json.RawMessage
	ProfileSHA256 string
	WordsSHA256   string
	DeviceID      string
	SignedAt      time.Time
	CreatedBy     string
}

// ErrNotOwnTool: a profile names an operation that isn't a connection
// the applying key made.
var ErrNotOwnTool = errors.New("connection: a profile names a tool this key didn't connect")

// ApplyProfile keeps p as the account's next revision and points each of
// tools at it, all or nothing. Every tool must be a connection made by
// p.CreatedBy, and fits says, inside the same transaction, whether the
// connection matches the profile's operation for it and the amount format
// it takes. Earlier revisions stay, for the calls decided under them.
func (s *Store) ApplyProfile(ctx context.Context, tenantID string, p Profile, tools []string, fits func(Connection) (string, error)) (int64, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('gateway.tools:' || $1))`, tenantID); err != nil {
		return 0, err
	}
	var own int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM gateway.tools WHERE tenant_id = $1 AND name = ANY($2) AND created_by = $3`,
		tenantID, tools, p.CreatedBy).Scan(&own); err != nil {
		return 0, err
	}
	if own != len(tools) {
		return 0, ErrNotOwnTool
	}
	conns, err := list(ctx, tx, tenantID)
	if err != nil {
		return 0, err
	}
	formats := map[string]string{}
	for _, c := range conns {
		if slices.Contains(tools, c.Name) {
			if formats[c.Name], err = fits(c); err != nil {
				return 0, err
			}
		}
	}
	var rev int64
	if err := tx.QueryRow(ctx, `INSERT INTO gateway.profiles (tenant_id, revision, profile, profile_sha256, words_sha256, device_id, signed_at, created_by)
		SELECT $1, COALESCE(MAX(revision), 0) + 1, $2, $3, $4, $5, $6, $7 FROM gateway.profiles WHERE tenant_id = $1
		RETURNING revision`, tenantID, p.Raw, p.ProfileSHA256, p.WordsSHA256, p.DeviceID, p.SignedAt, p.CreatedBy).Scan(&rev); err != nil {
		return 0, err
	}
	for name, format := range formats {
		if _, err := tx.Exec(ctx, `UPDATE gateway.tools SET profile_revision = $3, amount_format = $4, updated_at = now() WHERE tenant_id = $1 AND name = $2`,
			tenantID, name, rev, format); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	// The profile's money mark changes a tool's class: recorded now, for a
	// draft made before the next start. Best effort: the profile is applied
	// either way, and the next start records it.
	_, _ = gateway.PostgresCatalog{Pool: s.Pool}.RecordTenantClasses(ctx, tenantID)
	return rev, nil
}

// ProfileAt returns the account's profile at revision.
func (s *Store) ProfileAt(ctx context.Context, tenantID string, revision int64) (Profile, error) {
	p := Profile{Revision: revision}
	err := s.Pool.QueryRow(ctx, `SELECT profile, profile_sha256, words_sha256, device_id, signed_at, created_by
		FROM gateway.profiles WHERE tenant_id = $1 AND revision = $2`, tenantID, revision).
		Scan(&p.Raw, &p.ProfileSHA256, &p.WordsSHA256, &p.DeviceID, &p.SignedAt, &p.CreatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, ErrNotFound
	}
	return p, err
}

// toolOf is the contract's view of a connection: what Contract and the
// permit targets read.
// classOf is c's class as known when connected, as gateway.tools stores it
// and as a batch's preview sends it for KIFF to fill a draft's openings
// with: the profile's money mark comes with the profile, which writes it
// again (RecordTenantClasses).
func classOf(c Connection) gateway.ClassRecord {
	return classedToolOf(c).ClassRecord()
}

// recordOf is classOf on tenantID's account, where what the gateway itself refuses is known (gateway.Tool.ClassRecordFor).
func recordOf(tenantID string, c Connection) gateway.ClassRecord {
	return classedToolOf(c).ClassRecordFor(tenantID)
}

// classedToolOf is c as a call's class reads it (the catalog's tool): its
// URL too, since the platform's own tools are named only on its control
// hosts (gateway.SetControlHosts), and its input schema and description,
// since a reviewed operation or describer row lowers a tool only when what
// its grant lets the agent set is known (gateway.Tool's settable). Without
// them the class stored at connect is not the one a call gets.
func classedToolOf(c Connection) gateway.Tool {
	ct := toolOf(c)
	ct.VendorTool, ct.App, ct.DestructiveHint, ct.FixedArgs, ct.DraftFixed = c.VendorTool, c.App, c.DestructiveHint, c.FixedArgs, c.DraftFixed
	ct.NoSignIn = c.NoSignIn
	ct.VendorArgs, ct.VendorPins, ct.Calls, ct.ReachesOnly, ct.IdempotencyArg = c.VendorArgs, c.VendorPins, c.Calls, c.ReachesOnly, c.IdempotencyArg
	ct.UpstreamURL, ct.InputSchema, ct.Description = c.URL, c.InputSchema, c.Description
	return ct
}

func toolOf(c Connection) gateway.Tool {
	return gateway.Tool{Name: c.Name, UpstreamTool: c.UpstreamTool, AmountArg: c.AmountArg, AmountUnit: c.AmountUnit,
		AmountScale: c.AmountScale, ResourceArg: c.ResourceArg, ReadOnly: c.ReadOnly, Mode: c.Mode, Audience: c.Audience, OutcomeContract: c.OutcomeContract, OutcomeLookupTool: c.OutcomeLookupTool, ConnectionCreatedAt: c.CreatedAt,
		UnitLookup: c.UnitLookup, AmountLookup: c.AmountLookup, RecipientLookup: c.RecipientLookup, Control: c.Control, AmountFormat: c.AmountFormat,
		AmountPath: c.AmountPath, ResourcePath: c.ResourcePath, OutputSchema: c.OutputSchema, HandOver: c.HandOver}
}

// listJSON is l as stored: NULL for none.
func listJSON(l []string) []byte {
	if len(l) == 0 {
		return nil
	}
	b, _ := json.Marshal(l)
	return b
}

// callsJSON is c as stored: NULL for none.
func callsJSON(c *gateway.VendorCall) []byte {
	if c == nil {
		return nil
	}
	b, _ := json.Marshal(c)
	return b
}

// draftJSON is d as stored: NULL for none.
func draftJSON(d *gateway.DraftFixed) []byte {
	if d == nil {
		return nil
	}
	b, _ := json.Marshal(d)
	return b
}
