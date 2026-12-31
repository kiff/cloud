// Package tooloutcome reads how a call KIFF authorized ended at the tool,
// as the gateway recorded it. The decision and its receipt say
// what KIFF authorized; this says what the tool reported back, a separate
// fact shown next to it. A tool's success is its own report, not proof of
// a business effect.
//
// The gateway keeps one row per tool call in gateway.invocations, keyed by
// the proposal id it decided under. The API reads three columns there and
// never writes them: an agent's key cannot record an outcome, so an agent
// cannot claim its call succeeded.
package tooloutcome

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/kiff/cloud/contract"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Status is how the call ended at the tool.
type Status string

const (
	// Done: the tool received the call and reported success.
	Done Status = "done"
	// RefusedByTool: the tool received the call and answered with an error.
	RefusedByTool Status = "refused_by_tool"
	// Unknown: the call was sent and its answer was lost; KIFF will not
	// send it again.
	Unknown Status = "unknown"
	// NotSent: authorized, but the gateway could not send it (an
	// unreadable credential, an unreachable tool).
	NotSent Status = "not_sent"
	// Sending: sent, and the tool has not answered yet.
	Sending Status = "sending"
	// HeldForPerson: delivered, and the connection held its send and
	// handed it to the person, who sees what it would send and sends it
	// exactly as held, or not (planque's held_send, Code). Never a refusal
	// and never proof of no effect: the Card's room stays drawn.
	HeldForPerson Status = "held_for_person"
	// NotRecorded: delivered, but how it ended was not recorded (a call
	// from before KIFF recorded it, or from an older gateway during a
	// rollout) and the tool's result is no longer kept. Never read as done.
	NotRecorded Status = "not_recorded"
)

// Outcome is one call's outcome at the tool.
type Outcome struct {
	Status Status `json:"status"`
	// Message is the tool's error for RefusedByTool, or the gateway's
	// explanation for Unknown and NotSent; empty for Done and Sending.
	Message string `json:"message,omitempty"`
	// RefusedBy is "connection" for a RefusedByTool call that the
	// connection refused itself, before sending anything, and Code is its
	// reason (e.g. "halt_unknown"). That's the connection's own report:
	// the words change, what counts toward a Card doesn't.
	RefusedBy string `json:"refused_by,omitempty"`
	// StoppedBy is "connection" for a RefusedByTool call that the connection stopped itself part of the way, and Code its
	// reason: what came before ran, and nothing after it. Never beside RefusedBy, which says that nothing was sent.
	StoppedBy string `json:"stopped_by,omitempty"`
	Code      string `json:"code,omitempty"`
	// Found: a Done call whose outcome wasn't known until the profile's
	// status read found it at the vendor by its operation id
	// (kiff/tafs#498).
	Found bool `json:"found,omitempty"`
	// Ended is how a HeldForPerson call's hand ended, as planque answered
	// for it: "sent", "declined" or "expired"; absent while it waits, and
	// for every other status.
	Ended string `json:"ended,omitempty"`
	// Counted is false when the call did nothing and its Card gave the room
	// back (a release exists for it): the apps then say it doesn't count toward
	// the day's limit. Absent otherwise: a call that counts, one KIFF can't
	// tell, and any row from before this field. Never set from the tool's own
	// words, only from a release written on trusted no-effect evidence.
	Counted *bool `json:"counted,omitempty"`
	// Charged is money that was taken all the same for a purchase that ended with nothing bought. Where it stands, nothing says
	// that nothing was paid.
	Charged *Charge   `json:"charged,omitempty"`
	At      time.Time `json:"at"`
}

// Charge is a sum in its currency's smallest unit, with how many decimals that has, and the shop that took it.
type Charge struct {
	Amount   int64  `json:"amount"`
	Scale    int    `json:"scale"`
	Currency string `json:"currency"`
	Shop     string `json:"shop"`
}

