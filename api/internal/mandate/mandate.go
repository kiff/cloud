// Package mandate bounds what a named subject may do cumulatively.
//
// Every other check in the decide path is a property of one
// proposal: is the entity in an allowed state, does the caller hold the
// permission, do the parameters satisfy their constraints, has a human
// approved. A mandate is the only check whose answer depends on *other*
// requests — on what this subject has already done today.
//
// That is the point. Per-action ceilings bound the size of one mistake.
// Only a cumulative limit bounds variance, which is the quantity that
// grows as prediction gets cheap (Agrawal, Gans & Goldfarb, NBER w24626).
//
// # Not about money
//
// A mandate bounds any countable consequence. `count` bounds
// invocations — three DELETE_CUSTOMER an hour, two DEPLOY_SERVICE a day.
// `sum(p)` bounds the running total of one declared numeric parameter,
// of which money is one instance. Nothing in this package knows what a
// currency is: it sums int64s, and the unit is a label on a statement.
//
// # A mandate constrains; it does not confer
//
// A mandate is an *additional* bound. Permissions still decide whether a
// subject may act at all; a mandate caps how much. Where no mandate covers
// a (subject, action), the check here is a no-op, so issuing a first
// mandate can never break a running tenant.
//
// The stronger posture — no mandate, no authority — is declared per
// action: an action with requires_authority (domain.Spec) is refused
// unless an issued mandate covers it. Every tool the MCP gateway governs
// declares it, so an agent holding no Card for a tool cannot call it.
package mandate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kiff/cloud/contract"
)

// QuantityKind is what a mandate counts. Two forms only: a third would
// be the beginning of a policy language, and this is not one.
type QuantityKind string

const (
	// KindCount counts invocations of the granted actions. Applies to
	// every action, needs no parameters, and is the form that bounds
	// irreversible non-monetary work.
	KindCount QuantityKind = "count"
	// KindSum totals one declared numeric parameter across invocations.
	KindSum QuantityKind = "sum"
)

// Quantity is `count` or `sum(<parameter>)`, optionally per item.
type Quantity struct {
	Kind QuantityKind
	// Parameter is the declared parameter name summed by KindSum, and
	// empty for KindCount.
	Parameter string
	// Per names a string parameter the quantity is counted for each value
	// of, apart: `count` per `invoice` is one total for each invoice, not
	// one for the Card. Only on a total (Aggregate), never per action.
	// Empty is one total for every call, as before.
	Per string `json:",omitempty"`
	// Actions are the actions a total counts the calls of: a total that
	// lists them counts only those calls, so a purchase count is spent on
	// purchases, never on the Card's lookups. Only on a total (Aggregate),
	// never per action; each is one the Card grants. Empty counts every
	// call, as before.
	Actions []string `json:",omitempty"`
	// item is the digest of the value one call names, set while that call
	// is checked and drawn (forCall). Never stored: an argument's value
	// isn't kept anywhere a draw is.
	item string
}

func (q Quantity) String() string {
	if q.Kind == KindSum {
		return fmt.Sprintf("sum(%s)", q.Parameter)
	}
	return string(KindCount)
}

// Key identifies a quantity for accounting. Stable across restarts and
// safe as a storage key. A per-item quantity is keyed by its parameter
// and, while a call is checked, the digest of the value the call names:
// each item draws under its own key. Without a call it keys no draw, so a
// per-item total is never read against the Card's plain one.
func (q Quantity) Key() string {
	base := q.String()
	if len(q.Actions) > 0 {
		base += " for " + strings.Join(q.actionsKey(), ",")
	}
	if q.Per == "" {
		return base
	}
	k := base + " per " + strings.ToLower(q.Per)
	if q.item != "" {
		k += "=" + q.item
	}
	return k
}

// SplitKey reads a ledger key back as its quantity ("count", "sum(p)")
// and, for a per-item key, the parameter it counts by. The item's digest
// is dropped: a statement shows what was counted, never which digest.
func SplitKey(key string) (quantity, per string) {
	q, rest, found := strings.Cut(key, " per ")
	if found {
		per, _, _ = strings.Cut(rest, "=")
	}
	// A total for some actions keeps them in its quantity ("count for
	// refund"), so two totals of one kind read apart.
	return q, per
}

