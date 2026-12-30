package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Registration is the body of POST /v1/connections: one tool on a remote MCP
// server, and what KIFF governs on it.
type Registration struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	Tool      string `json:"tool"`
	AmountArg string `json:"amount_argument"`
	// AmountUnit and AmountScale say what the amount means, for display:
	// "EUR" with 2 when the tool takes cents. Optional.
	AmountUnit  string `json:"amount_unit"`
	AmountScale *int   `json:"amount_scale"`
	// AmountFormat is "decimal_string" for a tool that takes its amount as
	// text ("80.00"), counted in minor units at amount_scale; empty for a
	// whole number (connection profiles).
	AmountFormat   string `json:"amount_format"`
	IdempotencyArg string `json:"idempotency_argument"`
	// ResourceArg names the string argument saying what a call is on (an
	// order, a customer), so a Card can be limited to named ones.
	ResourceArg string `json:"resource_argument"`
	// AmountPath and ResourcePath say where a generic tool carries the
	// amount and the resource ("parameters.amount"); FixedArgs are sent on
	// every call and the agent can't set them.
	AmountPath        string          `json:"amount_path"`
	ResourcePath      string          `json:"resource_path"`
	FixedArgs         json.RawMessage `json:"fixed_arguments"`
	OutcomeContract   string          `json:"outcome_contract"`
	OutcomeLookupTool string          `json:"outcome_lookup_tool"`
	// UnitLookup names the read that says which unit a call is in (a
	// payment's currency), so a call in another unit is refused.
	UnitLookup *UnitLookup `json:"unit_lookup"`
	// AmountLookup names the read that says a call's amount (a dispute's),
	// for a tool whose calls don't carry one: KIFF reads it, never the agent.
	AmountLookup *UnitLookup `json:"amount_lookup"`
	// RecipientLookup names the read that says whether a send's recipient
	// wrote in (RecipientLookup): KIFF reads it at the call, never the agent,
	// and a Card's opening lets the send run unasked only to someone who did.
	RecipientLookup *RecipientLookup `json:"recipient_lookup"`
	// HandOver connects a read's second form: the same read, whose answer comes
	// with the links and codes that let somebody in, where the read beside it
	// leaves them out. KIFF asks about each of its calls. A relay's tool only, and
	// never read_only too: a read-only tool is the setup reader's as well.
	HandOver    bool   `json:"hand_over"`
	Credential  string `json:"credential"`
	Description string `json:"description"`
	// Title is the name people see. Empty: the vendor's own MCP title, or
	// its tool's name in words.
	Title string `json:"title"`
	// VendorTool is the tool's own name at its vendor, from the connector
	// that relays it. Optional; one line, like a title.
	VendorTool string `json:"vendor_tool"`
	// App is the app the tool belongs to ("qonto"), from the connector: a
	// lowercase slug, or empty. Its calls are classed by that app's reviewed
	// table; an app with no table is classed by the rules.
	App string `json:"app"`
	// AppName is App as its people know it ("Google Calendar"), from the
	// connector's own catalog, never from who asked for the connection. The
	// lines somebody approves name the app by it. It decides nothing. Kept
	// only for a relay's tool, as App is.
	AppName string `json:"app_name,omitempty"`
	// DestructiveHint is the vendor's own destructiveHint for the tool, as
	// its connector listed it. It only ever raises the tool's class: at
	// least irreversible, or delete for a delete. Default false changes
	// nothing. Kept only for a relay's tool, as App is.
	DestructiveHint bool `json:"destructive_hint"`
	// VendorPins are what the relay sets in the vendor's body after the
	// permit: a value at a vendor path, or a marker that takes the permit's
	// op. Kept only for a relay's tool, as App is.
	VendorPins []Pin `json:"vendor_pins"`
	// DraftFixed is the relay's reading, from the vendor's own description,
	// that the tool creates a draft and leaves nothing to send it
	// (DraftFixed). It lowers the class of a create the rules otherwise hold
	// irreversible, on KIFF's own terms (gateway Tool.draftFixed), and
	// nothing else. Kept only for a relay's tool, as App is.
	DraftFixed *DraftFixed `json:"draft_fixed"`
	// VendorArgs says the arguments the tool takes are its vendor's own, each
	// under the vendor's own name, and that nothing else is sent: its relay
	// renames none, nests none, and sets none but the FixedArgs. Only then does a
	// call's own list of arguments say what the vendor gets, and a reviewed row
	// that reads it lower that call (gateway Tool.sheds). Kept only for a relay's
	// tool, as App is.
	VendorArgs bool `json:"vendor_args,omitempty"`
	// NoSignIn says the tool is on a server that asks no sign-in, given by its address: nobody vouches for it, and what a call sends
	// goes to somebody the person has no account with. A call that carries a value from the person's records asks them each time,
	// and so does one whose values the caller doesn't mark (ArgMark). Kept only for a relay's tool, as App is.
	NoSignIn bool `json:"no_sign_in,omitempty"`
	// ReachesOnly are the addresses that every message of the tool goes to, where the connection fixes them and leaves nothing that
	// names somebody to the agent (MailReaches). It's the relay's word before its person's approval says the same: KIFF draws the
	// Card by it, and lets a call go by it only once that approval is given and names the very same.
	ReachesOnly []string `json:"reaches_only,omitempty"`
	// Calls is where the tool's calls go, for one on a person's own key or of an app's own server: KIFF finds its reviewed row by that (VendorCall). Said when
	// the tool is made and never after, so nothing that a signed Card asks about stops asking. Left out, KIFF knows nothing of the
	// call. Kept only for a relay's tool, as App is.
	Calls *VendorCall `json:"calls,omitempty"`
	// ReadOnly declares the tool only reads; default false keeps the safe
	// behaviour (identical calls within the window are one). They're one too
	// where KIFF knows the call changes something, whatever this says.
	ReadOnly bool `json:"read_only"`
	// Mode and Audience choose who holds the downstream credential: sealed
	// (the default), verify or relay.
	Mode     string `json:"mode"`
	Audience string `json:"audience"`
	// Control marks the account's own control server: its tools are
	// granted to setup_reader too. Only in verify mode, and only from a
	// person: a connector key connects vendors, never a control server.
	Control bool `json:"control"`
}