// ForReader is the outcome as a person reads it, on every page and receipt
// that shows one: for a call never sent, one whose answer was lost, or one
// the connection refused before sending or stopped part of the way, the text is planque's or the
// gateway's, in English, so it's left out and the reader reads KIFF's words
// for it, by status and code, in their language. An app's own refusal
// (RefusedByTool from the vendor) keeps its message. The gateway's record
// keeps the text.
func (o Outcome) ForReader() Outcome {
	if o.Status == NotSent || o.Status == Unknown || o.Status == HeldForPerson || (o.Status == RefusedByTool && (o.RefusedBy == "connection" || o.StoppedBy == "connection")) {
		o.Message = ""
	}
	return o
}

// Reader reads outcomes by proposal id. A call the gateway has no record
// of, or that has not reached the tool, has no outcome.
type Reader interface {
	Outcomes(ctx context.Context, tenantID string, proposalIDs []string) (map[string]Outcome, error)
}

// Record is what the gateway keeps on a call that bears on its outcome.
type Record struct {
	State, Message string
	// ToolError and ToolOutcome ("done" or "error") are what the gateway
	// recorded; ToolOutcome is "" when it recorded nothing.
	ToolError, ToolOutcome string
	// ConnectionRefusal is the connection's code for a call it refused
	// before sending anything; "" otherwise.
	ConnectionRefusal string
	// ConnectionStopped is its code for a call it stopped part of the way; "" otherwise.
	ConnectionStopped string
	// ConnectionHeld is the connection's code for a call whose send it
	// handed to the person; "" otherwise.
	ConnectionHeld string
	// HeldEnd is how that hand ended ("sent", "declined" or "expired"); ""
	// while it waits.
	HeldEnd string
	// Found: the gateway's status read found the call at the vendor.
	Found bool
	// HasResult and ResultError are the tool's own result while it is kept
	// (24 hours): whether there is one, and its isError. ResultText is its
	// text, for a legacy error.
	HasResult, ResultError bool
	ResultText             string
	At                     time.Time
}

// maxMessage bounds a message reconstructed from a legacy result.
const maxMessage = 300

// FromRecord is the outcome of a gateway record, if it has one. A
// delivered call is done or refused only on evidence: what the gateway
// recorded, or else the tool's result while it is still kept. Without
// either, its outcome was not recorded.
func FromRecord(r Record) (Outcome, bool) {
	at := r.At
	switch r.State {
	case "forwarded":
		switch {
		case r.ConnectionHeld != "":
			return Outcome{Status: HeldForPerson, Message: r.ToolError, Code: r.ConnectionHeld, Ended: r.HeldEnd, At: at}, true
		case r.ToolOutcome == "error" && r.ConnectionRefusal != "":
			return Outcome{Status: RefusedByTool, Message: r.ToolError, RefusedBy: "connection", Code: r.ConnectionRefusal, At: at}, true
		case r.ToolOutcome == "error" && r.ConnectionStopped != "":
			return Outcome{Status: RefusedByTool, Message: r.ToolError, StoppedBy: "connection", Code: r.ConnectionStopped, At: at}, true
		case r.ToolOutcome == "error":
			return Outcome{Status: RefusedByTool, Message: r.ToolError, At: at}, true
		case r.ToolOutcome == "done":
			return Outcome{Status: Done, Found: r.Found, At: at}, true
		case r.HasResult && r.ResultError:
			return Outcome{Status: RefusedByTool, Message: legacyMessage(r.ResultText), At: at}, true
		case r.HasResult:
			return Outcome{Status: Done, At: at}, true
		}
		return Outcome{Status: NotRecorded, At: at}, true
	case "unknown":
		return Outcome{Status: Unknown, Message: r.Message, At: at}, true
	case "failed":
		return Outcome{Status: NotSent, Message: r.Message, At: at}, true
	case "forwarding":
		return Outcome{Status: Sending, At: at}, true
	}
	return Outcome{}, false
}