// actionsKey is q's actions as they key a total: folded, sorted, each once.
func (q Quantity) actionsKey() []string {
	out := make([]string, 0, len(q.Actions))
	for _, a := range q.Actions {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	slices.Sort(out)
	return out
}

// countsAction says whether q counts a call of action: every call when it
// lists no actions, else only one it lists.
// Counts is countsAction, for a Card's lines.
func (q Quantity) Counts(action string) bool { return q.countsAction(action) }

func (q Quantity) countsAction(action string) bool {
	if len(q.Actions) == 0 {
		return true
	}
	return slices.ContainsFunc(q.Actions, func(a string) bool { return strings.EqualFold(strings.TrimSpace(a), action) })
}

// forCall is q as it counts one call. A plain quantity counts every call.
// A per-item one applies only to an action that declares its parameter
// (applies); for such an action, a call that names no value (named false)
// can't be counted, so it is held for the owner. An action whose call
// declares no such parameter is passed over only when another action the
// total counts could be the one that declares it (soleCounted): on a Card
// where this action is the only one counted, the total was accepted because
// this action declared it, so a call that no longer does is held, never let
// past its count. counted keys the draw
// by a digest of the value, salted by the Card, never the value itself;
// item is the value as sent, for the owner's words ("" when it is
// unreadable, and then the digest of what was sent is counted).
func (q Quantity) forCall(m Mandate, req Request) (counted Quantity, item string, applies, named bool) {
	if !q.countsAction(req.Action) {
		return q, "", false, true
	}
	if q.Per == "" {
		return q, "", true, true
	}
	p := strings.ToLower(q.Per)
	if !req.Declares[p] {
		if q.soleCounted(m, req.Action) {
			return q, "", true, false
		}
		return q, "", false, false
	}
	if sent, unreadable := req.Unreadable[p]; unreadable {
		q.item = itemDigest(m.ID, p, "\x01"+sent)
		return q, "", true, true
	}
	v, ok := req.Resources[p]
	if !ok || strings.TrimSpace(v) == "" {
		return q, "", true, false
	}
	q.item = itemDigest(m.ID, p, sameItem(v))
	return q, v, true, true
}

// soleCounted says whether action is the only action of m's grants that q
// counts (a total naming its actions counts no other grant).
func (q Quantity) soleCounted(m Mandate, action string) bool {
	for _, g := range m.Grants {
		if q.countsAction(g.Action) && !strings.EqualFold(g.Action, action) {
			return false
		}
	}
	return true
}

// sameItem is a value as an item is counted: trimmed and case-folded, so
// "Ana@example.com", "ana@example.com" and " ana@example.com" are one item, as they are one
// mailbox, and a call can't pass a per-item total by changing a value's
// case or spacing. Two ids that differ only in case count as one, the
// safe side.
func sameItem(v string) string { return strings.ToLower(strings.TrimSpace(v)) }

// itemDigest keys one item's draws. The Card's id salts it: a Card keeps
// its id across every revision, so an edit never starts an item afresh.
func itemDigest(mandateID, param, value string) string {
	sum := sha256.Sum256([]byte(mandateID + "\x00" + param + "\x00" + value))
	return hex.EncodeToString(sum[:16])
}

var (
	ErrQuantitySyntax = errors.New("mandate: quantity must be `count` or `sum(<parameter>)`")
	ErrUnknownWindow  = errors.New("mandate: unknown window")
)

// ParseQuantity reads the authored form.
func ParseQuantity(s string) (Quantity, error) {
	s = strings.TrimSpace(s)
	if s == string(KindCount) {
		return Quantity{Kind: KindCount}, nil
	}
	if rest, ok := strings.CutPrefix(s, "sum("); ok {
		name, closed := strings.CutSuffix(rest, ")")
		name = strings.TrimSpace(name)
		if !closed || name == "" || strings.ContainsAny(name, "()") {
			return Quantity{}, fmt.Errorf("%w: got %q", ErrQuantitySyntax, s)
		}
		return Quantity{Kind: KindSum, Parameter: name}, nil
	}
	return Quantity{}, fmt.Errorf("%w: got %q", ErrQuantitySyntax, s)
}

// Window is the period a limit resets over.
type Window string

const (
	// WindowCalendarDay resets at midnight in the tenant's location. It
	// is the default because a limit nobody can explain is a limit
	// nobody trusts, and "per day" is how people read a statement.
	WindowCalendarDay Window = "calendar_day"
	// WindowRollingHour is the last 60 minutes. Harder to game at a
	// boundary, harder to explain.
	WindowRollingHour Window = "rolling_1h"
	// WindowRollingDay is the last 24 hours.
	WindowRollingDay Window = "rolling_24h"
	// WindowRollingWeek is the last 7 days: "one reminder a week".
	WindowRollingWeek Window = "rolling_7d"
	// WindowLifetime is the Card's whole life: "EUR 200 for this
	// job until Friday". It never resets. It counts every draw the Card
	// has made, not only those since ValidFrom, so a reissue that moves
	// ValidFrom (or switches a daily total to a lifetime one) can never
	// silently reset what was used; the Card's validity ends it.
	WindowLifetime Window = "lifetime"
)

// lifetimeEnd is the end recorded on a lifetime charge: it never resets.
// The Card's own expiry or revocation is what stops it being used.
var lifetimeEnd = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

// lifetimeHorizon is how far a forecast looks ahead for a lifetime total
// on a Card without an end date.
const lifetimeHorizon = 30 * 24 * time.Hour

// Start returns the instant from which usage counts toward the window.
// Callers sum draws in [Start, now].
func (w Window) Start(now time.Time, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	switch w {
	case WindowCalendarDay:
		t := now.In(loc)
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc), nil
	case WindowRollingHour:
		return now.Add(-time.Hour), nil
	case WindowRollingDay:
		return now.Add(-24 * time.Hour), nil
	case WindowRollingWeek:
		return now.Add(-7 * 24 * time.Hour), nil
	case WindowLifetime:
		// The zero time: every draw the Card has made counts.
		return time.Time{}, nil
	default:
		return time.Time{}, fmt.Errorf("%w: %q", ErrUnknownWindow, w)
	}
}