// RelayUpdate is the body of PATCH /v1/connections/{name}: the fields a vendor
// relay owns on a tool it registered, its app, the vendor's destructive_hint
// and what the relay pins in the vendor's body. A relay's PATCH says all
// three, every time, so nothing is "unchanged by omission".
//
// FixedArgs is the one field it may leave out: the arguments KIFF always
// sends and the agent can't set, for a tool registered before its relay
// pinned any. They narrow the tool, so they're add-only: given to a tool
// with none, each a top-level string argument its schema lists, and never
// changed or taken away after. Left out, the tool's are kept as they are.
type RelayUpdate struct {
	App             *string         `json:"app"`
	DestructiveHint *bool           `json:"destructive_hint"`
	VendorPins      *[]Pin          `json:"vendor_pins"`
	FixedArgs       json.RawMessage `json:"fixed_arguments,omitempty"`
	// AppName is the app's name for people (Connection.AppName). Left out, the
	// tool's is kept.
	AppName string `json:"app_name,omitempty"`
	// VendorArgs is the tool's as registering it says it (Connection.VendorArgs).
	// Left out, it's false: the tool's arguments then say nothing of what's sent.
	VendorArgs bool `json:"vendor_args,omitempty"`
	// NoSignIn is the tool's as registering it says it (Connection.NoSignIn). Once said it stays: left out or false, the tool's is
	// kept, since taking it away would let its calls ask less.
	NoSignIn bool `json:"no_sign_in,omitempty"`
}

// MetaOwnTool is the _meta key, true, by which a relay's list says a tool is the relay's own: what it takes and the words about it
// come from the relay's code, and change when that does. The relay says it from its own record of the grant, and never passes on
// what a vendor's list says under it. KIFF takes new words for a tool it has already only where the list says so.
const MetaOwnTool = "dev.kiff/own_tool"

// Custody modes.
const (
	ModeSealed = "sealed"
	ModeVerify = "verify"
	ModeRelay  = "relay"
)