// Postgres reads gateway.invocations in the shared database.
type Postgres struct {
	pool *pgxpool.Pool
	// hasRefusal is set once connection_refusal is seen, and hasFound once
	// status_evidence is: a column is never dropped, so it isn't looked up
	// again.
	hasRefusal, hasFound, hasHeld, hasEnd, hasStopped, hasMade atomic.Bool
	// now is the clock "Did this happen?" reads its marks by; nil is the
	// wall clock.
	now func() time.Time
}

// NewPostgres reads outcomes through pool.
func NewPostgres(pool *pgxpool.Pool) *Postgres { return &Postgres{pool: pool} }

// SetClock fixes the clock, for tests.
func (p *Postgres) SetClock(now func() time.Time) { p.now = now }

func (p *Postgres) clock() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

// Outcomes reads the outcomes of proposalIDs in tenantID. Where the
// gateway's tables do not exist (an API without a gateway), there are
// none.
func (p *Postgres) Outcomes(ctx context.Context, tenantID string, proposalIDs []string) (map[string]Outcome, error) {
	out := map[string]Outcome{}
	if p == nil || p.pool == nil || len(proposalIDs) == 0 {
		return out, nil
	}
	var exists bool
	if err := p.pool.QueryRow(ctx, `SELECT to_regclass('gateway.invocations') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return out, err
	}
	// A gateway older than these columns has neither: every delivered call
	// then reads from its result, or as not recorded.
	var hasOutcome bool
	if err := p.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'gateway' AND table_name = 'invocations' AND column_name = 'tool_outcome')`).Scan(&hasOutcome); err != nil {
		return nil, err
	}
	hasRefusal := p.hasRefusal.Load()
	if !hasRefusal {
		if err := p.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
			WHERE table_schema = 'gateway' AND table_name = 'invocations' AND column_name = 'connection_refusal')`).Scan(&hasRefusal); err != nil {
			return nil, err
		}
		p.hasRefusal.Store(hasRefusal)
	}
	hasFound := p.hasFound.Load()
	if !hasFound {
		if err := p.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
			WHERE table_schema = 'gateway' AND table_name = 'invocations' AND column_name = 'status_evidence')`).Scan(&hasFound); err != nil {
			return nil, err
		}
		p.hasFound.Store(hasFound)
	}
	recorded := `'' AS tool_error, '' AS tool_outcome`
	if hasOutcome {
		recorded = `tool_error, tool_outcome`
	}
	refusal := `'' AS connection_refusal`
	if hasRefusal {
		refusal = `connection_refusal`
	}
	hasHeld, err := p.held(ctx)
	if err != nil {
		return nil, err
	}
	held := `'' AS connection_held`
	if hasHeld {
		held = `connection_held`
	}
	hasEnd, err := p.column(ctx, "held_end", &p.hasEnd)
	if err != nil {
		return nil, err
	}
	if hasEnd {
		held += `, held_end`
	} else {
		held += `, '' AS held_end`
	}
	hasStopped, err := p.column(ctx, "connection_stopped", &p.hasStopped)
	if err != nil {
		return nil, err
	}
	if hasStopped {
		held += `, connection_stopped`
	} else {
		held += `, '' AS connection_stopped`
	}
	found := `false`
	if hasFound {
		found = `status_evidence IS NOT NULL`
	}
	// isError is compared as JSON, never cast: result is the tool's own
	// output, and a non-boolean isError cast to boolean would fail the
	// whole read. As in the gateway, only an absent,
	// null or false isError is success; any other value is an error.
	rows, err := p.pool.Query(ctx, `
		SELECT key, state, message, `+recorded+`, `+refusal+`, `+held+`, `+found+`, updated_at,
		       result IS NOT NULL, COALESCE(result->'isError' NOT IN ('false'::jsonb, 'null'::jsonb), false),
		       COALESCE((SELECT string_agg(c->>'text', ' ') FROM jsonb_array_elements(
		           CASE WHEN jsonb_typeof(result->'content') = 'array' THEN result->'content' ELSE '[]'::jsonb END) c
		         WHERE c->>'type' = 'text'), '')
		  FROM gateway.invocations
		 WHERE tenant_id = $1 AND key = ANY($2)`, tenantID, proposalIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var r Record
		if err := rows.Scan(&key, &r.State, &r.Message, &r.ToolError, &r.ToolOutcome, &r.ConnectionRefusal, &r.ConnectionHeld, &r.HeldEnd, &r.ConnectionStopped, &r.Found, &r.At,
			&r.HasResult, &r.ResultError, &r.ResultText); err != nil {
			return nil, err
		}
		if o, ok := FromRecord(r); ok {
			out[key] = o
		}
	}
	return out, rows.Err()
}