// Aggregate is one cumulative cap.
type Aggregate struct {
	Quantity Quantity
	Limit    int64
	Window   Window
	// Measure is independent of the quantity. Omitted values use the
	// defaults: counts measure authorized attempts, sums measure effects.
	// Each draw stores its effective measure; edits cannot reinterpret it.
	Measure Measure
	// ExtraRoom is a confirmed revision with fixed dates. Expiration changes
	// the ceiling, never the usage ledger or the lifetime of a held call.
	ExtraRoom []RoomGrant `json:",omitempty"`
	// Origin says whose total it is: OriginOwner (empty) or OriginGuard,
	// KIFF's own ceiling. Enforcement never reads it: a guard is refused at
	// its figure exactly as an owner's total. It's part of the Card, so a
	// change of origin is a change the owner signs.
	Origin Origin `json:",omitempty"`
}

// Origin is whose a total is.
type Origin string

const (
	// OriginOwner is a limit the owner chose: the default, stored empty.
	OriginOwner Origin = ""
	// OriginGuard is KIFF's safety ceiling on a Card whose other rules
	// already bind (a pay's purchase rule; an amount's total): GuardLimit
	// calls a calendar day, for no item. It's said as KIFF's, never as the
	// owner's limit.
	OriginGuard Origin = "guard"
)

// GuardLimit is KIFF's safety ceiling: the only figure a guard may carry.
const GuardLimit = 10_000

// Guard reports whether a is KIFF's safety ceiling.
func (a Aggregate) Guard() bool { return a.Origin == OriginGuard }

// ParseOrigin reads the authored origin: "owner" or empty for the owner's,
// "guard" for KIFF's.
func ParseOrigin(s string) (Origin, error) {
	switch s {
	case "", "owner":
		return OriginOwner, nil
	case "guard":
		return OriginGuard, nil
	}
	return "", fmt.Errorf("%w: origin must be \"owner\" or \"guard\", got %q", ErrInvalidMandate, s)
}