// Amount formats. FormatMinor, or none, is a whole number in the unit's minor
// units; FormatDecimal is a decimal string, converted exactly at the tool's
// scale.
const (
	FormatMinor   = "integer_minor"
	FormatDecimal = "decimal_string"
)

// TerminalNoEffectV1 is the outcome contract of a trusted executor that
// guarantees its terminal non-actions.
const TerminalNoEffectV1 = "terminal_no_effect_v1"

// UnitLookup is where a tool's calls say their unit (or, as an amount lookup,
// their amount): the read tool Tool, called with the call's resource as
// Argument, and the value at Path in its result (dotted, "currency").
type UnitLookup struct {
	Tool     string `json:"tool"`
	Argument string `json:"argument"`
	Path     string `json:"path"`
}

// RecipientLookup is where a send's recipient is checked at the call: the
// call's RecipientArg is one address; the read tool Tool, called with it as
// Argument and with Fixed's values, lists the mailbox's messages at Items, and
// each message's sender at From, when the mailbox received it at Received
// (RFC 3339, the mailbox's own time, never a header the sender wrote), and its
// mail provider's verdict on that sender at Authenticated (true only on a
// pass). A message counts only when all three say so. Others are the call's
// other arguments that reach someone (cc, bcc, reply_to): a call that sets any
// of them is never bound, so no one rides beside the one who wrote in.
type RecipientLookup struct {
	RecipientArg  string            `json:"recipient_argument"`
	Others        []string          `json:"others,omitempty"`
	Tool          string            `json:"tool"`
	Argument      string            `json:"argument"`
	Fixed         map[string]string `json:"fixed,omitempty"`
	Items         string            `json:"items"`
	From          string            `json:"from"`
	Received      string            `json:"received"`
	Authenticated string            `json:"authenticated"`
}

// Valid reports what is wrong with l as t's recipient lookup, "" when
// nothing: t is a write, the read is another tool, and every name and path
// is one KIFF can read.
func (l RecipientLookup) Valid(t LookupTool) string {
	switch {
	case t.ReadOnly:
		return "recipient_lookup is for a send: a read reaches no one"
	case !ValidToolName(l.RecipientArg) || l.RecipientArg == t.AmountArg || l.RecipientArg == t.ResourceArg:
		return "recipient_lookup.recipient_argument must name the call's argument that takes its one recipient"
	case !ValidToolName(l.Tool) || l.Tool == t.Name:
		return "recipient_lookup.tool must name another of the account's tools: a read on the same connection"
	case !ValidToolName(l.Argument):
		return "recipient_lookup.argument must name the read's argument that takes the address"
	}
	seen := map[string]bool{l.RecipientArg: true}
	for _, o := range l.Others {
		if !ValidToolName(o) || seen[o] {
			return "recipient_lookup.others must name the call's other arguments that reach someone, each once and never the recipient_argument"
		}
		seen[o] = true
	}
	for k, v := range l.Fixed {
		if !ValidToolName(k) || k == l.Argument || len(v) > 256 {
			return "recipient_lookup.fixed must name the read's other arguments, each with a short value"
		}
	}
	for name, p := range map[string]string{"items": l.Items, "from": l.From, "received": l.Received, "authenticated": l.Authenticated} {
		if _, ok := PathSegments(p); !ok {
			return "recipient_lookup." + name + " must be a dotted path in the read's result, such as messages"
		}
	}
	return ""
}

// LookupTool is what a lookup is checked against: the tool it looks up for.
type LookupTool struct {
	Name, AmountArg, AmountUnit, ResourceArg, AmountPath string
	ReadOnly                                             bool
}