// held reports whether gateway.invocations has connection_held. A gateway
// older than it has none: its calls read as before.
func (p *Postgres) held(ctx context.Context) (bool, error) {
	return p.column(ctx, "connection_held", &p.hasHeld)
}

// column reports whether gateway.invocations has name, remembering a yes in
// seen: a column is never dropped, so it isn't looked up again.
func (p *Postgres) column(ctx context.Context, name string, seen *atomic.Bool) (bool, error) {
	if seen.Load() {
		return true, nil
	}
	var has bool
	if err := p.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'gateway' AND table_name = 'invocations' AND column_name = $1)`, name).Scan(&has); err != nil {
		return false, err
	}
	seen.Store(has)
	return has, nil
}

// ArgumentsReader reads the arguments a held call will be sent with, so
// the person answering sees what they approve: the tool and
// these arguments, not KIFF's id for the call.
type ArgumentsReader interface {
	Arguments(ctx context.Context, tenantID string, proposalIDs []string) (map[string]json.RawMessage, error)
	// Fixed reads the values a held call's connection fixed, which go to the
	// vendor beside those arguments: as KIFF bound them when it was asked, and so
	// as its permit signs them.
	Fixed(ctx context.Context, tenantID string, proposalIDs []string) (map[string]Fixed, error)
}

// Fixed is what a call's connection sets in what the vendor gets.
type Fixed struct {
	Pins []contract.Pin
	// Unsaid: the connection fixes values now that the call was asked without,
	// so nobody can be shown them on it.
	Unsaid bool
}

// Fixed reads them for proposalIDs in tenantID, by proposal id; a call with
// none is absent. Where the tables do not exist, there are none.
func (p *Postgres) Fixed(ctx context.Context, tenantID string, proposalIDs []string) (map[string]Fixed, error) {
	out := map[string]Fixed{}
	if p == nil || p.pool == nil || len(proposalIDs) == 0 {
		return out, nil
	}
	var bound, tools bool
	if err := p.pool.QueryRow(ctx, `SELECT to_regclass('cloud_meta.permit_bindings') IS NOT NULL,
		to_regclass('gateway.invocations') IS NOT NULL AND to_regclass('gateway.tools') IS NOT NULL`).Scan(&bound, &tools); err != nil || !bound {
		return out, err
	}
	rows, err := p.pool.Query(ctx, `SELECT op, pins FROM cloud_meta.permit_bindings
		 WHERE tenant_id = $1 AND op = ANY($2)`, tenantID, proposalIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var without []string
	for rows.Next() {
		var op, kept string
		if err := rows.Scan(&op, &kept); err != nil {
			return nil, err
		}
		var pins, fixed []contract.Pin
		if kept != "" {
			if err := json.Unmarshal([]byte(kept), &pins); err != nil {
				return nil, fmt.Errorf("the pins of a held call: %w", err)
			}
		}
		for _, pin := range pins {
			if pin.Fixed {
				fixed = append(fixed, pin)
			}
		}
		if len(fixed) == 0 {
			without = append(without, op)
			continue
		}
		out[op] = Fixed{Pins: fixed}
	}
	if err := rows.Err(); err != nil || !tools || len(without) == 0 {
		return out, err
	}
	late, err := p.pool.Query(ctx, `SELECT i.key FROM gateway.invocations i JOIN gateway.tools t ON t.tenant_id = i.tenant_id AND t.name = i.tool
		 WHERE i.tenant_id = $1 AND i.key = ANY($2) AND t.vendor_pins @> '[{"fixed": true}]'::jsonb`, tenantID, without)
	if err != nil {
		return nil, err
	}
	defer late.Close()
	for late.Next() {
		var key string
		if err := late.Scan(&key); err != nil {
			return nil, err
		}
		out[key] = Fixed{Unsaid: true}
	}
	return out, late.Err()
}

// Arguments reads the stored arguments of proposalIDs in tenantID, by
// proposal id, as the JSON object the gateway stored: what the agent
// sent, without kiff_operation_id. They are passed on as raw JSON, never
// decoded: a number such as 9007199254740993 must read as the tool will
// receive it. A call with no arguments is "{}"; one the
// gateway has no record of is absent. Where the gateway's tables do not
// exist, there are none.
func (p *Postgres) Arguments(ctx context.Context, tenantID string, proposalIDs []string) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	if p == nil || p.pool == nil || len(proposalIDs) == 0 {
		return out, nil
	}
	var exists bool
	if err := p.pool.QueryRow(ctx, `SELECT to_regclass('gateway.invocations') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return out, err
	}
	rows, err := p.pool.Query(ctx, `
		SELECT key, arguments::text FROM gateway.invocations
		 WHERE tenant_id = $1 AND key = ANY($2)`, tenantID, proposalIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, args string
		if err := rows.Scan(&key, &args); err != nil {
			return nil, err
		}
		out[key] = json.RawMessage(args)
	}
	return out, rows.Err()
}