// PerItem reports whether a is counted for each value of a parameter apart.
// Such a total has one balance per item, so it has no single "used", no
// forecast or warning, and no extra room.
func (a Aggregate) PerItem() bool { return a.Quantity.Per != "" }

// Grant scopes a mandate to actions. In this version a grant says which
// actions the cap applies to; it does not itself confer authority (see
// the package comment).
type Grant struct {
	Action string
	// EntityStates optionally narrows the grant further. Empty means
	// the grant applies in whatever states the action contract already
	// allows — the mandate never widens what the domain permits.
	EntityStates []string
	// PerAction caps what a single action under this grant may carry,
	// whatever the Card's totals have left (`per_action_max`). "Up to €500 each" is the
	// limit a person reads first, and the one that catches the single
	// large mistake a total cannot. Empty means no per-action limit.
	PerAction []PerActionLimit
	// Resources optionally names what the action may be taken on:
	// refund_order only for order_id ord_123. A call on anything else is
	// outside the Card, held or refused like a per-action breach, never
	// "not covered", which would widen authority. Nil means any resource,
	// as before.
	Resources *ResourceScope `json:",omitempty"`
	// NextSteps names what the Card's owner may answer instead of a plain
	// refusal when an action under this grant is held, e.g.
	// return_first. The agent reads the chosen step when it collects the
	// call. Empty means approve or refuse only, as before.
	NextSteps []string `json:",omitempty"`
	// Opens are the categories of call the owner opened on this action
	// (K4): irreversible, delete or money, each
	// refused until opened, and optionally only for one value of one
	// argument ("finalize" on status). A money opening lets a call run on
	// its own only within a per-action limit on its amount and a total the
	// Card also holds (BoundedMoney); with either missing, each call is the
	// owner's to approve.
	Opens []Opening `json:",omitempty"`
	// Purchase is how a purchase under this grant is decided (Thune): ask
	// each time, or buy within these limits. Nil: no purchases.
	Purchase *PurchaseRule `json:",omitempty"`
	// Kind is the class the owner signed for the action's tool (KindClass):
	// write, irreversible or delete. It may be stricter than KIFF's class
	// for the tool, or lower than a class KIFF only guessed from the tool's
	// name, never below the floor the gateway reads from its tables on each
	// call. Empty: the call's class is KIFF's, as before.
	Kind string `json:",omitempty"`
	// KindFrom is where the kind shown came from (reviewed, app, guess or
	// person), for the apps to draw. KIFF never decides on it.
	KindFrom string `json:",omitempty"`
	// SaidOf is the owner's whole word on a tool nobody reviewed, beside the kind write: it only changes something, nobody else can
	// see what it does, and it isn't billed and starts nothing elsewhere. It's the digest of the tool they said it of, and a call
	// counts it only while the tool is that one (Request.SaidOf). Its calls then run with no number of theirs, under KIFF's own stop.
	// Beside the kind read it's a look that its app marks as one (LooksByMark), held to that tool the same way.
	SaidOf string `json:",omitempty"`
}

// ResourceScope limits a grant to calls whose string parameter is one
// of Values. Values match exactly; the parameter name matches without
// regard to case, as everywhere else on a Card.
// Opening is one category the owner opened on a grant's action (K4): its
// class, and when Argument is set, only for calls whose Argument is Value.
type Opening struct {
	Class    string
	Argument string `json:",omitempty"`
	Value    string `json:",omitempty"`
	// Within marks a money opening signed under the words that a money call
	// runs on its own within the Card's bounds (BoundedMoney). A money Card
	// signed before them carries none, and each of its calls asks its owner
	// until they sign it again. Only money carries it (validateOpens).
	Within bool `json:",omitempty"`
	// Total marks such an opening on a Card signed under the words that its
	// total in the amount is enough, with no cap on each call (sumBounds): the
	// currency that total was signed in, KIFF's own read of the tool's
	// (AsSignedNow), never a client's. "" asks each call: a Card signed before
	// those words, which said so, or one whose tool names no currency.
	Total string `json:",omitempty"`
}