// Valid reports what is wrong with l as t's unit lookup, "" when nothing: t
// needs an amount in a unit and a resource for the read to look up.
func (l UnitLookup) Valid(t LookupTool) string {
	switch {
	case t.ReadOnly:
		return "unit_lookup is for a write: a read has no amount for a Card to count"
	case t.AmountArg == "" || t.AmountUnit == "" || t.ResourceArg == "":
		return "unit_lookup needs the tool's amount argument, its amount unit and its resource argument"
	case !ValidToolName(l.Tool) || l.Tool == t.Name:
		return "unit_lookup.tool must name another of the account's tools: a read on the same connection"
	case !ValidToolName(l.Argument):
		return "unit_lookup.argument must name the read's argument that takes the resource"
	}
	if _, ok := PathSegments(l.Path); !ok {
		return "unit_lookup.path must be a dotted path in the read's result, such as currency"
	}
	return ""
}

// ValidAmount reports what is wrong with l as t's amount lookup, "" when
// nothing: t needs the amount's name a Card uses and a resource to read, and
// the read is another tool.
func (l UnitLookup) ValidAmount(t LookupTool) string {
	switch {
	case t.ReadOnly:
		return "amount_lookup is for a write: a read has no amount for a Card to limit"
	case t.AmountArg == "" || t.ResourceArg == "":
		return "amount_lookup needs the tool's amount argument (the name its Card uses) and its resource argument"
	case t.AmountPath != "":
		return "amount_lookup reads the amount from the resource, so the tool can't also take it from the call (amount_path)"
	case !ValidToolName(l.Tool) || l.Tool == t.Name:
		return "amount_lookup.tool must name another of the account's tools: a read on the same connection"
	case !ValidToolName(l.Argument):
		return "amount_lookup.argument must name the read's argument that takes the resource"
	}
	if _, ok := PathSegments(l.Path); !ok {
		return "amount_lookup.path must be a dotted path in the read's result, such as amount"
	}
	return ""
}

// Pin is a value a relay sets in the vendor's own body after the permit (a
// status, an account, a refund's marker), as it says at registration. KIFF
// signs them into the permit, so the relay can check what it sends against
// them.
type Pin struct {
	Path   string `json:"path"`
	Value  any    `json:"value,omitempty"`
	Marker bool   `json:"marker,omitempty"`
	// Fixed says that the connection holds the tool to this value, as its person
	// connected it (a discount of 50): a call never sets it, and whoever is asked
	// about a call reads it. It can be any JSON value but null. The account a call
	// acts in is the relay's own, and isn't one.
	Fixed bool `json:"fixed,omitempty"`
}

// UnmarshalJSON reads a pin with its numbers as they're written, never as a
// float, and nothing it doesn't know.
func (p *Pin) UnmarshalJSON(b []byte) error {
	type plain Pin
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	var v plain
	if err := dec.Decode(&v); err != nil {
		return err
	}
	*p = Pin(v)
	return nil
}

// The bounds on a tool's pins. All of them are signed into a permit, which
// travels in a header: MaxPinsBytes is what they take there together.
const (
	MaxVendorPins   = 32
	MaxPinsBytes    = 4 << 10
	MaxPinDepth     = 4
	MaxPinPath      = 128
	MaxPinValueSize = 64
	maxFixedPart    = 64
)

// VendorPinsRefusal says why pins can't be kept, or "": each at a path given
// once, no deeper than MaxPinDepth. A marker has no value. A fixed value is
// whatever JSON its connection fixed, with no number that JSON can't carry
// exactly; any other is a string or a boolean at a path of plain names
// ([a-z0-9_]{1,64}, no array index).
func VendorPinsRefusal(pins []Pin) string {
	if len(pins) > MaxVendorPins {
		return fmt.Sprintf("vendor_pins: at most %d", MaxVendorPins)
	}
	seen, size := map[string]bool{}, 0
	for _, p := range pins {
		if p.Fixed && !fixedPath(p.Path) || !p.Fixed && !pinPath(p.Path) {
			return fmt.Sprintf("vendor_pins: %q isn't a dotted path of names, at most %d deep", p.Path, MaxPinDepth)
		}
		if seen[p.Path] {
			return fmt.Sprintf("vendor_pins: %s is given twice", p.Path)
		}
		seen[p.Path] = true
		if p.Marker {
			if p.Value != nil || p.Fixed {
				return fmt.Sprintf("vendor_pins: %s is a marker, which takes no value", p.Path)
			}
			continue
		}
		if p.Fixed {
			if p.Value == nil {
				return fmt.Sprintf("vendor_pins: %s is fixed at no value", p.Path)
			}
			if n, exact := exactNumbers(p.Value); !exact {
				return fmt.Sprintf("vendor_pins: %s's value holds a number that JSON can't carry exactly (%s): give it as text", p.Path, n)
			}
			b, err := json.Marshal(p)
			if err != nil {
				return fmt.Sprintf("vendor_pins: %s's value isn't JSON", p.Path)
			}
			if size += len(b); size > MaxPinsBytes {
				return fmt.Sprintf("vendor_pins: with %s they take more than %d bytes together", p.Path, MaxPinsBytes)
			}
			continue
		}
		switch v := p.Value.(type) {
		case string:
			if len(v) > MaxPinValueSize {
				return fmt.Sprintf("vendor_pins: %s's value is longer than %d", p.Path, MaxPinValueSize)
			}
		case bool:
		default:
			return fmt.Sprintf("vendor_pins: %s's value must be a string or a boolean, unless the connection fixes it", p.Path)
		}
	}
	return ""
}

