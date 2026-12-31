// Package gateway decides every tool call an agent makes through KIFF
// and forwards, holds or refuses it.
package gateway

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/mcp"
	"github.com/kiff/cloud/gateway/internal/secret"
	"github.com/kiff/cloud/gateway/internal/thune"
)

// Domain is the gateway domain every account's ToolCall contract lives
// in: one per account.
const Domain = "gateway"

// OperationArg is the argument the gateway adds to every tool.
const OperationArg = contract.OperationArg

// AboutArg and ReasonArg are the taf's own words about a call, added to
// every tool that changes something: what the call is about, as the owner
// knows it ("Order 1042"), and why, in a few words ("arrived broken"). KIFF
// keeps them with a held call for its owner to read, labelled as the taf's.
// They never reach the tool, never decide anything and aren't part of the
// call's identity: a retry worded differently is still the same call.
const (
	AboutArg  = "kiff_about"
	ReasonArg = "kiff_reason"
)

// TafWords are AboutArg and ReasonArg as a call sent them.
type TafWords struct{ About, Reason string }

// Tool is a tool an account has connected.
type Tool struct {
	Name string
	// Title is the name people see, as stored at connect; empty for a row
	// the gateway doesn't know one for.
	Title       string
	Description string
	InputSchema json.RawMessage
	// OutputSchema is the output schema the tool's server listed for it, as
	// stored at connect, or nil: it only raises a read (answerHandsOut).
	OutputSchema json.RawMessage
	UpstreamURL  string
	UpstreamTool string
	AmountArg    string
	// AmountUnit and AmountScale say what AmountArg means, for display:
	// unit EUR with scale 2 makes 8000 read as 80.00 EUR. Empty unit: bare.
	AmountUnit     string
	AmountScale    int
	IdempotencyArg string
	// ResourceArg is the string argument naming what a call is on.
	// Its value is sent to KIFF with the amount, so a Card's resource scope
	// can read it. Empty: none is sent.
	ResourceArg string
	// AmountPath and ResourcePath, when set, say where the call carries
	// the amount and the resource ("parameters.amount"); AmountArg and
	// ResourceArg stay the names a Card uses for them. Empty: the
	// argument of that name at the top level.
	AmountPath   string
	ResourcePath string
	// FixedArgs are arguments KIFF always sends and the agent can't set,
	// e.g. {"stripe_api_operation_id": "PostRefunds"}.
	FixedArgs json.RawMessage
	// HandOver: the tool is a read's second form, whose answer comes with the
	// links and codes that let somebody in (contract.Registration.HandOver).
	HandOver bool
	// ReadOnly: its connection says the tool only reads. What KIFF makes of a
	// call is its own to say (Class), and so is whether one asked again is a
	// look made afresh (looksAfresh).
	ReadOnly bool
	// VendorTool is the tool's own name at its vendor, when its connector
	// gave one, and App the app it belongs to (K4): what its class is
	// computed from.
	VendorTool string
	App        string
	// DestructiveHint: the vendor marks the tool destructive. It only
	// raises the tool's class (Classify).
	DestructiveHint bool
	// VendorPins are what its relay sets in the vendor's body after the
	// permit, signed into the permit.
	VendorPins []VendorPin
	// DraftFixed is its relay's evidence that the tool creates a draft and
	// leaves nothing to send it: KIFF lowers such a create on its own terms
	// (draftFixed), and only from irreversible to write.
	DraftFixed *DraftFixed
	// VendorArgs: its relay says the arguments it takes are the vendor's own, and
	// all that's sent (contract.Connection.VendorArgs).
	VendorArgs bool
	// NoSignIn: it's on a server that asks no sign-in (contract.Connection.NoSignIn).
	NoSignIn bool
	// ClassWas are the classes KIFF gave it before the one it has, oldest first (gateway.tools.class_was).
	ClassWas []contract.ClassSpan
	// PlainSince is since when KIFF can tell the tool's plain calls by what they send, where it couldn't before
	// (gateway.tools.class_plain_since); zero where it always could, or can't.
	PlainSince time.Time
	// PlainUndated: its record says that KIFF can't tell them, or says nothing yet of a tool it tells by an argument's value. If t can
	// now, its record hasn't caught up (it's written after the change, and may fail): since when is now, so a Card signed before asks.
	PlainUndated bool
	// ReachesOnly are the addresses its relay says each call reaches alone, and SignedOnly the ones its person's approval names
	// (contract.Registration.ReachesOnly, the profile's resource.only): only where the two agree is a send held to them.
	ReachesOnly, SignedOnly []string
	// SignedSites are the sites that the approval of a browser's connection names (contract.SitesNamed).
	SignedSites []string
	// Calls is where its calls go, on a person's own key, or nil (contract.Registration.Calls).
	Calls *VendorCall
	// PinsSigned: the tenant is on SignPins, so what its relay pins can say
	// what a call does (Gateway.tools sets it).
	PinsSigned bool
	// Control: the account's own control server's tool (kiff/tafs#206),
	// granted to SetupReaderRole too, read-only or not.
	Control bool
	// Mode is who holds the downstream credential: ModeSealed
	// (KIFF), ModeVerify (nobody; the tool checks the permit) or
	// ModeRelay (the customer's relay). Audience is what the tool or
	// relay expects in the permit.
	Mode              string
	Audience          string
	OutcomeContract   string
	OutcomeLookupTool string
	// ProfileRevision is the owner-approved profile in force (connection profiles),
	// or nil.
	ProfileRevision *int64
	// Verify is the profile's read after a 2xx write, or nil.
	Verify *VerifyRead
	// Status is the profile's read that finds the operation at the vendor
	// by its operation id, or nil (status.go).
	Status *StatusRead
	// Claim is the kind of action the profile marks this write as
	// (dispute_answer, reminder): one agent at a time acts on one object
	// for it (claim.go). "" for none.
	Claim string
	// ClaimRelated is where the object of a related kind of action sits in
	// the amount lookup's read (a dispute's charge, for refunds already
	// made on it), or nil (claim.go).
	ClaimRelated *ClaimRelated
	// Probation: a money operation whose profile no test call proved; its
	// first sent calls are the owner's to confirm (connection profiles: probation).
	Probation bool
	// Money: the profile says the operation moves or records money. On a
	// connection where KIFF holds the key, every call of it asks the owner
	// (OwnerAskParam).
	Money bool
	// AskEachCall: the profile holds every call of the operation for the
	// owner, whatever its custody (OwnerAskEachCall).
	AskEachCall bool
	// ReviewedEffect: a reviewed catalog profile (source catalog, merged by
	// review) names the operation as a write and declares what it does as
	// one that neither moves money nor reaches anyone outside: writes, a
	// draft until approved, or a browser's open (Tool.unproved).
	ReviewedEffect bool
	// Paused says why the operation is paused, "" when it runs.
	Paused string
	// AmountFormat is FormatDecimal when the call carries its amount as a
	// decimal string, from the profile; else a whole number in minor units.
	AmountFormat        string
	ConnectionCreatedAt time.Time
	// UnitLookup, when set, is the read that says which unit a call is in
	// (a payment's currency): a call in another unit than AmountUnit is
	// refused before KIFF decides it.
	UnitLookup *UnitLookup
	// AmountLookup, when set, is the read that says a call's amount (a
	// dispute's): the call doesn't carry one, and KIFF puts what the read
	// says under AmountArg before deciding (amount.go).
	AmountLookup *UnitLookup
	// RecipientLookup, when set, is the read that says whether a send's
	// recipient wrote in: KIFF makes it at the call and tells the decision
	// (recipient.go), so a Card's opening answers only a send to someone who did.
	RecipientLookup *RecipientLookup
	// Case, when set, is the profile operation's case block: a refund
	// that goes through thune's governed path (refund.go).
	Case *CaseProfile
	// NoEffect are the vendor statuses its profile says mean nothing
	// happened.
	NoEffect []int
	// caseRead: the call is a refund case's own read (refund.go caseReader),
	// whose answer stays in the gateway and never reaches the agent. A pinned
	// twin (pinnedTwin) doesn't make it hand out: a twin asks for the link its
	// answer carries, and here no one gets that link. Its class is the twin's
	// as on any call. Set only by callTool, from the context caseReader marks.
	caseRead bool
	// practice: how KIFF knows what a practice run's read does (howLookIsKnown),
	// on one made for real; "" on any other call. Set only by callTool.
	practice string
	// asked: the tool is one the connection service asked KIFF to class
	// before it connects it (classify_route.go), so it is on one of its
	// grants, as onPlanqueGrant reads a connected tool. Set only by that
	// route.
	asked bool
	// marks are where each value the call types came from, by ref, as the
	// agents runtime marked the request (provenance.go). Set only by
	// callTool, from the request's _meta, never from the call's arguments.
	marks map[string]string
}

// Custody modes.
const (
	ModeSealed = contract.ModeSealed
	ModeVerify = contract.ModeVerify
	ModeRelay  = contract.ModeRelay
)

// PermitHeader carries the execution permit on a forwarded tools/call.
const PermitHeader = "KIFF-Permit"

// SealedReleaseHeader carries, beside a sealed fill's call, the release the
// owner's phone signed for it (tafs-chrome/release/v1), as apps/api handed it
// once on the allowed decision: the JSON, base64url without padding. It goes
// in a header, never in the call's arguments, so the held arguments are sent
// byte for byte and a taf can't set it: only the gateway writes its headers.
// planque puts it on the Chrome's step, and the extension checks it.
const SealedReleaseHeader = "KIFF-Sealed-Release"

// ControlTransportHeader carries, on every request to the account's own
// control server (tafs cloud: Coach's tools, a door's send), the secret that
// server shares with the gateway alone, as a relay's transport credential
// does: a permit alone, taken from a decide, doesn't reach it. The gateway's
// HTTP client puts it on requests to the origins its config names, and only
// there (mcp.WithOriginHeader); a tool call goes with it only for a Control
// row (forControl). It's never logged.
const ControlTransportHeader = "KIFF-Control-Transport"

// forControl withholds the control transport from t's call unless t is the
// account's control server's own (a Control row): a row someone else connected
// at that origin, decided on its own class, never carries it.
func forControl(ctx context.Context, t Tool) context.Context {
	if t.Control {
		return ctx
	}
	return mcp.WithoutOriginHeader(ctx)
}

// needsPermit reports whether the tool runs only with an execution permit.
func (t Tool) needsPermit() bool { return t.Mode == ModeVerify || t.Mode == ModeRelay }

// OwnerAskParam is the parameter KIFF is told, with a reason code, that
// every call of a tool is the owner's to approve, however much room the
// Card has (apps/api GatewayOwnerAskParam). apps/api words the code; the
// Card's limits still apply, and a Card set to refuse what's outside it
// refuses the call.
const OwnerAskParam = contract.ParamOwnerAsk

// OwnerAskSealedMoney is the code for a money tool on a connection where
// KIFF holds the key: no permit binds the call at the tool, so a person
// approves each one.
const OwnerAskSealedMoney = contract.OwnerAskSealedMoney

// OwnerAskEachCall is the code for an operation whose reviewed profile
// holds every call for its owner (ask_each_call): a website's checkout.
const OwnerAskEachCall = contract.OwnerAskEachCall

// OwnerAskRunRecord is the code for a call its run asked KIFF to hold
// (HoldHeader): another call in the run didn't go through, or its outcome
// isn't known, so this one waits for the owner (apps/api
// words.OwnerAskRunRecord).
const OwnerAskRunRecord = contract.OwnerAskRunRecord

// HoldHeader is a run's request that KIFF hold this call for its owner
// (kiff/agents keeps a post to someone outside the run once its record has
// a call that didn't go through). It only ever adds an ask: whatever its
// value, or with the header given twice, the call carries OwnerAskRunRecord,
// and a call without it is decided as before. Who answers is KIFF's, never
// the header's. Nothing signs it: a runtime can only hold its own calls.
const HoldHeader = "KIFF-Hold"

// OwnerAskSealedFill is the code for a call that fills a sign-in saved on
// the owner's phone: a step of its own is {saved: [{ref, part}]}, or it names
// v1's sealed handle (namesSealed). Every one waits for the owner, whatever
// the Card, and is allowed once, with the phone's release (apps/api
// sealed_fill.go).
const OwnerAskSealedFill = contract.OwnerAskSealedFill

// namesSealed reports whether v names a sealed fill: a step of its own
// "steps" with a "saved" key (release v2), or v1's sealed handle, a "sealed"
// key whose value is "sec_" followed by an id and a part, at any depth. It is
// apps/api's namesSealed (sealed_fill.go), so the gateway asks for exactly
// the calls KIFF takes a release for. A saved step is read only in the call's
// own steps, so another tool's "saved" argument is never one. Nothing else
// is checked here: a malformed one still asks, and the describe refuses it.
// v1's handle is still named, so a call written for it waits for its owner
// and is refused, never sent.
func namesSealed(v any) bool {
	return namesSaved(v) || namesHandle(v)
}