// AsSignedNow is m as a Card signed under today's words: each money opening
// that runs within the Card's bounds, on a grant the Card has a total of the
// owner's for in an amount the grant doesn't cap, is marked with the currency
// of that amount (Total). unitOf says the currency action's calls carry param
// in, "" when KIFF doesn't know it. Only a Card read from what its owner is
// about to sign goes through it, never one in force.
func AsSignedNow(m Mandate, unitOf func(action, param string) string) Mandate {
	m.Grants = slices.Clone(m.Grants)
	for i, g := range m.Grants {
		unit := ""
		for _, a := range m.Aggregates {
			if a.OwnerSumOn(g.Action, a.Quantity.Parameter) && !g.CapsAmount(a.Quantity.Parameter) && unit == "" {
				unit = strings.ToUpper(strings.TrimSpace(unitOf(g.Action, a.Quantity.Parameter)))
			}
		}
		g.Opens = slices.Clone(g.Opens)
		for j, o := range g.Opens {
			g.Opens[j].Total = ""
			if o.Class == ClassMoney && o.Within {
				g.Opens[j].Total = unit
			}
		}
		m.Grants[i] = g
	}
	return m
}

// WithTotalsOf is m with the mark that a total is enough (Opening.Total) only
// on the actions told says its owner was told go ahead, in the currency the
// mark names: each payment of any other, or in any other, asks.
func WithTotalsOf(m Mandate, told func(action, unit string) bool) Mandate {
	m.Grants = slices.Clone(m.Grants)
	for i, g := range m.Grants {
		g.Opens = slices.Clone(g.Opens)
		for j, o := range g.Opens {
			if o.Total != "" && !told(g.Action, o.Total) {
				g.Opens[j].Total = ""
			}
		}
		m.Grants[i] = g
	}
	return m
}

// Classes K4 refuses until a grant opens them.
const (
	ClassIrreversible = contract.ClassIrreversible
	ClassDelete       = contract.ClassDelete
	ClassMoney        = contract.ClassMoney
)

// GatedClass reports whether K4 refuses class until a grant opens it.
func GatedClass(class string) bool {
	return class == ClassIrreversible || class == ClassDelete || class == ClassMoney
}

type ResourceScope struct {
	Parameter string
	Values    []string
}

// Resource scope bounds: a scope lists named things, not a pattern.
const (
	MaxResourceValues = 100
	MaxResourceLength = 256
)

// PerActionLimit is the most one action may carry of a summed parameter.
// Only `sum(<parameter>)`: a per-action count is always one.
type PerActionLimit struct {
	Quantity Quantity
	Max      int64
}

// grantsFor returns the grants that cover an action in an entity state,
// the same match Covers makes.
func (m Mandate) grantsFor(action, entityState string) []Grant {
	var out []Grant
	for _, g := range m.Grants {
		if !strings.EqualFold(g.Action, action) {
			continue
		}
		if len(g.EntityStates) == 0 {
			out = append(out, g)
			continue
		}
		for _, s := range g.EntityStates {
			if strings.EqualFold(s, entityState) {
				out = append(out, g)
				break
			}
		}
	}
	return out
}