// AnyFixed says whether one of pins is a value its connection fixes.
func AnyFixed(pins []Pin) bool {
	return slices.ContainsFunc(pins, func(p Pin) bool { return p.Fixed })
}

// exactNumber says whether n, a JSON number, is the very number that every
// reader gets, one that keeps it as a double too: 50 and 0.1 are, a whole
// number past 2^53 - 1 or a decimal with more digits than a double holds isn't.
func exactNumber(n string) bool {
	if len(n) > 40 {
		return false
	}
	f, err := strconv.ParseFloat(n, 64)
	if err != nil || math.Abs(f) > 1<<53-1 {
		return false
	}
	if f == 0 {
		mantissa, _, _ := strings.Cut(strings.ToLower(n), "e")
		return strings.Trim(mantissa, "-0.") == ""
	}
	sent, ok := new(big.Rat).SetString(n)
	kept, _ := new(big.Rat).SetString(strconv.FormatFloat(f, 'g', -1, 64))
	return ok && sent.Cmp(kept) == 0
}

// exactNumbers says whether every number in v, a decoded JSON value, is one
// that each reader reads alike, and the first that isn't. A float can no longer
// say how it was written, so it isn't one.
func exactNumbers(v any) (string, bool) {
	switch x := v.(type) {
	case json.Number:
		return string(x), exactNumber(string(x))
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64), false
	case []any:
		for _, e := range x {
			if n, exact := exactNumbers(e); !exact {
				return n, false
			}
		}
	case map[string]any:
		for _, e := range x {
			if n, exact := exactNumbers(e); !exact {
				return n, false
			}
		}
	}
	return "", true
}

// fixedPath says whether path is one that a connection can fix a value at: the
// vendor's own names joined by dots, whatever their letters.
func fixedPath(path string) bool {
	parts := strings.Split(path, ".")
	if len(parts) > MaxPinDepth || !utf8.ValidString(path) {
		return false
	}
	for _, part := range parts {
		if part == "" || len(part) > maxFixedPart || strings.ContainsFunc(part, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }) {
			return false
		}
	}
	return true
}

func pinPath(path string) bool {
	if path == "" || len(path) > MaxPinPath {
		return false
	}
	parts := strings.Split(path, ".")
	if len(parts) > MaxPinDepth {
		return false
	}
	for _, part := range parts {
		// Object keys only, never an array index: [a-z0-9_]{1,64}.
		if part == "" || len(part) > 64 || strings.Trim(part, "0123456789") == "" {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
				return false
			}
		}
	}
	return true
}

// DraftFixed is a relay's evidence that a create makes a draft and leaves
// nothing to send it, all read from the vendor's own description by the
// schema's types alone: the body's one switch is Field, an enum the grant
// fixes to Value ("draft"); no other boolean or enum, at any depth; no object
// whose fields the schema doesn't list. DescriptionSHA256 names the
// description it was read from.
type DraftFixed struct {
	Field             string `json:"field"`
	Value             string `json:"value"`
	DescriptionSHA256 string `json:"description_sha256"`
}