// namesSaved says v's own steps have one with a "saved" key.
func namesSaved(v any) bool {
	m, _ := v.(map[string]any)
	steps, _ := m["steps"].([]any)
	for _, st := range steps {
		if s, ok := st.(map[string]any); ok {
			if _, saved := s["saved"]; saved {
				return true
			}
		}
	}
	return false
}

// namesHandle finds v1's sealed handle in v, at any depth.
func namesHandle(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if s, ok := x.(string); ok && k == "sealed" && strings.HasPrefix(s, "sec_") && strings.Contains(s, ":") {
				return true
			}
			if namesHandle(x) {
				return true
			}
		}
	case []any:
		for _, x := range t {
			if namesHandle(x) {
				return true
			}
		}
	}
	return false
}

// ownerAsk is the code for why every call of t asks its owner, or "": an
// operation its profile holds on every call, a tool its app's reviewed table
// marks as handing out access (hands_out: a credential or a bearer link, read
// or not; no Card's count answers it), or a money operation that no permit
// binds at the tool (any custody but verify or relay).
func (t Tool) ownerAsk() string {
	if t.handsOut() {
		return OwnerAskEachCall
	}
	if t.AskEachCall && !t.ReadOnly {
		return OwnerAskEachCall
	}
	if t.Money && !t.ReadOnly && !t.needsPermit() {
		return OwnerAskSealedMoney
	}
	return ""
}

// EachCallWhyParam says why a call that asks every call (each_call) asks,
// when it isn't what "every call of this tool" says: EachCallWhyHandsOutRead
// for a read whose answer hands out access, EachCallWhyRecords for a browser
// call carrying a value from the person's records. apps/api words the
// owner's hold and the agent's line from it, never "moves money"; it takes no
// part in the decision (GatewayEachCallWhyParam).
const EachCallWhyParam = contract.ParamEachCallWhy

// AmountArgParam names the argument a call carries its money amount under,
// the tool's AmountArg, so apps/api bounds a money call only by sums on it
// (GatewayAmountArgParam). Sent only when the amount is under that name.
const AmountArgParam = contract.ParamAmountArg

// AmountCurrencyParam is the currency that amount is in, as apps/api reads it
// (GatewayAmountCurrencyParam). Sent only when this call's is known
// (saysCurrency): a connection's own currency isn't what its vendor charges in.
const AmountCurrencyParam = contract.ParamAmountCurrency

// The values of EachCallWhyParam.
const (
	EachCallWhyHandsOutRead = "hands_out_read"
	// EachCallWhyHandsOut: its answer hands out access, and nothing marks the tool
	// a read, so whether it only looks isn't known: a reviewed row says what a tool
	// hands out, never whether it made it. It words nothing.
	EachCallWhyHandsOut = "hands_out"
	EachCallWhyRecords  = "records"
	// EachCallWhyHandOver: a read connected to hand its links over (HandOver),
	// and the one why whose yes lets them through: the hold says they go to the
	// agent, and the permit says hand_over (contract.DoesHandOver). Never what
	// KIFF read in a row or guessed from an answer's shape.
	EachCallWhyHandOver = "hand_over"
	// EachCallWhyPlain: a call that sheds its row's fact (onlySends), which doesn't
	// ask. It words nothing: its permit says plain (contract.DoesPlain), so the
	// relay leaves any way in out of its answer.
	EachCallWhyPlain = "plain"
)

// eachCallWhy is EachCallWhyParam for a call sent with params: "" unless it
// asks each_call for a records value, or as a call whose answer hands out
// access: a read, where the owner declared the tool only reads.
func (t Tool) eachCallWhy(args, params map[string]any) string {
	if params[OwnerAskParam] == nil && t.onlySends(args) {
		return EachCallWhyPlain
	}
	if params[OwnerAskParam] != OwnerAskEachCall {
		return ""
	}
	switch {
	case t.carriesARecord(t.marks):
		return EachCallWhyRecords
	case !t.handsOut() && !t.handsOutOnCall(args):
		return ""
	case t.HandOver && t.looksWithoutTheMark():
		return EachCallWhyHandOver
	case t.ReadOnly:
		return EachCallWhyHandsOutRead
	}
	return EachCallWhyHandsOut
}

// looksWithoutTheMark says whether a tool connected to hand its links over is
// the form of a read: KIFF classes it a read once it's marked as one alone.
// Its registration never marks it read-only itself, since a read-only tool is
// the setup reader's too (Contract).
func (t Tool) looksWithoutTheMark() bool {
	t.HandOver, t.ReadOnly = false, true
	c, _ := t.ClassBy()
	return c == ClassRead
}

// OwnerAskToolParam carries, beside a run's hold (OwnerAskRunRecord), the
// code the call asks its owner with on its own (each_call, sealed_money, a
// refund's or an invoice's), so KIFF still refuses it where a Card set to
// stop would refuse it without the hold: the hold only ever adds an ask,
// never takes one away (apps/api GatewayOwnerAskToolParam).
const OwnerAskToolParam = contract.ParamOwnerAskTool

// withHold is params as KIFF is asked with them under the run's hold
// (HoldHeader): its code takes the ask's place, so the owner reads why this
// call waits, and the call's own code, if any, goes beside it
// (OwnerAskToolParam). A sealed fill keeps its own: it is allowed only with
// the phone's release. Applied when the call is sent to KIFF (proposal,
// trialResult), after every own code is set, on a copy: a path that skips its
// own code when one is set never mistakes the hold's for it. Both are taken
// out before the call is compared or recorded (apps/api takeOwnerAsk), so
// they never change what a yes binds.
func (a *agent) withHold(params map[string]any) map[string]any {
	if !a.hold || params[OwnerAskParam] == OwnerAskSealedFill {
		return params
	}
	held := maps.Clone(params)
	if own, _ := held[OwnerAskParam].(string); own != "" {
		held[OwnerAskToolParam] = own
	}
	held[OwnerAskParam] = OwnerAskRunRecord
	return held
}

// forwardArgs is the exact argument object sent to the tool: the agent's
// arguments plus the operation id under the tool's idempotency argument.
// apps/api hashes these bytes into the permit, so they are built once.
// Numbers go as the agent wrote them: read as doubles, an 18-digit id
// would reach the tool rounded to another id.
func forwardArgs(t Tool, in invocation.Invocation) json.RawMessage {
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(in.Arguments))
	dec.UseNumber()
	_ = dec.Decode(&args)
	if args == nil {
		args = map[string]any{}
	}
	if t.IdempotencyArg != "" {
		args[t.IdempotencyArg] = in.Key
	}
	if t.Case != nil {
		// KIFF keeps the request with the call; the processor never sees it.
		delete(args, RequestArg)
	}
	body, _ := json.Marshal(args)
	return body
}

// Catalog lists an account's connected tools.
type Catalog interface {
	Tools(ctx context.Context, tenantID string) ([]Tool, error)
}

// API is the part of apps/api the gateway uses.
type API interface {
	Me(ctx context.Context, key string) (kiffapi.Me, error)
	// AgentCard reads the agent's Cards; trial is the request's KIFF-Trial.
	AgentCard(ctx context.Context, key, trial string) (kiffapi.AgentCard, error)
	// OtherAgentCard reads another agent's live Cards, for Setup's key only.
	OtherAgentCard(ctx context.Context, key, agent string) (kiffapi.AgentCard, error)
	RequestToolCall(ctx context.Context, key, domain, entityID, agentID string, at time.Time) error
	Decide(ctx context.Context, key string, p kiffapi.Proposal) (kiffapi.Decision, error)
	Holds(ctx context.Context, key string, ids []string) ([]kiffapi.Hold, error)
	// AskAgain asks whether another run's identical call joins a held one.
	AskAgain(ctx context.Context, key, exception, runGrant string) (kiffapi.Hold, bool, error)
	Trial(ctx context.Context, key string, t kiffapi.TrialCall) (kiffapi.TrialDecision, error)
	// TrialOpen reports whether a draft is being tried (kiff/tafs#173).
	TrialOpen(ctx context.Context, key, draft string) (bool, error)
}

// Credentials decrypts an account's stored credential for a tool, or
// returns "" when the tool has none.
type Credentials interface {
	Credential(ctx context.Context, tenantID, tool string) (string, error)
}

// Forwarder calls a connected tool.
type Forwarder interface {
	CallTool(ctx context.Context, url, bearer, tool string, args json.RawMessage) (json.RawMessage, error)
}

// Store is the invocation store.
type Store interface {
	// Begun says a call's operation id names one already begun, whatever its state.
	Begun(ctx context.Context, c invocation.Call) (bool, error)
	Begin(ctx context.Context, c invocation.Call) (invocation.Invocation, bool, error)
	Get(ctx context.Context, key string) (invocation.Invocation, error)
	Waiting(ctx context.Context, c invocation.Call) ([]invocation.Invocation, error)
	Lost(ctx context.Context, in invocation.Invocation, tools []string, a invocation.Alike) ([]string, error)
	Join(ctx context.Context, c invocation.Call, in invocation.Invocation) error
	Transition(ctx context.Context, key string, from []invocation.State, to invocation.State, u invocation.Update) (bool, error)
	BindExecution(ctx context.Context, key string, binding json.RawMessage) (bool, error)
	KeepCheckoutBlock(ctx context.Context, key string, block json.RawMessage) error
	NextDescribe(ctx context.Context, key string) (int, error)
	RecordVerify(ctx context.Context, key string, evidence json.RawMessage) error
	MarkProbation(ctx context.Context, key string) error
	ClaimObject(ctx context.Context, tenant, kind, object, agent, key string, lease time.Duration) (invocation.ObjectClaim, error)
	RecoverStale(ctx context.Context, key string, staleBefore time.Time) (int64, error)
	PurgeResults(ctx context.Context, before time.Time) (int64, error)
	Pending(ctx context.Context, credentialID string, since time.Time, page *invocation.PendingPage, limit int) ([]invocation.Invocation, error)
}

// Gateway serves agents.
type Gateway struct {
	// Relays are the planques this KIFF runs beside (KIFF_PLANQUE_URLS): a
	// relay tool on <relay>/mcp/<tenant>/<grant> is that grant's, the only
	// tool a run waits on for a vendor's event.
	Relays []string
	// OwnWords reads what a planque lists now of its own browser's tools (own_words.go). Unset, a connection's stay as they were
	// when it was made.
	OwnWords  OwnWords
	wordsRead wordsRead
	// SignPins are the tenants whose relay refuses any pin that differs from
	// the signed one, so a pin can lower a call's class (KIFF_SIGN_PINS).
	// Every tenant's permits carry its tools' pins.
	SignPins map[string]bool
	// Purchases: a relay's pay is described first, so KIFF opens its
	// purchase's case from planque's signed checkout (KIFF_PURCHASES=on).
	Purchases bool
	// PurchaseTenants narrows Purchases to these accounts (a test phase on
	// one test account): any other account's pay goes as with purchases
	// off. Empty is every account.
	PurchaseTenants map[string]bool
	// PurchasePulls are when a submitted pay's answer is pulled from planque;
	// nil, DefaultPurchasePulls.
	PurchasePulls []time.Duration
	API           API
	Catalog       Catalog
	Store         Store
	Forward       Forwarder
	// Credentials is nil when no tool has a stored credential.
	Credentials Credentials
	// ControlTransport is the secret the gateway's client sends the control
	// server (ControlTransportHeader): kept here so a tool's answer or error
	// that echoes it is redacted like a stored credential.
	ControlTransport string
	// AppURL absolutizes Needs you links (https://app.kiff.dev).
	AppURL string
	// ForwardTimeout bounds one call to a tool.
	ForwardTimeout time.Duration
	// Lease is how long a call may stay deciding or forwarding before it
	// is taken as abandoned by a process that died. It must exceed the
	// longest a live handler takes (API calls plus ForwardTimeout).
	Lease time.Duration
	// Resource is the gateway's public MCP URL
	// (https://mcp.kiff.dev/mcp) and Issuer its authorization server
	// (https://api.kiff.dev), for OAuth discovery. Empty
	// Resource turns discovery off.
	Resource string
	Issuer   string
	// ResultRetention is how long a forwarded call keeps the tool's
	// result; zero is DefaultResultRetention.
	ResultRetention time.Duration
	Logger          *slog.Logger
	Now             func() time.Time
	// ChatClients may be offered a held call in the chat;
	// empty offers it to none.
	ChatClients ChatClients
	// Clients records which MCP clients each agent uses; nil skips it.
	Clients ClientRecorder
	// Operations pauses an operation whose verify read didn't match (connection profiles: the verify read); nil leaves a mismatch recorded but unpaused.
	Operations OperationPauser
	// Thune is the refund module's store (refund.go); nil sends a refund
	// with a case block as any other tool.
	Thune *thune.Store
	// Watch follows refunds whose money hasn't ended, on an account an
	// agent's governed call touches; nil doesn't.
	Watch    *thune.Watcher
	accounts accountCache
	prompts  prompts
	seen     seenCache
	units    unitCache
}