// Mandate is a bounded, revocable grant of authority to one or more
// named agents, its holders.
type Mandate struct {
	ID       string
	TenantID string
	// Subject is the first holder: the only one on a Card that is not
	// shared, which is the default. Holders lists every holder, Subject
	// first; empty means Subject alone (Cards read before holders were
	// stored, and callers that set only Subject).
	Subject string
	Holders []string
	// Domain is the name of the domain the card was issued for, as it
	// was named then. DomainID is that domain's immutable id,
	// recorded at issuance; when set, the card applies to that domain
	// under whatever name it has now. Cards issued before it have no
	// DomainID and match by Domain, as they always did.
	Domain      string
	DomainID    string
	Environment string
	Grants      []Grant
	Aggregates  []Aggregate
	ValidFrom   time.Time
	ValidUntil  time.Time
	RevokedAt   *time.Time
	// ArchivedAt hides a lapsed card from the working inventory. It is
	// presentation state only: draws, revisions and receipts remain.
	ArchivedAt *time.Time
	// Location names the timezone calendar windows reset in. Empty is
	// UTC.
	Location string
	// DefaultLocation is resolved only for a new Card with no explicit
	// location. Reissues keep their current location under the Card lock.
	// It is an issuance input, never persisted or exposed as Card terms.
	DefaultLocation string `json:"-"`
	// OnExceed is what happens to work outside the Card: OnExceedOwner
	// holds it for the owner, OnExceedRefuse refuses it. Cards that
	// existed before the policy read as refuse.
	OnExceed string
	// HoldExpiry is how long work held for the owner waits for an answer
	// before it is refused. Zero is UnsaidHoldExpiry;
	// HoldExpiryKeep asks Issue to keep the Card's current value.
	HoldExpiry time.Duration
	// Revision is the Card's latest revision number, as read: what a change
	// sends back as expected_revision (IssueChange). Presentation only: no
	// decision reads it, and issuing ignores it.
	Revision int64 `json:"-"`
	// SignedAt is when that revision was issued, as read: a tool's class that KIFF changed since says nothing of what its owner
	// signed (asksOfNewer). Zero where nobody knows.
	SignedAt time.Time `json:"-"`
	// Title is the Card's name for people, such as "Refunds on Stripe".
	// Like ArchivedAt it is presentation only: no decision reads it, and
	// changing it is not a revision. Empty on a reissue keeps the
	// current one; SetTitle changes or clears it.
	Title string
	// FromHold is the held call an issuance was made for ("Allow this from
	// now on"): kept on the revision it writes, never on the Card itself.
	FromHold string `json:"-"`
	// Reask is the digest of planque's re-ask of Setup's reads that an
	// issuance answered (POST /v1/me/setup-reads with reask), signed by the
	// owner's approval key: kept on the revision it writes, never on the
	// Card itself, so a reader of the statement can tell that revision
	// from any other.
	Reask string `json:"-"`
	// DraftID is the agent draft whose confirmation (or trial) issued the
	// Card's current terms. Each issuance sets it: a draft's own id, or
	// empty when the Card was issued or reissued directly. Changing only
	// holders, room or the title keeps it.
	DraftID string `json:",omitempty"`
}

// MaxTitle is the longest Card title, in characters.
const MaxTitle = 60

// CleanTitle trims a Card title and checks it is plain text of at most
// MaxTitle characters. Empty is allowed: a Card without a title.
func CleanTitle(s string) (string, error) {
	t := strings.TrimSpace(s)
	if !utf8.ValidString(t) {
		return "", fmt.Errorf("%w: title must be text", ErrInvalidMandate)
	}
	for _, r := range t {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%w: title must be one line of plain text", ErrInvalidMandate)
		}
	}
	if n := utf8.RuneCountInString(t); n > MaxTitle {
		return "", fmt.Errorf("%w: title is %d characters; at most %d", ErrInvalidMandate, n, MaxTitle)
	}
	return t, nil
}

// Hold expiry bounds: a held action never runs on silence.
const (
	// DefaultHoldExpiry is what a new Card gets when nobody says how long a
	// question waits: a day, so that one asked while its owner sleeps or
	// works is still there. It's written on the Card, and its lines say it.
	DefaultHoldExpiry = 24 * time.Hour
	// UnsaidHoldExpiry is what a Card with none written on it means: those
	// signed before a new Card always had one. Their owners read "10
	// minutes", so it never changes.
	UnsaidHoldExpiry = 10 * time.Minute
	MinHoldExpiry    = time.Minute
	MaxHoldExpiry    = 7 * 24 * time.Hour

	// HoldExpiryKeep asks Issue to keep the Card's current hold expiry,
	// read under its lock, as OnExceedKeep does for the policy: a reissue
	// that does not name one cannot reset it. A new Card gets
	// DefaultHoldExpiry. Never stored.
	HoldExpiryKeep time.Duration = -1
)

// HoldFor is how long work held under this Card waits for its owner.
func (m Mandate) HoldFor() time.Duration {
	if m.HoldExpiry <= 0 {
		return UnsaidHoldExpiry
	}
	return m.HoldExpiry
}