// legacyMessage is a legacy error result's text as a message: one line,
// at most maxMessage characters.
func legacyMessage(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "The tool returned an error."
	}
	if r := []rune(text); len(r) > maxMessage {
		text = string(r[:maxMessage-1]) + "…"
	}
	return text
}

// ToolOwners reads who connected each of tenantID's gateway tools: the
// connecting key's id, or "" for a person (gateway.tools.created_by).
// A database without the gateway's tools, or with a gateway older
// than the column, is an error, so a connector key's writes fail closed.
func (p *Postgres) ToolOwners(ctx context.Context, tenantID string) (map[string]string, error) {
	if p == nil || p.pool == nil {
		return nil, errors.New("tooloutcome: no database")
	}
	rows, err := p.pool.Query(ctx, `SELECT name, created_by FROM gateway.tools WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
		var r [2]string
		err := row.Scan(&r[0], &r[1])
		return r, err
	})
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(out))
	for _, r := range out {
		m[r[0]] = r[1]
	}
	return m, nil
}

// ToolTitles reads the name people see for each of tenantID's gateway
// tools: the vendor's title, kept when the tool was connected
// (gateway.tools.title). Tools without one are left out.
func (p *Postgres) ToolTitles(ctx context.Context, tenantID string) (map[string]string, error) {
	if p == nil || p.pool == nil {
		return nil, errors.New("tooloutcome: no database")
	}
	rows, err := p.pool.Query(ctx, `SELECT name, title FROM gateway.tools WHERE tenant_id = $1 AND title <> ''`, tenantID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
		var r [2]string
		err := row.Scan(&r[0], &r[1])
		return r, err
	})
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(out))
	for _, r := range out {
		m[r[0]] = r[1]
	}
	return m, nil
}

// VendorTools reads each of tenantID's gateway tools' own name at its
// vendor, when a relay named it (gateway.tools.vendor_tool, the vendor tool's own name), by the name a Card grants it under. Others are left out.
func (p *Postgres) VendorTools(ctx context.Context, tenantID string) (map[string]string, error) {
	if p == nil || p.pool == nil {
		return nil, errors.New("tooloutcome: no database")
	}
	rows, err := p.pool.Query(ctx, `SELECT name, vendor_tool FROM gateway.tools WHERE tenant_id = $1 AND vendor_tool <> ''`, tenantID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
		var r [2]string
		err := row.Scan(&r[0], &r[1])
		return r, err
	})
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(out))
	for _, r := range out {
		m[r[0]] = r[1]
	}
	return m, nil
}

// ToolClass is what the gateway recorded of a tool's class (K4): the class,
// the narrow openings its app's reviewed table gives it, and whether that
// table lowers its class on a condition (create_client_invoice with status
// draft).
type ToolClass struct {
	Class       string
	Opens       []ToolOpening
	Conditioned bool
	// Unknown: irreversible by "unknown is closed" alone, on no reviewed
	// route (gateway.tools.class_unknown). Each of its calls asks its owner
	// whatever a Card counts, so a draft opens nothing for it.
	Unknown bool
	// Unproved: irreversible because no review proves what its write does
	// (gateway.tools.class_unproved). A Card that opens it says its app
	// doesn't say what it does, never that it can't be undone.
	Unproved bool
	// Floor is the lowest kind a Card may sign for the tool
	// (gateway.tools.class_floor): a Card whose kind for it is lower is
	// refused when it's issued. The class itself where none is stored.
	Floor string
	// Known: review says what the tool does (gateway.tools.class_known), so
	// its kind is known, not guessed from its name. false where the gateway
	// hasn't written it yet: never shown as known without the gateway's word.
	Known bool
	// ByItself is whether a call may ever run with nobody asked, and by what (gateway.tools.class_by_itself, contract.ByItself…). ""
	// where the gateway hasn't written it.
	ByItself string
	// App is the app the tool belongs to (gateway.tools.app, the connection's
	// slug), or "".
	App string
	// Amount is the argument a money call carries its amount under
	// (gateway.tools.amount_arg), or "". A sum on any other parameter isn't
	// a bound the gate can say the call runs within.
	Amount string
	// AmountUnit is the currency every one of the tool's calls is known to be
	// in (gateway.tools' amount_unit, where amount_unit_said), or "": no total
	// alone bounds a call then.
	AmountUnit string
	// HandsOut: some call of the tool hands out access
	// (gateway.tools.class_hands_out 'some' or 'every'), so that call asks
	// its owner whatever a Card counts; HandsOutEvery: every call does
	// ('every'), so the tool has no other calls. HandsOutRead is whether the
	// gateway has written one of its three values: until it has, KIFF's
	// served gate says "not known" for an opened tool it would otherwise say
	// runs within the Card's limits, never less asking.
	HandsOut, HandsOutEvery, HandsOutRead bool
	// Sheds: a call of the tool that sends only harmless arguments (an event
	// with no guest) is a plain change, never of Class
	// (gateway.tools.class_sheds). false where the gateway hasn't written it:
	// each call is then said to be of Class.
	Sheds bool
	// PlainSince is since when KIFF can tell the tool's plain calls by what they send, where it couldn't always
	// (gateway.tools.class_plain_since). On a Card signed before, those ask too.
	PlainSince time.Time
	// Platform: the tool is the platform's own, on one of its control servers
	// (gateway.tools.class_platform). nil where the gateway hasn't written it.
	Platform *bool
	// Reaches is who the tool's calls can reach (gateway.tools.class_reaches). nil where the gateway hasn't written it.
	Reaches *Reaches
	// SaidOf is the digest the owner's own word on the tool is bound to (gateway.tools.class_said_of), "" where no word of theirs
	// lowers what its calls ask, or the gateway hasn't written it.
	SaidOf string
	// Was are the classes the tool had before this one, oldest first (gateway.tools.class_was): none where the gateway hasn't
	// written them, or they can't be read.
	Was []contract.ClassSpan
	// RunsText: the tool takes nothing out, and its text may run as a formula where it lands (gateway.tools.class_runs_text). Its class
	// is what it was, and asks the same; a line calls it what it does. false where the gateway hasn't written it.
	RunsText bool
	// AppName is the app as its people know it (gateway.tools.app_name), "" where
	// its relay hasn't said. For the lines somebody reads, and nothing else.
	AppName string
	// Sites are the sites that the yes to a browser's connection names, for its page tool alone: none where it names none, or
	// more than it could write down, and none before it's signed. ToolClasses leaves it empty: whoever asks for a Card's lines
	// reads it from the tool's profile (ToolProfiles).
	Sites []string
	// Declares are the string parameters the tool's contract declares, keyed
	// by lowercase name, as a call's Request.Declares has them: a count of 0
	// per item stops every call of a tool that declares its item. nil where
	// the contract wasn't read, and KIFF's served gate then takes such a
	// count to stop the calls, the asking side.
	Declares map[string]bool `json:"-"`
}

// Reaches is who a tool's calls can reach, as the gateway decides it for each call (its recipient.go).
type Reaches struct {
	// Sends: what the tool does is send somebody something, whatever its class.
	Sends bool `json:"sends,omitempty"`
	// Anyone: nothing binds who, so each call asks its owner whatever a Card counts, but on Cards that list the addresses of By.
	Anyone bool   `json:"anyone,omitempty"`
	By     string `json:"by,omitempty"`
	// Only are the addresses that every call goes to, and nobody else.
	Only []string `json:"only,omitempty"`
}

// About is what somebody else's record in the tool's answer is about (contract.AboutValue), as KIFF's reviewed row says it by the
// one opening the tool has, or "" for any other tool.
func (c ToolClass) About() string {
	if len(c.Opens) != 1 || c.Opens[0].Argument != contract.ClassArgAbout || contract.AboutWords(c.Opens[0].Value) == nil {
		return ""
	}
	return c.Opens[0].Value
}

// KindFloor is the lowest kind a Card may sign for the tool: its stored
// floor, else its class.
func (tc ToolClass) KindFloor() string {
	if tc.Floor != "" {
		return tc.Floor
	}
	return tc.Class
}

// LooksByMark says whether the tool is a look by its app's own mark, held for its name alone: a draft names it as one, and the yes to
// that Card lets its calls go (SaidOf). A tool that a person's own word decides is never one: that one's floor isn't a read.
func (tc ToolClass) LooksByMark() bool {
	return tc.SaidOf != "" && tc.Class == contract.ClassIrreversible && tc.Floor == contract.ClassRead
}

// ToolOpening is an opening for one value of one argument.
type ToolOpening struct {
	Argument string `json:"argument"`
	Value    string `json:"value"`
	// Category is the reviewed category it belongs to ("send_invoices"):
	// the owner reads the category's line for it.
	Category string `json:"category,omitempty"`
}

// classesQuery makes each tool's row JSON once and reads every field from that. The row holds the tool's whole schema, so making it
// again for each field took most of the time of whatever words a Card: OFFSET 0 keeps the planner from writing it back in at each.
const classesQuery = `SELECT name, class, class_opens, class_conditioned, class_unknown,
		COALESCE((r.j ->> 'class_unproved')::boolean, false),
		COALESCE(NULLIF(r.j ->> 'class_floor', ''), class),
		COALESCE((r.j ->> 'class_known')::boolean, false), COALESCE(r.j ->> 'app', ''),
		r.j ->> 'class_hands_out', COALESCE(r.j ->> 'amount_arg', ''), 
		CASE WHEN (r.j ->> 'amount_unit_said')::boolean THEN COALESCE(r.j ->> 'amount_unit', '') ELSE '' END,
		COALESCE((r.j ->> 'class_sheds')::boolean, false), COALESCE(r.j ->> 'app_name', ''),
		(r.j ->> 'class_platform')::boolean, r.j -> 'class_reaches', COALESCE(r.j ->> 'class_said_of', ''), r.j -> 'class_was', (r.j ->> 'class_plain_since')::timestamptz,
		COALESCE((r.j ->> 'class_runs_text')::boolean, false), COALESCE(r.j ->> 'class_by_itself', '')
		FROM gateway.tools t CROSS JOIN LATERAL (SELECT to_jsonb(t) AS j OFFSET 0) r WHERE tenant_id = $1 AND class <> ''`

// ToolClasses reads the class the gateway recorded for each of tenantID's
// gateway tools (gateway.tools.class, class_opens), by the name a Card
// grants it under. Tools without one are left out.
func (p *Postgres) ToolClasses(ctx context.Context, tenantID string) (map[string]ToolClass, error) {
	if p == nil || p.pool == nil {
		return nil, errors.New("tooloutcome: no database")
	}
	// class_unproved is read from the row as JSON, so an API that starts
	// before the gateway has added the column reads false (the Card's line
	// for any irreversible opening) instead of failing every draft.
	// class_floor the same way: the class itself where there is none yet,
	// so a Card is never let sign below what the gateway would floor.
	// class_known and app the same way: not known, and no app, until the
	// gateway has written them. class_hands_out the same way, kept NULL
	// (HandsOutRead false) where there's no column or no value yet. amount_arg
	// the same way: none, so no sum bounds the gate. amount_unit only once
	// amount_unit_said is written.
	rows, err := p.pool.Query(ctx, classesQuery, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]ToolClass{}
	for rows.Next() {
		var name string
		var tc ToolClass
		var opens, reaches, was []byte
		var handsOut *string
		var plainSince *time.Time
		if err := rows.Scan(&name, &tc.Class, &opens, &tc.Conditioned, &tc.Unknown, &tc.Unproved, &tc.Floor, &tc.Known, &tc.App, &handsOut, &tc.Amount, &tc.AmountUnit, &tc.Sheds, &tc.AppName, &tc.Platform, &reaches, &tc.SaidOf, &was, &plainSince, &tc.RunsText, &tc.ByItself); err != nil {
			return nil, err
		}
		if plainSince != nil {
			tc.PlainSince = *plainSince
		}
		if len(was) > 0 && json.Unmarshal(was, &tc.Was) == nil {
			tc.Was = contract.ReadClassSpans(tc.Was)
		} else {
			tc.Was = nil
		}
		// Any other value (none written, or one this API doesn't know) is
		// read as not written: "not known", never less asking.
		if handsOut != nil {
			switch *handsOut {
			case "none":
				tc.HandsOutRead = true
			case "some":
				tc.HandsOut, tc.HandsOutRead = true, true
			case "every":
				tc.HandsOut, tc.HandsOutEvery, tc.HandsOutRead = true, true, true
			}
		}
		if len(reaches) > 0 && string(reaches) != "null" {
			if err := json.Unmarshal(reaches, &tc.Reaches); err != nil {
				return nil, fmt.Errorf("tooloutcome: class_reaches of %s: %w", name, err)
			}
		}
		if len(opens) > 0 {
			if err := json.Unmarshal(opens, &tc.Opens); err != nil {
				return nil, fmt.Errorf("tooloutcome: class_opens of %s: %w", name, err)
			}
		}
		m[name] = tc
	}
	return m, rows.Err()
}

// ReadOnlyTools reads which of tenantID's gateway tools are marked as
// only reading (gateway.tools.read_only), by name. Others are left out.
func (p *Postgres) ReadOnlyTools(ctx context.Context, tenantID string) (map[string]bool, error) {
	if p == nil || p.pool == nil {
		return nil, errors.New("tooloutcome: no database")
	}
	rows, err := p.pool.Query(ctx, `SELECT name FROM gateway.tools WHERE tenant_id = $1 AND read_only`, tenantID)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m, nil
}

// ToolProfiles reads, for each of tenantID's gateway tools under an
// owner-approved profile, that profile as applied (connection profiles), by the name a
// Card grants the tool under. Tools without one are left out.
func (p *Postgres) ToolProfiles(ctx context.Context, tenantID string) (map[string][]byte, error) {
	if p == nil || p.pool == nil {
		return nil, errors.New("tooloutcome: no database")
	}
	rows, err := p.pool.Query(ctx, `SELECT t.name, pr.profile FROM gateway.tools t
		JOIN gateway.profiles pr ON pr.tenant_id = t.tenant_id AND pr.revision = t.profile_revision
		WHERE t.tenant_id = $1`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var name string
		var raw []byte
		if err := rows.Scan(&name, &raw); err != nil {
			return nil, err
		}
		out[name] = raw
	}
	return out, rows.Err()
}