// DefaultLease is the in-flight lease when none is set.
const DefaultLease = 2 * time.Minute

func (g *Gateway) lease() time.Duration {
	if g.Lease > 0 {
		return g.Lease
	}
	return DefaultLease
}

// ResourceMetadataURL is where the gateway's protected resource
// metadata is served (RFC 9728 path insertion), or "".
func (g *Gateway) ResourceMetadataURL() string { return metadataURL(g.Resource) }

func metadataURL(resource string) string {
	u, err := url.Parse(resource)
	if resource == "" || err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/.well-known/oauth-protected-resource" + u.Path
}

// LinkResource is a connect link's URL: the gateway origin, /a/<id>/mcp.
func (g *Gateway) LinkResource(linkID string) string {
	u, err := url.Parse(g.Resource)
	if g.Resource == "" || err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/a/" + linkID + "/mcp"
}

// ValidLinkID matches apps/api's link ids: "cl_" and base64url.
func ValidLinkID(id string) bool {
	if !strings.HasPrefix(id, "cl_") || len(id) < 10 || len(id) > 64 {
		return false
	}
	for _, r := range id[3:] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// ResourceMetadata serves RFC 9728 metadata for the generic URL.
func (g *Gateway) ResourceMetadata(w http.ResponseWriter, r *http.Request) {
	g.resourceMetadata(w, g.Resource)
}

// LinkResourceMetadata serves it for a connect link's URL.
func (g *Gateway) LinkResourceMetadata(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ValidLinkID(id) {
		http.NotFound(w, r)
		return
	}
	g.resourceMetadata(w, g.LinkResource(id))
}

func (g *Gateway) resourceMetadata(w http.ResponseWriter, resource string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"resource":                 resource,
		"authorization_servers":    []string{g.Issuer},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         []string{"gateway"},
		"resource_name":            "KIFF gateway",
	})
}

// SweepStale resolves every abandoned in-flight call, so the record is
// truthful even if the agent never retries.
func (g *Gateway) SweepStale(ctx context.Context) (int64, error) {
	n, err := g.Store.RecoverStale(ctx, "", g.now().Add(-g.lease()))
	if err != nil {
		return n, err
	}
	// A refund call the sweep ended (or one a crash ended after its record
	// was written) is settled in thune too: its claim, its charge and its
	// watch follow the gateway's record.
	if g.Thune != nil {
		if _, err := (&thune.Gate{Store: g.Thune}).Recover(ctx, "", g.lease()); err != nil {
			return n, err
		}
	}
	return n, nil
}

// DefaultResultRetention is how long a forwarded call keeps the tool's
// own result, so a retry of it gets the same answer.
const DefaultResultRetention = 24 * time.Hour

// SweepResults drops the tool results kept past their retention.
func (g *Gateway) SweepResults(ctx context.Context) (int64, error) {
	keep := g.ResultRetention
	if keep <= 0 {
		keep = DefaultResultRetention
	}
	return g.Store.PurgeResults(ctx, g.now().Add(-keep))
}

func (g *Gateway) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// Server is the MCP endpoint for agents.
func (g *Gateway) Server(version string) *mcp.Server {
	return g.serverFor(version, g.Resource, false)
}

// LinkServer serves a connect link's URL, /a/<id>/mcp.
// It accepts only OAuth tokens issued for that URL.
func (g *Gateway) LinkServer(version, linkID string) *mcp.Server {
	return g.serverFor(version, g.LinkResource(linkID), true)
}

func (g *Gateway) serverFor(version, resource string, link bool) *mcp.Server {
	return &mcp.Server{
		ResourceMetadata: metadataURL(resource),
		Tasks:            true,
		Experimental:     map[string]any{TrialCapability: true, TrialSendsCapability: true, HoldCapability: true, NobodyWaitsCapability: true},
		Auth: func(r *http.Request) (mcp.Handler, error) {
			return g.authenticate(r, resource, link)
		},
		Name:    "kiff-gateway",
		Version: version,
		Instructions: "Tools reached through KIFF are checked against the Cards their owner issued. " +
			"A call may be held for the owner's approval; nothing runs until they answer. " +
			"Each tool's description says what your Card allows; " + CardTool + " shows what is left now. " +
			"Give each new action a new " + OperationArg + " and reuse it when retrying the same action. " +
			"When you start work, call " + PendingTool + " to pick up calls that wait on the owner or whose outcome is unknown.",
	}
}

// agent is one authenticated caller.
type agent struct {
	g            *Gateway
	key          string
	credentialID string
	me           kiffapi.Me
	// trial is the request's KIFF-Trial: whose Cards decide a trial's
	// writes, which are never sent (trial.go). Empty: not a trial.
	// trialRun is its KIFF-Trial-Run, the trial's run.
	trial, trialRun string
	// runGrant is the request's KIFF-Run-Grant (grant.go): who asked for
	// the run, as KIFF signed it. Empty: no person's run.
	runGrant string
	// agentRun is the request's KIFF-Run (grant.go): the run making the
	// call, for KIFF to sign into its permit. Empty: none.
	agentRun string
	// hold: the request carries HoldHeader, with any value.
	hold bool
	// nobodyWaits: the request carries NobodyWaitsHeader, with any value.
	nobodyWaits bool
	// trialDraft is set once KIFF said the KIFF-Trial draft is being tried
	// (kiff/tafs#173): its calls are sent, decided on its trial Cards.
	trialDraft string
	// waits: the agent is a new taf its person hasn't started: nothing it
	// calls is sent.
	waits bool
	// related is the related object the call's amount lookup named (a
	// dispute's charge), for ClaimRelated; "" for none.
	related string
}

// authenticate checks the bearer for the URL it was called on. An OAuth
// token is accepted only at the URL it was issued for; a link URL
// accepts nothing else, so it always means the agent it names.
func (g *Gateway) authenticate(r *http.Request, resource string, link bool) (mcp.Handler, error) {
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(key) == "" {
		return nil, errors.New("no key")
	}
	key = strings.TrimSpace(key)
	me, err := g.API.Me(r.Context(), key)
	if errors.Is(err, kiffapi.ErrUnavailable) {
		return nil, errors.Join(mcp.ErrUnavailable, err)
	}
	if errors.Is(err, kiffapi.ErrForbidden) {
		return nil, errors.Join(mcp.ErrForbidden, err)
	}
	if err != nil {
		return nil, err
	}
	// Only a key bound to one agent can act through the gateway: every
	// decision names the agent, and each can be revoked alone.
	if me.AgentID == "" || me.TenantID == "" {
		return nil, errors.New("key is not bound to an agent")
	}
	// Setup's role acts only for Setup's agent, whatever KIFF's answer carries: a taf's key with it (a taf with no
	// app, minted before 2 Dec) never reaches the control server's tools or another agent's Card.
	me.Roles = rolesFor(me.AgentID, me.Roles)
	oauth := strings.HasPrefix(key, OAuthTokenPrefix)
	if oauth && me.CredentialID == "" {
		return nil, errors.New("KIFF did not name the key behind this token")
	}
	switch {
	case link && !oauth:
		return nil, errors.New("a connect link URL accepts only a token issued through it")
	case oauth && resource != "" && me.Resource != resource:
		return nil, errors.New("this token was issued for another KIFF gateway URL")
	}
	a := &agent{g: g, key: key, credentialID: credentialID(key, me), me: me,
		trial: strings.TrimSpace(r.Header.Get(TrialHeader)), trialRun: strings.TrimSpace(r.Header.Get(TrialRunHeader)),
		runGrant: strings.TrimSpace(r.Header.Get(RunGrantHeader)), agentRun: strings.TrimSpace(r.Header.Get(AgentRunHeader)),
		hold: len(r.Header.Values(HoldHeader)) > 0, nobodyWaits: len(r.Header.Values(NobodyWaitsHeader)) > 0}
	if me.WaitsForStart {
		// Every call of it is a trial's, whatever the request says: KIFF
		// decides each and nothing is sent. KIFF's API refuses to let one
		// through too (its startRefusal). Its Cards in force decide, unless the
		// request names a draft.
		a.waits = true
		a.trial, a.trialRun = cmp.Or(a.trial, "live"), cmp.Or(a.trialRun, a.agentRun, "waits-for-start")
	}
	return a, nil
}

// OAuthTokenPrefix marks an OAuth access token.
const OAuthTokenPrefix = "kiff_oat_"

// credentialID is what retries are keyed on (invocation keys). A gateway
// key is its own stable credential, keyed by its hash as before. An
// OAuth access token rotates every hour, so it is keyed by the key behind
// it: a retry after a refresh is still the same caller, and is never
// forwarded twice.
func credentialID(bearer string, me kiffapi.Me) string {
	if strings.HasPrefix(bearer, OAuthTokenPrefix) && me.CredentialID != "" {
		sum := sha256.Sum256([]byte("key:" + me.CredentialID))
		return hex.EncodeToString(sum[:16])
	}
	sum := sha256.Sum256([]byte(bearer))
	return hex.EncodeToString(sum[:16])
}

// operationSchema is added to every tool's input schema.
var operationSchema = map[string]any{
	"type": "string",
	"description": "Optional. A new id for each new action; the same id when retrying the same action. " +
		"Without it, an identical call within 10 minutes is treated as a retry of the first.",
}

// MaxAboutLength and MaxReasonLength are the most characters of AboutArg
// and ReasonArg the owner is shown; apps/api cuts what's longer.
const (
	MaxAboutLength  = 120
	MaxReasonLength = 280
)

// aboutSchema and reasonSchema are added to every tool that changes
// something.
var aboutSchema = map[string]any{
	"type":      "string",
	"maxLength": MaxAboutLength,
	"description": "Optional. What this action is about, as the owner knows it: the order, invoice or ticket number, " +
		"such as \"Order 1042\". Shown to the owner if the call is held. Never a person's name, email or phone.",
}

var reasonSchema = map[string]any{
	"type":      "string",
	"maxLength": MaxReasonLength,
	"description": "Optional. Why, in a few words, such as \"arrived broken, photo attached\". Shown to the owner " +
		"if the call is held, as your words. Never a person's name or contact details.",
}

func (a *agent) ListTools(ctx context.Context) ([]mcp.Tool, error) {
	a.seeClient(ctx)
	tools, err := a.g.tools(ctx, a.me.TenantID)
	if err != nil {
		return nil, err
	}
	// What the agent's Card allows goes on each tool, so the agent knows
	// its limits before it calls. Without the Card the tools are
	// listed as they are: every call is still decided when it is made.
	// In a trial, the Cards its calls are decided on (kiff/tafs#107).
	card, cardErr := a.g.API.AgentCard(ctx, a.key, a.trial)
	// An agent is shown only the account's tools a Card of its own covers,
	// and a taf the ones that keep its own list, which need no Card.
	// A taf isn't shown another taf's tools on the same account, or a tool
	// of its own connection no Card covers: a call to one is refused, and a
	// refused read stops the taf's writes for the session (a version's trial
	// refunded nothing after reading through another taf's tool). A key
	// without the gateway role (an agent that holds no tools of its own,
	// such as kiff/agents' setup agent) sees the reads the owner approved
	// for it (kiff/tafs#138) and, as Coach, the account's own app's tools
	// (kiff/tafs#206); without its Cards, only KIFF's own. A taf whose Card
	// KIFF couldn't be asked for (no answer, or a 5xx) sees the account's
	// tools as before, each call still decided when it is made; a Card KIFF
	// refused to show (a 4xx: a revoked or unknown key) leaves only KIFF's own.
	fallback := cardErr != nil && errors.Is(cardErr, kiffapi.ErrUnavailable) && slices.Contains(a.me.Roles, Role)
	if fallback && a.g.Logger != nil {
		a.g.Logger.WarnContext(ctx, "gateway: a taf's tools listed without its Card",
			slog.String("agent", a.me.AgentID), slog.String("trial", a.trial), slog.String("err", cardErr.Error()))
	}
	if !fallback {
		var covered []Tool
		if cardErr == nil {
			for _, t := range tools {
				if card.OwnList && t.ownList() || slices.ContainsFunc(card.Cards, func(c kiffapi.Card) bool { return covers(c, t.Name) }) {
					covered = append(covered, t)
				}
			}
		}
		tools = covered
	}
	tools = a.g.withOwnWords(ctx, a.me.TenantID, tools, ownWordsEvery)
	out := make([]mcp.Tool, 0, len(tools)+1)
	for _, t := range tools {
		if ReservedToolName(t.Name) {
			continue // connected before the name was reserved; kiff_card answers it
		}
		desc := t.Description
		if note := t.fixedNote(); note != "" {
			desc = strings.TrimSpace(desc + "\n\n" + note)
		}
		if cardErr == nil && !(card.OwnList && t.ownList()) {
			desc = withCardLine(desc, card, t)
		}
		var schema map[string]any
		if err := json.Unmarshal(t.InputSchema, &schema); err != nil || schema == nil {
			schema = map[string]any{"type": "object"}
		}
		props, _ := schema["properties"].(map[string]any)
		if props == nil {
			props = map[string]any{}
		}
		props[OperationArg] = operationSchema
		if !t.ReadOnly {
			props[AboutArg], props[ReasonArg] = aboutSchema, reasonSchema
		}
		if t.Case != nil && !t.ReadOnly {
			props[RequestArg] = requestSchema
		}
		if t.IdempotencyArg != "" {
			// KIFF sets it from the invocation; the agent never does.
			dropArg(schema, props, t.IdempotencyArg)
		}
		if fixed, err := t.fixedArgs(); err == nil {
			// KIFF sends these; a call that sets one is refused.
			for k := range fixed {
				dropArg(schema, props, k)
			}
		}
		schema["properties"] = props
		b, _ := json.Marshal(schema)
		title := t.Title
		if title == "" {
			title = ToolTitle(t.Name)
		}
		out = append(out, mcp.Tool{Name: t.Name, Title: title, Description: desc, InputSchema: b,
			Execution: &mcp.ToolExecution{TaskSupport: "optional"},
			// From the owner's read-only flag. Any other tool can change
			// things, so it is marked destructive and Claude always asks.
			Annotations: &mcp.ToolAnnotations{Title: title, ReadOnlyHint: t.ReadOnly, DestructiveHint: !t.ReadOnly},
			Meta:        toolMeta(t, a.g.Relays)})
	}
	return append(out, cardToolListing(slices.Contains(a.me.Roles, SetupReaderRole)), pendingToolListing()), nil
}