// Covers reports whether this mandate applies to an action, and in the
// entity's current state.
func (m Mandate) Covers(action, entityState string) bool {
	for _, g := range m.Grants {
		if !strings.EqualFold(g.Action, action) {
			continue
		}
		if len(g.EntityStates) == 0 {
			return true
		}
		for _, s := range g.EntityStates {
			if strings.EqualFold(s, entityState) {
				return true
			}
		}
	}
	return false
}

// Changeable reports whether a change can be made to the mandate at now:
// not revoked by now, not archived, not past its end. A Card that starts
// later can be changed before it starts, and one revoked for a later time
// until then: Active differs only there, being about calls, not changes.
func (m Mandate) Changeable(now time.Time) bool {
	if m.RevokedAt != nil && !now.Before(*m.RevokedAt) {
		return false
	}
	if m.ArchivedAt != nil {
		return false
	}
	return m.ValidUntil.IsZero() || now.Before(m.ValidUntil)
}

// Active reports whether the mandate is in force at now.
func (m Mandate) Active(now time.Time) bool {
	if m.RevokedAt != nil && !now.Before(*m.RevokedAt) {
		return false
	}
	if !m.ValidFrom.IsZero() && now.Before(m.ValidFrom) {
		return false
	}
	if !m.ValidUntil.IsZero() && !now.Before(m.ValidUntil) {
		return false
	}
	return true
}

// Loc resolves the mandate's timezone, defaulting to UTC. An
// unparseable name resolves to UTC rather than erroring: a mandate
// should not stop bounding spend because a timezone database is stale.
func (m Mandate) Loc() *time.Location {
	if m.Location == "" {
		return time.UTC
	}
	if loc, err := time.LoadLocation(m.Location); err == nil {
		return loc
	}
	return time.UTC
}

// MaxHolders bounds how many agents can share one Card.
const MaxHolders = 20

// HolderList is every holder of the Card, the first one first.
func (m Mandate) HolderList() []string {
	if len(m.Holders) > 0 {
		return append([]string(nil), m.Holders...)
	}
	if m.Subject == "" {
		return nil
	}
	return []string{m.Subject}
}

// HeldBy reports whether agent is one of the Card's holders. Every check
// that used to compare the Card's subject with the requesting agent asks
// this instead: a Card applies to each of its holders.
func (m Mandate) HeldBy(agent string) bool {
	for _, h := range m.HolderList() {
		if h == agent {
			return true
		}
	}
	return false
}

// withHolders returns m holding exactly holders, Subject first.
func (m Mandate) withHolders(holders []string) Mandate {
	m.Holders = append([]string(nil), holders...)
	if len(holders) > 0 {
		m.Subject = holders[0]
	}
	return m
}

// removedHolders is who held before and does not after.
func removedHolders(before, after []string) []string {
	keep := make(map[string]bool, len(after))
	for _, h := range after {
		keep[h] = true
	}
	var out []string
	for _, h := range before {
		if !keep[h] {
			out = append(out, h)
		}
	}
	return out
}

// keepHolders resolves the holders a reissue writes, given the holders
// the Card has (before; nil for a new Card). Naming holders sets them. A
// reissue that names only a subject keeps a shared Card's holders when
// that subject is its first holder: changing a Card's limits must not
// quietly stop sharing it. Naming a different subject gives the Card to
// that agent alone, as a reissue always did.
func keepHolders(m Mandate, before []string) []string {
	if len(m.Holders) > 0 {
		return m.Holders
	}
	if len(before) > 0 && before[0] == m.Subject {
		return before
	}
	return []string{m.Subject}
}

// Same says whether q and o are one quantity: the same kind and parameter,
// counted for the same actions and per the same item parameter. A total for
// fewer actions is another total, never the same one narrowed.
func (q Quantity) Same(o Quantity) bool {
	return q.Kind == o.Kind && q.Parameter == o.Parameter && strings.EqualFold(q.Per, o.Per) &&
		slices.Equal(q.actionsKey(), o.actionsKey())
}