// MetaVendorTool is the _meta key a listed tool's vendor name goes under:
// the tool's own name at its vendor, as KIFF's record of the approved
// connection keeps it (Tool.VendorTool). It comes from that record alone, never
// from the tool server's tools/list, description or annotations, so a server
// can't name a write after a read. Absent when the record has none, and for
// any tool whose URL isn't on a vendor relay's host (Relays), whatever a row
// stored before only a relay's tool kept one: off a relay the name KIFF calls
// and a vendor name are two free-text values, so the listing never vouches
// for one.
const MetaVendorTool = "dev.kiff/vendor_tool"

// MetaClass is the _meta key a listed tool's class goes under: the worst
// class any call of it can take (Tool.WorstClass), from KIFF's own rules and
// record, never the tool server's words. A runtime that keeps a run's calls
// to someone outside until the run ends (HoldHeader) reads it, so what it
// keeps is decided by what the call does, never by a list of tool names.
const MetaClass = "dev.kiff/class"

// HoldCapability says this gateway honours HoldHeader. A runtime must not
// send a call it would hold through a gateway without it, which would send
// the call as if nothing had asked.
const HoldCapability = "dev.kiff/hold"

// MetaNoSignIn is true in the _meta of a listed tool on a server that asks no sign-in (Tool.NoSignIn): the runtime marks where each
// argument of its calls came from (contract.ArgMark), since a call that comes without asks its owner (sendsUnmarked).
const MetaNoSignIn = "dev.kiff/no_sign_in"

// toolMeta is a listed tool's _meta: its class, and its vendor name when
// the listing vouches for one (vendorToolMeta).
func toolMeta(t Tool, relays []string) map[string]any {
	m := vendorToolMeta(t, relays)
	if m == nil {
		m = map[string]any{}
	}
	m[MetaClass] = string(t.WorstClass())
	if d := t.does(); d != nil {
		m[MetaDoes] = d
	}
	if t.NoSignIn {
		m[MetaNoSignIn] = true
	}
	return m
}

func vendorToolMeta(t Tool, relays []string) map[string]any {
	if t.VendorTool == "" || !onRelayHost(t.UpstreamURL, relays) && t.onTestGrant() == "" {
		return nil
	}
	return map[string]any{MetaVendorTool: t.VendorTool}
}

// onRelayHost says whether a tool's URL is on one of the vendor relays' hosts.
func onRelayHost(raw string, relays []string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	for _, r := range relays {
		ru, err := url.Parse(r)
		if err == nil && ru.Host != "" && strings.EqualFold(ru.Host, u.Host) {
			return true
		}
	}
	return false
}

// ToolTitle is the fallback name people see for a tool whose vendor gives
// none: its name with spaces for underscores, capitalized ("issue_refund" is
// "Issue refund"). The vendor's own title comes first (connection.create).
func ToolTitle(name string) string {
	s := strings.Join(strings.Fields(strings.ReplaceAll(name, "_", " ")), " ")
	if s == "" {
		return name
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (a *agent) tool(ctx context.Context, name string) (Tool, error) {
	tools, err := a.g.tools(ctx, a.me.TenantID)
	if err != nil {
		return Tool{}, err
	}
	for _, t := range tools {
		if t.Name == name {
			return t, nil
		}
	}
	return Tool{}, mcp.UnknownTool(name)
}

// ArgsDepthMax is how deep a call's arguments may nest: the arguments object
// is level 1. A held call's arguments go to every app that shows it, and a
// desktop JSON reader stops at 64 levels (Windows) or 128 (Linux), failing
// the whole Needs-you list, so a deeper call is refused before it's held.
const ArgsDepthMax = 32

// argsDepthOver says whether raw nests deeper than ArgsDepthMax, reading only
// its delimiters and stopping at the first level past it.
func argsDepthOver(raw json.RawMessage) bool {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return false // the decode below says what's wrong with it
		}
		switch tok {
		case json.Delim('{'), json.Delim('['):
			if depth++; depth > ArgsDepthMax {
				return true
			}
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
	}
}

// splitArgs takes kiff_operation_id, kiff_about and kiff_reason out of the
// tool's arguments.
func splitArgs(raw json.RawMessage) (map[string]any, string, TafWords, error) {
	args := map[string]any{}
	if len(raw) > 0 && string(raw) != "null" {
		if argsDepthOver(raw) {
			return nil, "", TafWords{}, fmt.Errorf("arguments nest deeper than %d levels: send them flatter", ArgsDepthMax)
		}
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.UseNumber()
		if err := dec.Decode(&args); err != nil {
			return nil, "", TafWords{}, errors.New("arguments must be a JSON object")
		}
	}
	var texts [3]string
	for i, name := range []string{OperationArg, AboutArg, ReasonArg} {
		v, ok := args[name]
		if !ok {
			continue
		}
		delete(args, name)
		s, ok := v.(string)
		if !ok && name == OperationArg {
			return nil, "", TafWords{}, errors.New(name + " must be a string")
		}
		// The taf's words only show to the owner: one that isn't text is
		// dropped, and the call goes on.
		texts[i] = strings.TrimSpace(s)
	}
	return args, texts[0], TafWords{About: texts[1], Reason: texts[2]}, nil
}

type tafWordsKey struct{}

// caseReadKey marks a context as a refund case's own read (caseReader.read).
type caseReadKey struct{}

// caseNote is what a refund's case reads learned of their decisions: Unasked
// once KIFF allowed one that a Card would have held for its owner
// (ReasonCaseReadUnasked), so the refund tells its agent none of the
// charge's facts (caseRefusal).
type caseNote struct{ Unasked bool }

type caseNoteKey struct{}

// withCaseNote gives the refund decided under ctx a note its case reads
// write to (refundFirst).
func withCaseNote(ctx context.Context) (context.Context, *caseNote) {
	n := &caseNote{}
	return context.WithValue(ctx, caseNoteKey{}, n), n
}

func caseNoteFrom(ctx context.Context) *caseNote {
	n, _ := ctx.Value(caseNoteKey{}).(*caseNote)
	return n
}

// withCaseRead marks ctx as a refund case's own read, whose answer stays in
// the gateway: only caseReader.read marks one.
func withCaseRead(ctx context.Context) context.Context {
	return context.WithValue(ctx, caseReadKey{}, true)
}

func isCaseRead(ctx context.Context) bool {
	v, _ := ctx.Value(caseReadKey{}).(bool)
	return v
}

// withTafWords has the proposals made under ctx carry w.
func withTafWords(ctx context.Context, w TafWords) context.Context {
	return context.WithValue(ctx, tafWordsKey{}, w)
}

func tafWordsFrom(ctx context.Context) TafWords {
	w, _ := ctx.Value(tafWordsKey{}).(TafWords)
	return w
}

func invalid(msg string) error { return &mcp.RPCError{Code: -32602, Message: msg} }

func (a *agent) CallTool(ctx context.Context, name string, raw json.RawMessage) (json.RawMessage, error) {
	// Every spelling ListTools and connection creation reserve: a tool
	// connected under one before the reservation is never reached.
	if ReservedToolName(name) {
		a.seeClient(ctx)
		if strings.EqualFold(name, PendingTool) {
			return a.pendingResult(ctx, raw)
		}
		return a.cardResult(ctx, raw)
	}
	out, key, err := a.callTool(ctx, name, raw)
	if err != nil {
		return nil, err
	}
	a.answerAsTask(ctx, key)
	return out, nil
}

// params are the proposal parameters a Card limits: the tool's amount and
// the resource the call is on.
func (t Tool) params(args map[string]any) (map[string]any, error) {
	params := map[string]any{}
	if t.AmountLookup != nil {
		// Read from the resource, never taken from the agent: a call that
		// carries it is refused, so the agent can't choose what its Card counts.
		if _, ok := lookupPath(args, t.amountPath()); ok {
			return nil, invalid(t.amountPath() + " is read by KIFF from the call's " + t.ResourceArg + "; leave it out")
		}
	} else if t.AmountArg != "" {
		// Required wherever it sits: a missing amount is never zero (for a
		// Stripe refund it would mean the whole charge).
		path := t.amountPath()
		v, ok := lookupPath(args, path)
		if t.AmountFormat == FormatDecimal {
			// Converted exactly at the tool's scale, never rounded.
			s, isText := v.(string)
			if !ok || !isText {
				return nil, invalid(path + " is required, as a decimal number written as text, such as \"80.00\"")
			}
			i, err := MinorUnits(s, t.AmountScale)
			if err != nil {
				return nil, invalid(path + " " + err.Error())
			}
			params[t.AmountArg] = i
		} else {
			n, isNum := v.(json.Number)
			if !ok || !isNum {
				return nil, invalid(path + " is required and must be a whole number")
			}
			i, err := n.Int64()
			if err != nil {
				return nil, invalid(path + " must be a whole number")
			}
			params[t.AmountArg] = i
		}
	}
	// The resource goes in before KIFF's own parameters, so no argument name
	// a connection chose can stand in for one of them (ReservedArg).
	params, err := t.resourceParam(args, params)
	if err != nil {
		return nil, err
	}
	if ReservedArg(t.AmountArg) || ReservedArg(t.ResourceArg) {
		// A tool stored before names were refused: KIFF's own parameters
		// always win, and its argument's value never reaches the decision.
		delete(params, t.AmountArg)
		delete(params, t.ResourceArg)
	} else if t.AmountArg != "" {
		params[AmountArgParam] = t.AmountArg
	}
	// A sealed fill asks whatever the tool's own code would say: it is
	// allowed only once, with the phone's release.
	if namesSealed(args) {
		params[OwnerAskParam] = OwnerAskSealedFill
	} else if code := t.ownerAskOn(args); code != "" {
		params[OwnerAskParam] = code
	} else if t.handsOutOnCall(args) || t.carriesARecord(t.marks) || t.sendsUnmarked(args) {
		// A read that asks for a bearer link (a select naming OneDrive's
		// downloadUrl) hands it out: asked every call, as a tool that always
		// hands one out is (ownerAsk). So is a browser call carrying a value
		// from the person's records to a site (carriesARecord).
		params[OwnerAskParam] = OwnerAskEachCall
	}
	if why := t.eachCallWhy(args, params); why != "" {
		params[EachCallWhyParam] = why
	}
	// The call's class (K4): KIFF's own, from the tool, never the agent's.
	// apps/api decides on it only for an account K4 is on for.
	class, classArgs, by := t.callClassMarkedBy(args, t.marks)
	params[ClassParam] = string(class)
	if t.loweredByWords(args, class) {
		params[ClassWordsParam] = true
	}
	if _, said := classArgs[contract.ClassArgStep]; said { // only what the gateway read of the page says it
		classArgs = maps.Clone(classArgs)
		delete(classArgs, contract.ClassArgStep)
	}
	if step := t.pageStep(args); step != "" {
		classArgs = map[string]string{contract.ClassArgStep: step}
		if step == contract.StepSearch { // the words are its person's own by the runtime's mark, so KIFF checks the run
			params[ClassWordsParam] = true
		}
	}
	if len(classArgs) > 0 {
		params[ClassArgsParam] = classArgs
	}
	if by != "" {
		params[ClassByParam] = by
	}
	if t.classReviewed(class) {
		params[ClassReviewedParam] = true
	}
	if len(t.ClassWas) > 0 && class != ClassRead && class != ClassWrite { // only a call that a Card has to open is read by what was known when it was signed
		params[contract.ParamClassWas] = t.ClassWas
	}
	if since := t.plainSince(time.Now()); !since.IsZero() && t.onlySends(args) {
		params[contract.ParamPlainSince] = since.UTC().Format(time.RFC3339Nano)
	}
	params[ClassFloorParam] = string(t.ClassFloor(class, by))
	if of := t.callSaidOf(class, by, args); of != "" {
		params[SaidOfParam] = of
		if by == "" {
			params[ClassByParam] = ClassByName
		}
	}
	// A call classed a write or a read here is one a review says reaches no one
	// (a contact saved, a draft made): any other write that may is irreversible
	// (unproved). A person's kind never reaches the gateway, so it can't take
	// the mark off, and KIFF decides on the mark whatever the class
	// (mandate.reachBound).
	// A tool the person may say only reads isn't marked, and nothing else its vendor calls a look is let off.
	if class == ClassIrreversible && !t.PersonMaySayRead(class, by) && t.reachesUnbound() && !t.boundByRecord(args) && !t.goesToSigned(args) {
		params[ReachesUnboundParam] = true
		if by := t.addressResource(args); by != "" {
			params[ReachesByParam] = by
		}
	}
	if t.goesToSigned(args) {
		params[contract.ParamReachesOnly] = slices.Clone(t.SignedOnly)
	}
	if typed, at, byWords, ok := t.toBuy(args); ok {
		if saysNumbers(args[actSteps]) {
			params[contract.ParamToBuySays] = append([]string{}, typed...)
		} else {
			params[contract.ParamToBuy] = append([]string{}, typed...)
		}
		if at != "" {
			params[contract.ParamToBuyAt] = at
		}
		if byWords {
			params[ClassWordsParam] = true
		}
	}
	t.sayFigure(args, params)
	if to, from, ok := t.formSentTo(args); ok {
		params[contract.ParamFormTo], params[contract.ParamFormFrom] = to, from
	}
	if t.caseRead {
		params[CaseReadParam] = true
	}
	if t.ownList() {
		params[OwnListParam] = true
	}
	return params, nil
}

// ReservedArg says whether an argument name is KIFF's own (kiff_class,
// kiff_owner_ask…): a connection may never name its amount, resource or
// idempotency argument so, or the agent's value would stand in for KIFF's.
func ReservedArg(name string) bool { return contract.ReservedArg(name) }

// resourceParam adds the resource the call is on to params.
func (t Tool) resourceParam(args map[string]any, params map[string]any) (map[string]any, error) {
	if t.ResourceArg != "" {
		path := t.resourcePath()
		v, _ := lookupPath(args, path)
		s, ok := v.(string)
		if !ok || s == "" || len(s) > MaxResourceLength {
			return nil, invalid(path + " is required and must be text of up to " + strconv.Itoa(MaxResourceLength) + " characters")
		}
		params[t.ResourceArg] = s
	}
	return params, nil
}

// MaxResourceLength is the longest resource value a Card scope can list.
const MaxResourceLength = 256

// callTool decides and, if allowed, forwards one call. key is the
// invocation it ran as ("" when none was recorded).
func (a *agent) callTool(ctx context.Context, name string, raw json.RawMessage) (out json.RawMessage, key string, err error) {
	a.seeClient(ctx)
	t, err := a.tool(ctx, name)
	if err != nil {
		return nil, "", err
	}
	t.caseRead = isCaseRead(ctx)
	t.marks = a.provenance(ctx)
	args, op, words, err := splitArgs(raw)
	if err == nil && t.Paused != "" && !t.ReadOnly {
		// Its verify read didn't check out: nothing is sent through it until
		// the owner resumes it (verify.go). Nothing is recorded or drawn.
		return kiffResult("Not sent: "+name+" is paused: "+t.Paused+". The owner resumes it in KIFF.", Call{State: string(invocation.StateRefused), OperationID: op, Sent: "no",
			Reasons: []string{ReasonOperationPaused}, Retry: "none"}), "", nil
	}
	if err != nil {
		return nil, "", invalid(err.Error())
	}
	// A pay's purchase is KIFF's alone: the gateway builds it from the case
	// KIFF leased (purchase_exec.go). One in a taf's own arguments is refused,
	// never dropped, and nothing is decided, held or sent.
	// A connection named like the browser's pay that KIFF can't read as one
	// is never decided as a plain call: refused before anything is decided,
	// held or sent.
	if contract.LooksBrowsePay(t.UpstreamTool) {
		return kiffResult("Not sent: this connection is named like a browser's pay, but KIFF can't read it as one, so nothing was decided or paid.",
			Call{State: string(invocation.StateRefused), OperationID: op, Sent: "no", Reasons: []string{ReasonPayNameUnread}, Retry: "none"}), "", nil
	}
	if isPay(t) {
		if _, ok := args[PurchaseArg]; ok {
			return nil, "", invalid(PurchaseArg + " is set by KIFF, never by the caller: send the pay without it")
		}
		// A pay is a purchase case or nothing. With purchases on, one whose
		// connection takes no permit (sealed) can't be described by planque,
		// open a case or carry KIFF's permits, so it's refused before
		// anything is decided, held or sent.
		if a.purchases() && !t.needsPermit() {
			return kiffResult("Not sent: a pay goes through planque's relay, where KIFF opens its purchase from planque's signed checkout. This connection can't, so nothing was decided or paid.",
				Call{State: string(invocation.StateRefused), OperationID: op, Sent: "no", Reasons: []string{ReasonPayNotRelayed}, Retry: "none"}), "", nil
		}
		// With purchases off for this account, a pay opens no case and is
		// never described, so KIFF can't read its amount, and planque pays
		// only a pay KIFF described (its browsePay checks that first). Held,
		// it would ask the owner to approve an amount nobody read, for a pay
		// that can't be made; so it's refused before anything is decided,
		// held or sent.
		if !a.purchases() {
			return kiffResult("Not sent: purchases aren't on for this account, so KIFF opens no purchase for this pay and can't read its amount. Nothing was decided, held or paid.",
				Call{State: string(invocation.StateRefused), OperationID: op, Sent: "no", Reasons: []string{ReasonPurchasesOff}, Retry: "none"}), "", nil
		}
	}
	// A call that doesn't fit its tool's schema is refused before anything is
	// decided, held or stored (schema_check.go).
	if schemaChecked(t, a.g.Relays, a.me.TenantID) {
		var why misfit
		if t, why = a.g.misfitNow(ctx, a.me.TenantID, t, args); why != (misfit{}) && (a.nobodyWaits || !a.begun(ctx, name, op)) {
			if a.g.Logger != nil {
				a.g.Logger.InfoContext(ctx, "gateway: a call that doesn't fit its tool's schema was refused",
					slog.String("event", "gateway_schema_refused"), slog.String("tool", t.Name), slog.String("why", why.logs))
			}
			return nil, "", invalid(why.says)
		}
	}
	if args, err = t.withFixed(args); err != nil {
		return nil, "", err
	}
	params, err := t.params(args)
	if err != nil {
		return nil, "", err
	}
	if name := t.missingCurrency(asJSON(args)); name != "" {
		return nil, "", invalid(name + " is required: say the currency this amount is in")
	}
	if a.nobodyWaits {
		if !t.looksAfresh(params) {
			return notLooked(), "", nil
		}
		op = nobodyWaitsOperation()
	}
	// A tool that reads its amount does so before anything else, trials and
	// retries included: no path decides it without the amount (amount.go).
	if why := a.withLookedUpAmount(ctx, t, params, asJSON(args)); why != "" {
		if a.trial != "" && a.trialDraft == "" {
			// A trial's call is never recorded (see below).
			return kiffResult(amountUnverified(why), Call{State: string(invocation.StateRefused), OperationID: op, Sent: "no",
				Reasons: []string{ReasonAmountUnverified}, Retry: "none"}), "", nil
		}
		return a.amountRefused(ctx, t, name, op, args, params, why)
	}
	a.withRecipient(ctx, t, params, asJSON(args))
	if a.trial != "" && a.trialDraft == "" {
		sends, err := a.trialSends(ctx)
		if err != nil {
			// Fail closed: neither sent nor shown as a decision it isn't.
			return kiffResult(fmt.Sprintf("KIFF could not say whether this version is being tried, so the call was not sent. "+
				"Retry the same call in about %d seconds.", retryKIFFDown),
				Call{State: string(invocation.StateFailed), OperationID: op, Sent: "no",
					Reasons: []string{ReasonDecideUnavailable}, Retry: "same_call", RetryAfterS: retryKIFFDown}), "", nil
		}
		if !sends {
			// A trial's call is decided and never sent: no invocation, no
			// proposal, nothing forwarded. But for a read KIFF is sure of, which
			// goes on below as any call, once the Cards allow it (practice.go).
			out, read := a.trialResult(ctx, t, params)
			if !read {
				return out, "", nil
			}
			t.practice = t.howLookIsKnown()
		} else {
			a.trialDraft = a.trial
		}
	}
	argsJSON, _ := json.Marshal(args)

	c := invocation.Call{
		TenantID: a.me.TenantID, CredentialID: a.credentialID, AgentID: a.me.AgentID,
		Tool: name, OperationID: op, Arguments: argsJSON, Afresh: t.looksAfresh(params), ProfileRevision: t.ProfileRevision,
		Measure: measureOf(t), KiffClass: classSent(params), Alike: t.alike(classSent(params), argsJSON),
	}
	var joined json.RawMessage
	if !a.nobodyWaits {
		joined, key, err = a.joinWaiting(ctx, t, c, params)
	}
	if joined != nil || err != nil {
		return withResource(joined, t), key, err
	}
	in, created, err := a.g.Store.Begin(ctx, c)
	if errors.Is(err, invocation.ErrOperationReused) {
		return a.operationReused(ctx, name, op), "", nil
	}
	if err != nil {
		return nil, "", err
	}
	// The work below must finish even if the agent disconnects: a
	// decision or a forward without its record is the failure to avoid.
	// The taf's words go with this call's proposal, a retry's included.
	work := withTafWords(context.WithoutCancel(ctx), words)
	// Which rule of KIFF's made this call irreversible, where one did: by a code, and never what it carries.
	if by, _ := params[ClassByParam].(string); by != "" && created && a.g.Logger != nil {
		a.g.Logger.InfoContext(ctx, "gateway: a rule raised a call", slog.String("event", "gateway_call_raised"), slog.String("invocation", in.Key),
			slog.String("tool", name), slog.String("by", by))
	}
	if !created {
		out, err = a.retry(work, t, in, params)
	} else {
		out, err = a.first(work, t, in, params)
	}
	if err == nil {
		out = a.withRelated(work, t, out)
	}
	return withTrialDraft(withResource(out, t), a.trialDraft), in.Key, err
}

// operationReused refuses an operation id already used for this tool with
// other arguments. It says so in the log, by the tool and the operation alone: a call that a person approved, sent again in other
// words under its own id, ends here and never leaves, and nothing else would show it.
func (a *agent) operationReused(ctx context.Context, tool, op string) json.RawMessage {
	if a.g.Logger != nil {
		a.g.Logger.WarnContext(ctx, "gateway: an operation id came again with other arguments",
			slog.String("event", "gateway_operation_reused"), slog.String("tool", tool), slog.String("operation_id", op))
	}
	return kiffResult("Refused: "+OperationArg+" "+op+" was already used for this tool with different arguments. "+
		"Use a new "+OperationArg+" for a new action.",
		Call{State: string(invocation.StateRefused), OperationID: op, Sent: "no",
			Reasons: []string{ReasonOperationIDReused}, Retry: "new_call"})
}

func (a *agent) proposal(ctx context.Context, t Tool, in invocation.Invocation, params map[string]any, body json.RawMessage) kiffapi.Proposal {
	words := tafWordsFrom(ctx)
	p := kiffapi.Proposal{ID: in.Key, Domain: Domain, EntityID: in.Key, EntityType: "ToolCall",
		ActionName: t.Name, ActorID: a.me.AgentID, Parameters: a.withHold(params), TrialDraft: a.trialDraft, Practice: t.practice, NobodyWaits: a.nobodyWaits, RunGrant: a.runGrant, AgentRun: a.agentRun,
		TafAbout: words.About, TafReason: words.Reason, BrowserBlock: browserBlockFrom(ctx)}
	if t.needsPermit() {
		p.Permit = &kiffapi.PermitRequest{Audience: t.Audience, Tool: t.UpstreamTool, Arguments: body}
		p.Permit.Pins = t.VendorPins
		// A pay described by a v2 checkout block carries its amount in its
		// permit, signed with it (pay_describe.go): the relay pays only that.
		// From the block kept on the call, so each retry asks with the same.
		if a.describesPay(t) {
			p.Permit.Pins = append(append([]VendorPin(nil), p.Permit.Pins...), checkoutPins(in.CheckoutBlock)...)
		}
	}
	return p
}

func (a *agent) first(ctx context.Context, t Tool, in invocation.Invocation, params map[string]any) (json.RawMessage, error) {
	from := []invocation.State{invocation.StateDeciding}
	if err := a.g.API.RequestToolCall(ctx, a.key, Domain, in.Key, a.me.AgentID, in.CreatedAt); err != nil {
		// Fail closed: KIFF may or may not have recorded the call, and
		// nothing is sent without a decision.
		return a.finish(ctx, in.Key, from, invocation.StateFailed, invocation.Update{
			Message: "KIFF could not record this call, so it was not sent to the tool. Retry with a new " + OperationArg + ".",
			Reasons: []string{ReasonNotRecorded},
		}, err)
	}
	if out, ended, err := a.withCurrency(ctx, t, in, params, from); ended || err != nil {
		return out, err
	}
	// An invoice's finalise or send asks its owner with what KIFF read of the
	// invoice, and a send goes only to the client's address on file
	// (invoice_ask.go).
	if out, refused, err := a.withInvoiceAsk(ctx, t, in, params, from); refused || err != nil {
		return out, err
	}
	// Another agent acting on the same object for the same kind of action:
	// nothing is decided, drawn or sent (claim.go).
	if out, held, err := a.claimObject(ctx, t, in, params, from); held || err != nil {
		return out, err
	}
	if a.governsRefund(t) {
		return a.refundFirst(ctx, t, in, params, from)
	}
	// A sealed fill is described before it's decided: the hold carries the
	// page its owner is shown (sealed_describe.go).
	if describesSealed(t, params) {
		block, why := a.describeSealed(ctx, t, in)
		if why != "" {
			return a.sealedNotDescribed(ctx, in, from, why)
		}
		ctx = withBrowserBlock(ctx, block)
	}
	// A pay is described before it's decided: its case is built from
	// planque's read of the checkout (pay_describe.go).
	if a.describesPay(t) {
		block, why, _ := a.describePay(ctx, t, in, 1)
		if why != "" {
			return a.payNotDescribed(ctx, in, from, why)
		}
		// Kept on the call: a retry sends the same block, and its amount in
		// the permit, until it expires (retry).
		if err := a.g.Store.KeepCheckoutBlock(ctx, in.Key, block); err != nil {
			return a.payNotDescribed(ctx, in, from, "KIFF couldn't keep the checkout's read for this pay")
		}
		in.CheckoutBlock = block
		ctx = withBrowserBlock(ctx, block)
	}
	return a.decided(ctx, t, in, params, from)
}

// decided asks apps/api and acts on the answer. Asking again for the
// same proposal never draws twice.
func (a *agent) decided(ctx context.Context, t Tool, in invocation.Invocation, params map[string]any, from []invocation.State) (json.RawMessage, error) {
	body := forwardArgs(t, in)
	params, err := a.withLostBefore(ctx, t, in, params)
	if err != nil {
		return a.lostUnread(ctx, in, from, err)
	}
	p := a.proposal(ctx, t, in, params, body)
	p.ConnectionFirst = a.asksConnectionFirst(t, in)
	d, err := a.g.API.Decide(ctx, a.key, p)
	if p.ConnectionFirst && err == nil && d.Outcome == contract.OutcomeConnectionFirst {
		if code, words := a.connectionTurnsBack(ctx, t, body); code != "" {
			return a.turnedBackUnasked(ctx, t, in, p, from, code, words)
		}
		p.ConnectionFirst = false
		d, err = a.g.API.Decide(ctx, a.key, p) // from the start, by the Cards as they are now
	}
	if err == nil && t.caseRead && slices.Contains(d.Reasons, ReasonCaseReadUnasked) {
		if n := caseNoteFrom(ctx); n != nil {
			n.Unasked = true
		}
	}
	if err != nil {
		if in.State == invocation.StateHeld {
			c := callOf(in)
			c.Reasons, c.RetryAfterS = []string{ReasonDecideUnavailable}, retryKIFFDown
			return kiffResult(fmt.Sprintf("KIFF could not be asked for the owner's answer just now. Nothing was sent. "+
				"Retry the same call in about %d seconds.", retryKIFFDown), c), nil
		}
		return a.finish(ctx, in.Key, from, invocation.StateFailed, invocation.Update{
			Message: "KIFF could not be asked for a decision, so the call was not sent to the tool. Retry with a new " + OperationArg + ".",
			Reasons: []string{ReasonDecideUnavailable},
		}, err)
	}
	switch d.Outcome {
	case "allowed":
		if a.describesPay(t) && d.Purchase != nil {
			// A pay that decided a purchase's case is executed from the case,
			// never sent as the taf wrote it (purchase_exec.go).
			return a.executePurchase(ctx, t, in, from, *d.Purchase)
		}
		// A described pay KIFF allowed with no purchase case is never sent
		// as the taf wrote it: a pay is a case or nothing, so nothing pays
		// outside a case's amount, card and delivery.
		if a.describesPay(t) {
			return a.finish(ctx, in.Key, from, invocation.StateRefused, invocation.Update{
				Message: "Not sent: KIFF allowed this pay without opening its purchase, so nothing was paid. Read the checkout again and pay it once more.",
				Reasons: []string{ReasonPayNoCase},
			}, nil)
		}
		return a.forward(ctx, t, in, from, body, d)
	case "approved_no_room":
		// Keep the operation held, with its original arguments and binding.
		// No forwarding claim, permit, result or terminal refusal is made.
		// A later identical retry must ask the API under its Card locks again.
		u := invocation.Update{Message: d.Message, Reasons: d.Reasons}
		if d.Exception != nil {
			u.ExceptionID, u.ReviewURL = d.Exception.ID, a.g.absolute(d.Exception.ReviewURL)
			u.HoldExpiresAt = d.Exception.ExpiresAt
		}
		if _, err := a.g.Store.Transition(ctx, in.Key, from, invocation.StateHeld, u); err != nil {
			return nil, err
		}
		return a.replay(ctx, in.Key)
	case "owner_required":
		if in.State == invocation.StateHeld {
			return a.heldResult(ctx, in), nil
		}
		u := invocation.Update{Message: heldMessage, Reasons: []string{reasonOwnerRequired}}
		if d.Exception != nil {
			u.ExceptionID, u.ReviewURL = d.Exception.ID, a.g.absolute(d.Exception.ReviewURL)
			u.HoldExpiresAt = d.Exception.ExpiresAt
			// Which limits it went over, kept as the hold's message, so
			// each retry and kiff_pending can say it again.
			if len(d.Exception.Why) > 0 {
				u.Message = strings.Join(d.Exception.Why, "; ")
			}
		}
		if _, err := a.g.Store.Transition(ctx, in.Key, from, invocation.StateHeld, u); err != nil {
			return nil, err
		}
		return a.replay(ctx, in.Key)
	default:
		reasons := d.Reasons
		// A call KIFF classed irreversible only because no rule knows the tool asks its owner each time, and a Card that
		// refuses past its totals refuses it as over a total: raising the limit wouldn't let it through, so the refusal
		// says why instead. A reviewed call (a control host's) runs within a counted opening, so its limit is a real one
		// and keeps its own words, as does any other reason (not covered, closed, halted).
		// The same holds for a call a rule's verb classed irreversible (close_dispute) on no reviewed route: it too asks its
		// owner each time, so its refusal names that ask and never reads as a spent limit.
		by, _ := params[ClassByParam].(string)
		class, _ := params[ClassParam].(string)
		if reviewed, _ := params[ClassReviewedParam].(bool); !reviewed && slices.Contains(reasons, "mandate_limit_reached") {
			switch {
			case by == ClassByUnknown:
				reasons = append([]string{ReasonClassUnknown}, reasons...)
			case class == string(ClassIrreversible):
				reasons = append([]string{ReasonClassAsksOwner}, reasons...)
			}
		}
		return a.finish(ctx, in.Key, from, invocation.StateRefused, invocation.Update{
			Message: refusalMessage(d.Outcome, reasons, d.Message), Reasons: reasons}, nil)
	}
}

func (a *agent) forward(ctx context.Context, t Tool, in invocation.Invocation, from []invocation.State, body json.RawMessage, d kiffapi.Decision) (json.RawMessage, error) {
	permit := d.Permit
	if t.needsPermit() && permit == "" {
		// Two retries of an approved hold can both ask: apps/api issues the
		// operation's one permit to the first, and tells the second it was
		// already issued. The second must not end the call the first is
		// about to send. It ends it only once that permit
		// can no longer start the call.
		if slices.Contains(d.Reasons, reasonPermitAlreadyIssued) && d.PermitIssuedAt != nil &&
			a.g.now().Before(d.PermitIssuedAt.Add(permitUsable)) {
			cur, err := a.g.Store.Get(ctx, in.Key)
			if err != nil {
				return nil, err
			}
			if !slices.Contains(from, cur.State) {
				return a.replay(ctx, in.Key)
			}
			c := callOf(cur)
			c.Sent, c.Retry, c.RetryAfterS = "unknown", "same_call", retryForwarding
			return kiffResult(fmt.Sprintf("Another attempt at this call received its execution permit and is sending it. "+
				"Retry the same call in about %d seconds for its result.", retryForwarding), c), nil
		}
		// The tool would refuse the call without its permit, so it is not
		// sent at all. Nothing reached the tool.
		return a.finish(ctx, in.Key, from, invocation.StateFailed, invocation.Update{
			Message: "KIFF allowed this call but its tool's execution permit was not issued, or expired before it was sent, so it was not sent. Retry with a new " + OperationArg + ".",
			Reasons: []string{ReasonPermitMissing},
		}, nil)
	}
	won, err := a.g.Store.Transition(ctx, in.Key, from, invocation.StateForwarding, invocation.Update{})
	if err != nil {
		return nil, err
	}
	if !won {
		// Another retry claimed it; report what that one recorded.
		return a.replay(ctx, in.Key)
	}
	forwarding := []invocation.State{invocation.StateForwarding}
	if a.governsRefund(t) {
		// thune records that it is sending, and a refund it no longer
		// holds as allowed or held (its approval was voided) never leaves.
		ok, err := a.caseSending(ctx, in.Key)
		if err != nil || !ok {
			return a.finish(ctx, in.Key, forwarding, invocation.StateFailed, invocation.Update{
				Message: "Not sent: KIFF's record of this refund no longer allows it to be sent. Retry with a new " + OperationArg + ".",
				Reasons: []string{ReasonCaseUnreadable},
			}, err)
		}
	}
	credential := ""
	// In verify mode KIFF holds no credential for the tool; in relay mode
	// the stored credential is the relay's transport credential.
	if a.g.Credentials != nil && t.Mode != ModeVerify {
		c, err := a.g.Credentials.Credential(ctx, a.me.TenantID, t.Name)
		if err != nil {
			return a.finish(ctx, in.Key, forwarding, invocation.StateFailed, invocation.Update{
				Message: "The tool's stored credential could not be read, so the call was not sent. The account owner should test the connection.",
				Reasons: []string{ReasonCredentialUnreadable},
			}, err)
		}
		credential = c
	}
	// Bind a later read-only reconciliation to this exact executor and
	// transport identity before any business call leaves the gateway.
	if t.OutcomeLookupTool != "" {
		won, err := a.g.Store.BindExecution(ctx, in.Key, outcomeBinding(t, credential))
		if err != nil {
			return nil, err
		}
		if !won {
			return a.replay(ctx, in.Key)
		}
	}
	timeout := a.g.ForwardTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	fctx, cancel := context.WithTimeout(ctx, timeout)
	if permit != "" {
		fctx = mcp.WithCallHeader(fctx, PermitHeader, permit)
	}
	if len(d.SealedRelease) > 0 {
		fctx = mcp.WithCallHeader(fctx, SealedReleaseHeader, base64.RawURLEncoding.EncodeToString(d.SealedRelease))
	}
	res, err := a.g.Forward.CallTool(forControl(fctx, t), t.UpstreamURL, credential, t.UpstreamTool, body)
	cancel()
	// Whatever is logged from here carries no credential.
	logged := err
	if err != nil {
		logged = errors.New(secret.Redact(secret.Redact(err.Error(), credential), a.g.ControlTransport))
	}
	var ce *mcp.CallError
	var rpc *mcp.RPCError
	switch {
	case err == nil:
		// The tool's answer is stored and replayed to the agent; a tool
		// that echoes its credential must not hand it to either, and it
		// cannot speak for KIFF in the dev.kiff/ _meta namespace, but for a
		// planque connection's word on the session a page was read with.
		if grant := OnTestGrant(a.me.TenantID, t.Mode, t.UpstreamURL, t.Audience); grant != "" {
			slog.InfoContext(ctx, "gateway: a test planque's word", "tenant", a.me.TenantID, "grant", grant)
		}
		answered := forwardedResult(t, a.g.Relays, a.me.TenantID, secret.RedactJSON(res, credential, a.g.ControlTransport))
		// What KIFF keeps (and replays) has no image in it; the agent gets
		// this answer's images once, below.
		stored, media := keptWithoutMedia(answered)
		te := toolError(stored)
		if t.practice != "" {
			// What a practice run looked at goes to the agent once, below, and
			// is kept nowhere: its person hasn't started the taf.
			stored, media = mcp.TextResult(practiceNotKept, te != ""), true
		}
		// Read from the answer itself, so what the kept copy leaves out
		// never decides them.
		noEffect, refusal := terminalNoEffect(t, in, answered), connectionRefusal(t, a.g.Relays, a.me.TenantID, answered)
		// A send the connection held and handed to the person is theirs to
		// make or not: never a refusal, never proof of no effect, and not
		// looked for at the vendor (the person may send it later).
		held, hand := heldHand(t, a.g.Relays, a.me.TenantID, answered)
		stopped := connectionStopped(t, a.g.Relays, a.me.TenantID, answered)
		if held != "" {
			noEffect, refusal, stopped = nil, "", ""
		}
		// The connection's word that the app's answer was lost, or that the app keeps the call for its owner's approval, is no
		// answer: looked for at the app first, then kept as not known, as an answer lost between KIFF and the connection is.
		if why := connectionLost(t, in.KiffClass, a.g.Relays, a.me.TenantID, answered); why != "" {
			return a.lost(ctx, t, in, forwarding, why, nil)
		}
		// The vendor's error, with nothing proving no effect and not the
		// connection's own refusal: looked for at the vendor first.
		if te != "" && len(noEffect) == 0 && refusal == "" && held == "" && a.checks(t) {
			if ev := a.checkFirst(ctx, t, in, "error"); ev != nil {
				return a.found(ctx, in.Key, forwarding, ev, te)
			}
		}
		// The app's own definite no, which nothing found at the vendor speaks against.
		if len(noEffect) == 0 && refusal == "" && held == "" {
			noEffect = appRefusedEvidence(t, a.g.Relays, a.me.TenantID, in, answered)
		}
		// The record it made, for the card of a later call that names it: only of a call that went through as asked.
		made := ""
		if te == "" && held == "" && refusal == "" && stopped == "" && len(noEffect) == 0 && t.practice == "" {
			if id := t.made(in.KiffClass, in.Arguments, answered); id != "" {
				made = contract.MadeRecord(a.me.TenantID, id)
			}
		}
		verifies := te == "" && t.Verify != nil && !t.ReadOnly
		out, moved, err := a.finishMoved(ctx, in.Key, forwarding, invocation.StateForwarded,
			invocation.Update{Result: stored, ToolError: te, ToolOutcome: toolOutcome(te), NoEffectEvidence: noEffect, VerifyPending: verifies,
				ConnectionRefusal: refusal, ConnectionStopped: stopped, ConnectionHeld: held, HeldHand: hand, Made: made}, nil)
		// The taf's read of a hand it gave the person: the held call it was
		// given for ends as planque says, once.
		if err == nil && moved {
			if h, end := handEnd(t, a.g.Relays, a.me.TenantID, answered); h != "" {
				a.endHeld(ctx, t, h, end)
			}
		}
		// Only the call that recorded this answer hands it on: a row moved
		// first (to unknown, by RecoverStale) is answered as that row says.
		if err == nil && moved && media {
			out = withContentOf(out, answered)
		}
		// A write its profile reads back is checked now, once it's recorded
		// as sent (verify.go).
		if err == nil && te == "" && t.Probation && !t.ReadOnly {
			if perr := a.g.Store.MarkProbation(ctx, in.Key); perr != nil && a.g.Logger != nil {
				a.g.Logger.WarnContext(ctx, "gateway: a probation call was not marked", slog.String("invocation", in.Key), slog.String("err", perr.Error()))
			}
		}
		if err == nil && verifies {
			if note := a.verify(ctx, t, in, stored); note != "" {
				out = withNote(out, note)
			}
		}
		return out, err
	// A transport failure is checked first: a rejection before the tool
	// ran wraps the server's error object but was never delivered.
	case errors.As(err, &ce) && !ce.Sent:
		return a.finish(ctx, in.Key, forwarding, invocation.StateFailed, invocation.Update{
			Message: "The tool could not be reached, so the call was not sent. Retry with a new " + OperationArg + ".",
			Reasons: []string{ReasonToolUnreachable},
		}, logged)
	case errors.As(err, &ce):
		return a.lost(ctx, t, in, forwarding, ReasonResponseLost, logged)
	case errors.As(err, &rpc):
		// The tool answered with an error: delivered, and its answer.
		msg := secret.Redact(rpc.Message, credential, a.g.ControlTransport)
		if a.checks(t) {
			if ev := a.checkFirst(ctx, t, in, "error"); ev != nil {
				return a.found(ctx, in.Key, forwarding, ev, toolErrorText(msg))
			}
		}
		return a.finish(ctx, in.Key, forwarding, invocation.StateForwarded, invocation.Update{
			Result: mcp.TextResult("The tool returned an error: "+msg, true), ToolError: toolErrorText(msg), ToolOutcome: "error"}, nil)
	default:
		return a.lost(ctx, t, in, forwarding, ReasonResponseLost, logged)
	}
}

// lost ends a call that was sent and whose end isn't known, for reason: done where its status read finds it at the app, else
// not known.
func (a *agent) lost(ctx context.Context, t Tool, in invocation.Invocation, from []invocation.State, reason string, cause error) (json.RawMessage, error) {
	if ev := a.lostCheck(ctx, t, in); ev != nil {
		return a.found(ctx, in.Key, from, ev, "")
	}
	msg := "Sent to the tool, but its response was lost, so nobody knows whether it was done. KIFF will not send it again. Tell the person, and check in the tool. " +
		"The same change asked for again waits until they say whether this one went through."
	switch {
	case reason == ReasonWaitsAtApp:
		msg = "Sent to the app, where it waits for its owner's approval: neither refused nor done. Once it's approved there, the app does it by itself. " +
			"KIFF will not send it again. Tell the person to approve or decline it in the app. The same change asked for again waits until they say what became of this one."
	case changesNothing(in.KiffClass):
		msg = "Its response was lost. It only reads, so ask again with a new " + OperationArg + "."
	}
	return a.finish(ctx, in.Key, from, invocation.StateUnknown, invocation.Update{Message: msg, Reasons: []string{reason}}, cause)
}

func (a *agent) finish(ctx context.Context, key string, from []invocation.State, to invocation.State, u invocation.Update, cause error) (json.RawMessage, error) {
	out, _, err := a.finishMoved(ctx, key, from, to, u, cause)
	return out, err
}

// finishMoved is finish, also saying whether this call moved the row: a row
// another hand moved first (RecoverStale's unknown) is answered as it is.
func (a *agent) finishMoved(ctx context.Context, key string, from []invocation.State, to invocation.State, u invocation.Update, cause error) (json.RawMessage, bool, error) {
	if cause != nil && a.g.Logger != nil {
		a.g.Logger.WarnContext(ctx, "gateway: call ended", slog.String("invocation", key),
			slog.String("state", string(to)), slog.String("err", cause.Error()))
	}
	moved, err := a.g.Store.Transition(ctx, key, from, to, u)
	if err != nil {
		return nil, false, err
	}
	out, in, err := a.replayed(ctx, key)
	if err == nil && moved {
		a.logOutcome(ctx, in)
	}
	return out, moved, err
}

// logOutcome writes the one line that says how a call ended, once, as it
// ends: which tool and operation, the state it reached, and its class
// (outcomeClass) with the codes that tell one failure from another: the
// HTTP status the tool's error names, a relay connection's refusal code,
// KIFF's reasons. Without it, a vendor's refusal left no trace anywhere
// but the record. The line is a step up from the
// request summary: it names the tool and the agent's own operation id.
// It never carries an argument, a credential, a result, or the tool's or
// KIFF's words: the journal outlives the record and erasure never
// reaches it, so the words stay on the record, read by operation
// id.
func (a *agent) logOutcome(ctx context.Context, in invocation.Invocation) {
	if a.g.Logger == nil {
		return
	}
	class := outcomeClass(in)
	attrs := []slog.Attr{
		slog.String("event", "gateway_call_outcome"),
		slog.String("invocation", in.Key),
		slog.String("tool", in.Tool),
		slog.String("operation_id", in.OperationID),
		slog.String("state", string(in.State)),
		slog.String("class", class),
	}
	// The call's class (K4) exactly as KIFF was told it when it was decided,
	// kept on the call (kiff_class), never worked out again here: a held or
	// refused irreversible call and a forwarded read are each one grep.
	if in.KiffClass != "" {
		attrs = append(attrs, slog.String("kiff_class", in.KiffClass))
	}
	level := slog.LevelWarn
	switch class {
	case ClassDone:
		level = slog.LevelInfo
	case ClassHeldForPerson:
		// Handed to the person: theirs to send or not, not a failure.
		level = slog.LevelInfo
		attrs = append(attrs, slog.String("connection_held", in.ConnectionHeld))
	case ClassVendorError, ClassConnectionRefusal:
		if st := statusOf(in.ToolError); st != "" {
			attrs = append(attrs, slog.String("status", st))
		}
		if in.ConnectionRefusal != "" {
			attrs = append(attrs, slog.String("connection_refusal", in.ConnectionRefusal))
		}
	default:
		attrs = append(attrs, slog.Any("reasons", in.Reasons))
	}
	a.g.Logger.LogAttrs(ctx, level, "gateway: call outcome", attrs...)
}

// retry answers a call that is a retry of an invocation.
func (a *agent) retry(ctx context.Context, t Tool, in invocation.Invocation, params map[string]any) (json.RawMessage, error) {
	if in.State == invocation.StateDeciding || in.State == invocation.StateForwarding {
		n, err := a.g.Store.RecoverStale(ctx, in.Key, a.g.now().Add(-a.g.lease()))
		if err != nil {
			return nil, err
		}
		if n > 0 {
			if a.g.Thune != nil {
				// RecoverStale just ended this call as abandoned, so no live
				// process holds it: settle its adjustment now, not at the
				// next sweep (its row was written a little after the call's).
				if _, err := (&thune.Gate{Store: a.g.Thune}).Recover(ctx, in.Key, 0); err != nil {
					a.caseLog(ctx, in.Key, err)
				}
			}
			return a.replay(ctx, in.Key)
		}
	}
	if in.State == invocation.StateHeld {
		// A held call is sent only under the profile it was decided
		// under: one whose tool moved to another profile needs a fresh
		// decision (connection profiles: a call keeps the profile it was decided under), so it ends here, unsent.
		if !sameRevision(in.ProfileRevision, t.ProfileRevision) {
			return a.finish(ctx, in.Key, []invocation.State{invocation.StateHeld}, invocation.StateRefused, invocation.Update{
				Message: "Not sent: this tool's profile changed after the call was held, so the approval no longer applies. " +
					"Call again with a new " + OperationArg + " to have it decided under the profile now in force.",
				Reasons: []string{ReasonProfileChanged},
			}, nil)
		}
		// A held pay is decided again with its checkout's block: the one kept
		// while it holds, else a fresh describe of the pay (the taf read the
		// checkout again), whose total apps/api compares with the case's.
		// One that can't be described again ends the pay, nothing sent.
		if a.describesPay(t) {
			if blockExpired(in.CheckoutBlock, a.g.now()) {
				if out, done, err := a.heldPayAnswered(ctx, in); done || err != nil {
					return out, err
				}
			}
			if block, why, later := a.heldPayBlock(ctx, t, in); later {
				return payReadLater(in, why), nil
			} else if why != "" {
				return a.payNotDescribed(ctx, in, []invocation.State{invocation.StateHeld}, why)
			} else {
				in.CheckoutBlock = block
				ctx = withBrowserBlock(ctx, block)
			}
		}
		// The same call, held to what its first try was held to, and told to KIFF with the same currency.
		if out, ended, err := a.withCurrency(ctx, t, in, params, []invocation.State{invocation.StateHeld}); ended || err != nil {
			return out, err
		}
		// Ask again: the answer is the owner's, once they have given it.
		if a.governsRefund(t) {
			// Read again before sending: a changed charge voids the approval.
			return a.refundRetry(ctx, t, in, params)
		}
		// An invoice's finalise or send: read the invoice (and its client's
		// address) again before deciding again. A failed read or an address
		// no longer on file ends it unsent; changed facts reach KIFF, which
		// voids an answer given for the ones the owner was shown.
		if out, refused, err := a.withInvoiceAsk(ctx, t, in, params, []invocation.State{invocation.StateHeld}); refused || err != nil {
			return out, err
		}
		return a.decided(ctx, t, in, params, []invocation.State{invocation.StateHeld})
	}
	out, cur, err := a.replayed(ctx, in.Key)
	if err != nil || in.OperationID != "" || t.looksAfresh(params) {
		return out, err
	}
	// Without an operation id this may have been a deliberate second
	// action; say what happened so the agent can tell, in the text and
	// in the call state.
	var r map[string]any
	if json.Unmarshal(out, &r) != nil {
		return out, nil
	}
	content, _ := r["content"].([]any)
	note := fmt.Sprintf("KIFF treated this as a repeat of the identical call made at %s, so it was not done again. "+
		"For a new action, call again with a new %s.", in.CreatedAt.UTC().Format(time.RFC3339), OperationArg)
	r["content"] = append(content, map[string]any{"type": "text", "text": note})
	b, _ := json.Marshal(r)
	c := callOf(cur)
	c.Repeat = true
	return withCall(b, c), nil
}

// replay is the agent-facing result of an invocation's recorded state.
func (a *agent) replay(ctx context.Context, key string) (json.RawMessage, error) {
	out, _, err := a.replayed(ctx, key)
	return out, err
}

// replayed is replay, also returning the invocation it read. Every result
// carries the call state at MetaKey, a forwarded tool's own too.
func (a *agent) replayed(ctx context.Context, key string) (json.RawMessage, invocation.Invocation, error) {
	in, err := a.g.Store.Get(ctx, key)
	if err != nil {
		return nil, in, err
	}
	switch in.State {
	case invocation.StateForwarded:
		a.reconcileEffects(ctx, in)
		if len(in.Result) == 0 {
			return kiffResult("This call was sent to the tool at "+in.UpdatedAt.UTC().Format(time.RFC3339)+
				". KIFF no longer keeps the tool's result, so check the tool for it. It will not be sent again.", callOf(in)), in, nil
		}
		// The tool's own result, with KIFF's key for the call and its
		// state, so the agent's runtime can file it (kiff/tafs#167).
		c := callOf(in)
		res, asked, found := takeWait(in.Result)
		if found && asked != nil {
			// Only a planque connection's tool, for its own grant, or Coach's
			// drive tools on the account's own control server, make a run wait
			// (allowedWait); any other tool's say-so is dropped with the keys.
			if t, err := a.tool(ctx, in.Tool); err == nil {
				c.Wait = allowedWait(t, asked, a.g.Relays, a.me.TenantID)
			}
		}
		return withCall(res, c), in, nil
	case invocation.StateHeld:
		return a.heldResult(ctx, in), in, nil
	case invocation.StateDeciding:
		return kiffResult(fmt.Sprintf("This call is still being decided. Nothing has been sent yet; retry the same call in about %d seconds.",
			retryDeciding), callOf(in)), in, nil
	case invocation.StateForwarding:
		return kiffResult(fmt.Sprintf("This call has been sent to the tool and its result is not in yet. It will not be sent again; "+
			"retry the same call in about %d seconds.", retryForwarding), callOf(in)), in, nil
	case invocation.StateFailed:
		// Allowed and never sent: the Card gets its room back.
		a.reconcileEffects(ctx, in)
		return kiffResult(in.Message, callOf(in)), in, nil
	default:
		return kiffResult(in.Message, callOf(in)), in, nil
	}
}

func (a *agent) heldResult(ctx context.Context, in invocation.Invocation) json.RawMessage {
	for _, reason := range in.Reasons {
		if reason == "mandate_approved_no_room" {
			msg := heldOpening + "Approved, but the Card has no room left. Nothing was sent. The owner can change the Card or reject this call. " +
				"Read kiff_pending to check for room; retry the same operation only after room returns."
			return kiffResult(msg, callOf(in))
		}
	}
	a.offerInChat(ctx, in)
	msg := heldOpening + "Waiting for the owner's approval: this call is outside the agent's Card. "
	if why := heldWhy(in); why != "" {
		msg = heldOpening + "Waiting for the owner's approval: this call is outside the agent's Card: " + why + ". "
	}
	msg += "Nothing has been sent to the tool. "
	if in.ReviewURL != "" {
		msg += "The owner can answer at " + in.ReviewURL + ". "
	}
	msg += "Retry the same call later to get their answer"
	if in.OperationID != "" {
		msg += " (same " + OperationArg + ")"
	}
	msg = fmt.Sprintf("%s; checking again in about %d seconds is enough.", msg, retryHeld)
	if in.HoldExpiresAt != nil {
		msg += " If the owner has not answered by " + in.HoldExpiresAt.UTC().Format(time.RFC3339) +
			", the call is refused and nothing is sent."
	}
	return kiffResult(msg, callOf(in))
}

// heldOpening begins every held call's result, so a taf never reports one as
// done: it said "the evidence is submitted but waits for your approval" of a
// call KIFF held and never sent.
const heldOpening = "HELD: not done, nothing sent. Say it waits for the owner's approval; never say it was done, sent or submitted. "

// heldMessage is a hold's stored message when KIFF named no limit.
const heldMessage = "Held for the owner's approval."

// reasonOwnerRequired marks a hold waiting for its owner: its stored
// message is then which limits the call went over (heldWhy).
const reasonOwnerRequired = "mandate_owner_required"

// heldWhy is which limits a held call went over, as KIFF said when it
// held it, or "" when it named none. Only a hold waiting for its owner
// keeps them; any other held message (approved with no room left) is
// KIFF's own, and a hold from before this keeps no reason.
func heldWhy(in invocation.Invocation) string {
	if in.State != invocation.StateHeld || !slices.Contains(in.Reasons, reasonOwnerRequired) || in.Message == heldMessage {
		return ""
	}
	return in.Message
}

func (g *Gateway) absolute(path string) string {
	if path == "" || strings.Contains(path, "://") || g.AppURL == "" {
		return path
	}
	return strings.TrimRight(g.AppURL, "/") + path
}

// PostgresCatalog reads gateway.tools.
type PostgresCatalog struct{ Pool *pgxpool.Pool }

func (c PostgresCatalog) Tools(ctx context.Context, tenantID string) ([]Tool, error) {
	rows, err := c.Pool.Query(ctx, `SELECT name, title, description, input_schema, upstream_url, upstream_tool, amount_arg, amount_unit, amount_scale, idempotency_arg, read_only,
		mode, audience, outcome_contract, outcome_lookup_tool, created_at, resource_arg, amount_path, resource_path, fixed_args, unit_lookup, amount_lookup, profile_revision, amount_format, control, vendor_tool, app, destructive_hint, vendor_pins, draft_fixed, vendor_args, no_sign_in, output_schema,
		COALESCE(NULLIF(t.paused_reason, ''),
			(SELECT CASE WHEN i.verify_evidence->>'result' = 'pending' THEN 'the check of an earlier call hasn''t finished'
			             ELSE 'a check of an earlier call didn''t hold' END
			 FROM gateway.invocations i
			 WHERE i.tenant_id = t.tenant_id AND i.tool = t.name AND i.verify_evidence IS NOT NULL
			   AND i.updated_at > COALESCE(t.resumed_at, '-infinity'::timestamptz)
			   AND i.verify_evidence->>'result' IN ('mismatch', 'unreadable', 'pending')
			 ORDER BY i.updated_at DESC LIMIT 1), ''),
		(SELECT p.profile FROM gateway.profiles p WHERE p.tenant_id = t.tenant_id AND p.revision = t.profile_revision), t.recipient_lookup, t.hand_over, t.calls, t.reaches_only, t.class_was, t.class_plain_since, t.class_plain
		FROM gateway.tools t WHERE tenant_id = $1 ORDER BY name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tool
	for rows.Next() {
		var t Tool
		var schema, fixed, unit, amount, profile, pins, draft, output, recipient, calls, reaches, was []byte
		var plainSince *time.Time
		var plainKept *bool
		if err := rows.Scan(&t.Name, &t.Title, &t.Description, &schema, &t.UpstreamURL, &t.UpstreamTool, &t.AmountArg, &t.AmountUnit, &t.AmountScale, &t.IdempotencyArg, &t.ReadOnly,
			&t.Mode, &t.Audience, &t.OutcomeContract, &t.OutcomeLookupTool, &t.ConnectionCreatedAt, &t.ResourceArg, &t.AmountPath, &t.ResourcePath, &fixed, &unit, &amount, &t.ProfileRevision, &t.AmountFormat, &t.Control, &t.VendorTool, &t.App, &t.DestructiveHint, &pins, &draft, &t.VendorArgs, &t.NoSignIn, &output,
			&t.Paused, &profile, &recipient, &t.HandOver, &calls, &reaches, &was, &plainSince, &plainKept); err != nil {
			return nil, err
		}
		if plainSince != nil {
			t.PlainSince = *plainSince
		}
		if t.VendorPins, err = DecodeVendorPins(pins); err != nil {
			return nil, fmt.Errorf("gateway: vendor pins of %s: %w", t.Name, err)
		}
		if len(draft) > 0 {
			var d DraftFixed
			if err := json.Unmarshal(draft, &d); err != nil {
				return nil, fmt.Errorf("gateway: draft evidence of %s: %w", t.Name, err)
			}
			t.DraftFixed = &d
		}
		if len(calls) > 0 {
			var c VendorCall
			if err := json.Unmarshal(calls, &c); err != nil {
				return nil, fmt.Errorf("gateway: where %s goes: %w", t.Name, err)
			}
			t.Calls = &c
		}
		if len(reaches) > 0 {
			if err := json.Unmarshal(reaches, &t.ReachesOnly); err != nil {
				return nil, fmt.Errorf("gateway: who %s reaches: %w", t.Name, err)
			}
		}
		if err := json.Unmarshal(was, &t.ClassWas); err != nil {
			return nil, fmt.Errorf("gateway: what %s was: %w", t.Name, err)
		}
		if len(profile) > 0 {
			f, err := profileOp(profile, t.Name)
			if err != nil {
				return nil, fmt.Errorf("gateway: profile of %s: %w", t.Name, err)
			}
			t.Verify, t.Status, t.Probation, t.Money, t.Claim, t.ClaimRelated = f.Verify, f.Status, f.Probation, f.Money, f.Claim, f.ClaimRelated
			t.AskEachCall, t.ReviewedEffect, t.SignedOnly, t.SignedSites = f.AskEachCall, f.ReviewedEffect, f.Only, f.Sites
			if t.Case, t.NoEffect, err = profileCase(profile, t.Name); err != nil {
				return nil, fmt.Errorf("gateway: profile of %s: %w", t.Name, err)
			}
		}
		if len(unit) > 0 {
			var l UnitLookup
			if err := json.Unmarshal(unit, &l); err != nil {
				return nil, fmt.Errorf("gateway: unit_lookup of %s: %w", t.Name, err)
			}
			t.UnitLookup = &l
		}
		if len(amount) > 0 {
			var l UnitLookup
			if err := json.Unmarshal(amount, &l); err != nil {
				return nil, fmt.Errorf("gateway: amount_lookup of %s: %w", t.Name, err)
			}
			t.AmountLookup = &l
		}
		if len(recipient) > 0 {
			var l RecipientLookup
			if err := json.Unmarshal(recipient, &l); err != nil {
				return nil, fmt.Errorf("gateway: recipient_lookup of %s: %w", t.Name, err)
			}
			t.RecipientLookup = &l
		}
		t.InputSchema = schema
		if len(output) > 0 {
			t.OutputSchema = output
		}
		t.FixedArgs = fixed
		t.PlainUndated = plainKept != nil && !*plainKept || plainKept == nil && t.ClassRecord().PlainByValue
		out = append(out, t)
	}
	return out, rows.Err()
}

// classSent is the class the decision's parameters carry (ClassParam), as
// the call keeps it.
func classSent(params map[string]any) string {
	c, _ := params[ClassParam].(string)
	return c
}
