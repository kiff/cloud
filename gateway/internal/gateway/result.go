package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// MetaKey is the result _meta key under which the gateway reports, on
// every result it writes itself, what happened to the call. The
// text says the same for the model; this is for the programs running the
// agent, so they can branch without parsing English.
//
// It is _meta, not structuredContent: structuredContent is the tool's own
// output and must match its outputSchema, while _meta is the protocol's
// place for metadata about the exchange. dev.kiff is reverse DNS for
// kiff.dev and not a reserved prefix. A forwarded tool's own result is
// passed through unchanged, except for the repeat note (see retry).
const MetaKey = "dev.kiff/call"

// Call is the value at MetaKey.
type Call struct {
	// State is the invocation's state: held, refused, failed, unknown,
	// deciding, forwarding, or forwarded (only on a repeat).
	State string `json:"state"`
	// Invocation is KIFF's key for the call; empty when there is none.
	Invocation  string `json:"invocation,omitempty"`
	OperationID string `json:"operation_id,omitempty"`
	// Sent is whether the tool received the call: "no", "yes" or
	// "unknown".
	Sent    string   `json:"sent"`
	Reasons []string `json:"reasons,omitempty"`
	// ExceptionID and ReviewURL name the owner's decision on a hold, and
	// HoldExpiresAt when it stops waiting for one.
	ExceptionID   string     `json:"exception_id,omitempty"`
	ReviewURL     string     `json:"review_url,omitempty"`
	HoldExpiresAt *time.Time `json:"hold_expires_at,omitempty"`
	// Why is, on a hold, which limits the call went over, in the words
	// the owner reads on the hold.
	Why string `json:"why,omitempty"`
	// Retry is what a retry does:
	//   "same_call": repeat the identical call (same kiff_operation_id)
	//                to get the answer;
	//   "new_call":  this call is over; a new attempt needs a new
	//                kiff_operation_id (after the next step, if any);
	//   "none":      do not retry this action.
	Retry string `json:"retry"`
	// RetryAfterS is how long to wait before retrying, in seconds.
	RetryAfterS int `json:"retry_after_s,omitempty"`
	// Repeat is set when an identical call without an operation id was
	// answered with an earlier call's result instead of being done again.
	Repeat bool `json:"repeat,omitempty"`
	// Trial is KIFF's decision on a trial's write, which was not sent
	// (kiff/tafs#107): only on a call made with KIFF-Trial.
	Trial *TrialDecision `json:"trial,omitempty"`
	// TrialDraft names the draft whose trial made the call, sent and
	// decided on the trial's own Cards (kiff/tafs#173). Trial, above, is
	// only on a trial's call that was decided and not sent.
	TrialDraft string `json:"trial_draft,omitempty"`
	// ResourceArgument names the argument the call's Card scopes on (the
	// tool's resource argument), and ResourcePath where its value is in
	// the call's arguments, dotted ("parameters.charge"): the name itself
	// at the top level. Names only, never the value: an agent's runtime
	// reads the value there to say what the call was on (kiff/tafs#167).
	ResourceArgument string `json:"resource_argument,omitempty"`
	ResourcePath     string `json:"resource_path,omitempty"`
	// Wait is what a sent call waits for when its outcome comes later as a
	// vendor's event (the slow-tools design): only on a forwarded call of a
	// planque connection's tool that names its own grant, or of Coach's
	// drive tools on the account's own control server (allowedWait). A run
	// pauses on this, never on the tool's own structured content.
	Wait *Wait `json:"wait,omitempty"`
	// ConnectionRefusal is the connection's own code for a call it refused
	// before sending anything (connectionRefusal): only on a forwarded call
	// of a planque connection's tool for this account.
	// It is the gateway's to write, as everything at MetaKey is, so an
	// agent's runtime goes by it and never by a tool's structured content,
	// which a sealed or verify tool's vendor writes as it likes.
	ConnectionRefusal string `json:"connection_refusal,omitempty"`
}

// Wait is the vendor's event a sent call waits for, as the connection
// said: the grant the tool belongs to, the event, the call's handle as its
// key, how long a run waits, and the connection's words for it.
type Wait struct {
	Grant    string `json:"grant"`
	Event    string `json:"event"`
	Key      string `json:"key"`
	TimeoutS int    `json:"timeout_s"`
	Words    string `json:"words,omitempty"`
}

// A wait is bounded as the connection bounds it: a minute to three days.
const (
	minWaitS = 60
	maxWaitS = 3 * 24 * 3600
)

// takeWait takes the keys that say a call waits (pending, wait_for) out
// of a tool's structured content, which is the tool's to write: a run
// pauses only on Call.Wait, which only the gateway writes. It answers the
// result without them, what they asked for when it is well formed and the
// result isn't an error, and whether there were any. A result with none is
// returned as it is.
func takeWait(raw json.RawMessage) (json.RawMessage, *Wait, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return raw, nil, false
	}
	var sc map[string]json.RawMessage
	if json.Unmarshal(m["structuredContent"], &sc) != nil || sc == nil {
		return raw, nil, false
	}
	pendingRaw, hasPending := sc["pending"]
	waitRaw, hasWait := sc["wait_for"]
	if !hasPending && !hasWait {
		return raw, nil, false
	}
	delete(sc, "pending")
	delete(sc, "wait_for")
	b, err := json.Marshal(sc)
	if err != nil {
		return raw, nil, false
	}
	m["structuredContent"] = b
	out, err := json.Marshal(m)
	if err != nil {
		return raw, nil, false
	}
	var pending, isErr bool
	_ = json.Unmarshal(pendingRaw, &pending)
	_ = json.Unmarshal(m["isError"], &isErr)
	var w Wait
	var timeout int
	_ = json.Unmarshal(sc["timeout_s"], &timeout)
	if !pending || isErr || json.Unmarshal(waitRaw, &w) != nil || w.Grant == "" || w.Event == "" || w.Key == "" ||
		len(w.Key) > 256 || len(w.Event) > 128 || len(w.Words) > 160 || timeout < minWaitS || timeout > maxWaitS {
		return out, nil, true
	}
	w.TimeoutS = timeout
	return out, &w, true
}

// CoachDriveGrant is the reserved grant a drive's pause waits under
// (kiff/tafs's drive contract, "When the person touches the app"): while the
// person has the app, Coach's app_look or app_act answers with a wait, and
// Coach's run is parked until Continue or the drive's end answers it.
const CoachDriveGrant = "coach-drive"

// maxDriveWaitS bounds a drive's wait: a drive with nothing done for 15
// minutes ends as idle, so its pause never needs longer.
const maxDriveWaitS = 900

// coachDriveTools are the only tools that may park a run under
// CoachDriveGrant: Coach's look and act at the account's own control server.
var coachDriveTools = map[string]bool{"app_look": true, "app_act": true}

// allowedWait is the wait a call of t may make its run take, or nil, for
// the caller's tenant:
//   - CoachDriveGrant only from Coach's app_look or app_act on the account's
//     own control server (verify mode, where the server checks every
//     permit), keyed "<tenant>:<drive>" for the caller's own tenant, and
//     never longer than maxDriveWaitS;
//   - any other grant only from a planque connection's tool naming its own
//     grant (connectionGrant).
//
// Anything else is dropped, as the tool's say-so alone never parks a run.
func allowedWait(t Tool, w *Wait, relays []string, tenant string) *Wait {
	if w == nil || tenant == "" {
		return nil
	}
	if w.Grant == CoachDriveGrant {
		drive, ok := strings.CutPrefix(w.Key, tenant+":")
		if !t.Control || t.Mode != ModeVerify || !coachDriveTools[t.UpstreamTool] || !ok || drive == "" {
			return nil
		}
		parked := *w
		parked.TimeoutS = min(parked.TimeoutS, maxDriveWaitS)
		return &parked
	}
	if g := connectionGrant(t, relays, tenant); g != "" && g == w.Grant {
		return w
	}
	return nil
}

// connectionGrant is the planque grant t belongs to: a relay tool whose
// upstream is <planque>/mcp/<tenant>/<grant> on one of the planques this
// KIFF runs beside (KIFF_PLANQUE_URLS), for the caller's own tenant, and
// whose permit audience is that same address. "" for any other tool, a
// sealed or verify one, or one naming another account, included. A test
// grant's (OnTestGrant) is one of that tenant's own.
func connectionGrant(t Tool, relays []string, tenant string) string {
	if account, grant := planqueGrant(t, relays); account == tenant && tenant != "" {
		return grant
	}
	return OnTestGrant(tenant, t.Mode, t.UpstreamURL, t.Audience)
}

// planqueGrant is the account and grant of t's planque address, for any
// account: a relay tool whose upstream is <planque>/mcp/<account>/<grant> on
// one of relays, with that address as its permit audience. Both "" for any
// other tool.
func planqueGrant(t Tool, relays []string) (account, grant string) {
	if t.Mode != ModeRelay || t.UpstreamURL == "" || t.Audience != t.UpstreamURL {
		return "", ""
	}
	for _, r := range relays {
		base := strings.TrimRight(r, "/") + "/mcp/"
		rest, ok := strings.CutPrefix(t.UpstreamURL, base)
		if !ok {
			continue
		}
		parts := strings.Split(rest, "/")
		if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
			return parts[0], parts[1]
		}
	}
	return "", ""
}

// Retry hints, in seconds.
const (
	retryHeld       = 30
	retryDeciding   = 2
	retryForwarding = 5
	retryKIFFDown   = 30
)

// Reasons the gateway records for calls it ended itself.
const (
	ReasonOperationIDReused    = "operation_id_reused"
	ReasonNotRecorded          = "call_not_recorded"
	ReasonDecideUnavailable    = "decide_unavailable"
	ReasonCredentialUnreadable = "credential_unreadable"
	ReasonToolUnreachable      = "tool_unreachable"
	ReasonResponseLost         = "response_lost"
	ReasonWaitsAtApp           = contract.CodeWaitsAtApp
	// ReasonPermitMissing: the connection is in verify or relay mode and
	// apps/api allowed the call without its execution permit, so
	// it was not sent: the tool would refuse it.
	ReasonPermitMissing = "permit_missing"
	// ReasonProfileChanged: a held call's tool moved to another profile
	// before it was sent, so it was not sent (connection profiles: a call keeps the profile it was decided under).
	ReasonProfileChanged = "profile_changed"
	// ReasonClassUnknown: the call was refused as over a Card's total, and
	// KIFF had classed it irreversible only because no rule knows the tool
	// (ClassByUnknown), so it asked its owner each time on a Card that
	// refuses instead. It comes first, so its next step is the one said: no
	// Card limit, raised or not, would let it through. The step leads with
	// that, so a reader that keeps only the first line's start keeps it.
	// Not for a reviewed call, whose counted opening makes its limit real.
	ReasonClassUnknown = "class_unknown"
	// ReasonClassAsksOwner: the call was refused as over a Card's total,
	// and a rule's verb (close_, void_, send_…) had classed it irreversible
	// on a route no reviewed table names, so it asked its owner each time on
	// a Card that refuses instead. Like ReasonClassUnknown it comes first,
	// and no Card limit, raised or not, would let it through. Not for a
	// reviewed call, whose counted opening makes its limit real.
	ReasonClassAsksOwner = "class_asks_owner"
)

// sameRevision reports whether two profile revisions are the same, nil
// (no profile) included.
func sameRevision(a, b *int64) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// reasonPermitAlreadyIssued is apps/api's: another request for the same
// operation already received its one permit.
const reasonPermitAlreadyIssued = "permit_already_issued"

// permitUsable is how long after it is issued a permit can still start a
// call: the longest lifetime apps/api issues plus verifier clock tolerance.
const permitUsable = 330 * time.Second

// nextSteps are what the agent should do about a refusal, by reason. The
// codes are apps/api's (proposals_mandate.go, proposals.go). A reason not
// listed keeps the refusal text as it was.
//
// It covers apps/api's codes only. The gateway's own Reason* codes are set
// with an explicit Retry where they are written; callOf reads this map
// only for StateRefused, so a gateway code stored on a refused
// invocation would get Retry "new_call" and no next step. If the gateway
// ever ends a call as refused for its own reason, add that reason here.
var nextSteps = map[string]struct {
	text  string
	retry string
}{
	ReasonClassUnknown:    {"Raising or widening the Card won't help: KIFF can't tell yet what this tool does, so it treats it as one that can't be undone, each call needs the owner's approval, and this Card refuses instead of asking. Don't retry, and don't ask the owner to raise or widen the Card: tell them KIFF doesn't know this tool yet.", "none"},
	ReasonClassAsksOwner:  {"Raising or widening the Card won't help: KIFF treats this tool as one that can't be undone, so each call needs the owner's approval, and this Card refuses instead of asking. Don't retry, and don't ask the owner to raise or widen the Card: tell them each call of this tool needs their approval, and their Card refuses rather than asks them.", "none"},
	"trial_would_ask":     {"This is a trial: outside it, this call would ask the owner first, and a trial doesn't wait for anyone. Don't retry: go on as if the owner hadn't said yes, and say in your answer that this step would ask them.", "none"},
	"no_mandate_issued":   {"No Card covers this tool for this agent. Ask the account owner to issue one, then call again with a new " + OperationArg + ".", "new_call"},
	"mandate_not_covered": {"The agent's Card does not cover this call. Ask the account owner to change the Card, then call again with a new " + OperationArg + ".", "new_call"},
	// K4: the Card covers the tool, but this kind of call (irreversible, money or delete) starts closed until the
	// owner opens it. The taf says so, never that the Card doesn't cover what the owner just approved.
	"mandate_category_closed":      {"This kind of call is closed on the agent's Card until the account owner opens it; the Card does cover the tool. Nothing was sent. Tell the owner it's closed on their Card until they open it, never that the Card doesn't cover it, then call again with a new " + OperationArg + " once they have.", "new_call"},
	"mandate_recipient_unbound":    {"This send can go out on its own only to one person who wrote in within the Card's period, and KIFF couldn't confirm that here (an address it couldn't read, someone else on the send, or a read that failed). Nothing was sent. Tell the account owner who it was for; never send it another way.", "none"},
	"mandate_per_action_exceeded":  {"This call is above the Card's per-call limit. Ask the account owner to raise the limit, then call again with a new " + OperationArg + ".", "new_call"},
	"mandate_resource_not_on_card": {"This call is on something the agent's Card does not cover. Ask the account owner to add it to the Card, then call again with a new " + OperationArg + ".", "new_call"},
	"mandate_limit_reached":        {"This call would go over what is left on the Card for its period. Ask the account owner to raise the limit, or call again with a new " + OperationArg + " once the period has room.", "new_call"},
	"mandate_expired":              {"The agent's Card is revoked or outside its validity period. Ask the account owner to renew it, then call again with a new " + OperationArg + ".", "new_call"},
	"mandate_owner_rejected":       {"The account owner rejected this call. Do not retry it.", "none"},
	"mandate_withdrawn":            {"This call was withdrawn when the agent's run was cancelled, and nothing was sent. If it still needs doing, call again with a new " + OperationArg + ".", "new_call"},
	"mandate_owner_expired":        {"The account owner did not answer before the hold expired. To ask again, call again with a new " + OperationArg + ".", "new_call"},
	"mandate_uncountable_draw":     {"The Card could not count this call's amount. Check the amount is a whole number, then call again with a new " + OperationArg + ".", "new_call"},
	"mandate_proposal_reused":      {"KIFF had already used this call's authorization. Call again with a new " + OperationArg + ".", "new_call"},
	"mandate_unavailable":          {"KIFF could not check the Card just now. Call again with a new " + OperationArg + " shortly.", "new_call"},
	"tenant_runtime_unavailable":   {"KIFF could not check this call just now. Call again with a new " + OperationArg + " shortly.", "new_call"},
	"key_not_bound_to_agent":       {"This agent's key is not set up for the gateway. Ask the account owner for a key bound to this agent.", "none"},
	"actor_not_key_holder":         {"This agent's key belongs to a different agent. Ask the account owner for a key bound to this agent.", "none"},
	"plan_limit_reached":           {"The account has reached its plan's limit. Ask the account owner.", "none"},
	"ceiling_reached":              {"This account's tafs reached the tasks the owner allows this period. Nothing was sent. Don't retry: stop and tell the owner, who can raise the ceiling.", "none"},
	"plan_not_started":             {"This account hasn't started its trial. Nothing was sent. Don't retry: stop and tell the owner.", "none"},
	"plan_trial_ended":             {"This account's trial ended, and no plan followed it. Nothing was sent. Don't retry: stop and tell the owner.", "none"},
	"permits_unavailable":          {"KIFF could not issue the execution permit this tool requires. Call again with a new " + OperationArg + " shortly; if it persists, ask the account owner.", "new_call"},
	"invalid_permit_request":       {"The tool's connection is not set up for execution permits. Ask the account owner to check the connection.", "none"},
	"permit_args_unsignable":       {"A number in this call's arguments is too long for KIFF to sign exactly (an id of 17 digits or more, say). Nothing was sent. Send that value as text, in quotes, and call again with a new " + OperationArg + ".", "new_call"},
	ReasonUnitMismatch:             {"The call is in another currency or unit than the agent's Card counts. Do not retry it; tell the account owner.", "none"},
	ReasonUnitUnverified:           {"KIFF could not check the call's currency or unit. Do not retry it; tell the account owner.", "none"},
	ReasonAmountUnverified:         {"KIFF couldn't read this call's amount from its resource. Do not retry it; tell the account owner.", "none"},
	"idempotency_key_reuse":        {"This " + OperationArg + " was already used for a different call. Call again with a new " + OperationArg + ".", "new_call"},
	// The owner halted the agent, or its account:
	// nothing of it is sent until they resume it, and nothing asked before
	// the halt is sent after it.
	"halted": {"The owner halted this agent, or the whole account. Nothing was sent, and nothing will be until they resume it. Don't retry: stop and say so.", "none"},
	// A refund refused on what an unasked charge read found: the agent is
	// told nothing of the charge, so no other amount is worth a try.
	ReasonCaseRefused:  {"Don't try other amounts: the owner can see why in KIFF.", "none"},
	"halt_unavailable": {"KIFF couldn't check whether this agent is halted, so nothing was sent. Call again with a new " + OperationArg + " shortly.", "new_call"},
}

// nextStep is the next-step sentence and retry hint for a refusal's
// reasons: the first reason that has one wins.
func nextStep(reasons []string) (string, string) {
	for _, r := range reasons {
		if s, ok := nextSteps[r]; ok {
			return s.text, s.retry
		}
	}
	return "", "new_call"
}

// refusalMessage is the agent-facing text of a refusal: what happened,
// the next step, then apps/api's own explanation. The codes stay in the
// text for support.
func refusalMessage(outcome string, reasons []string, apiMessage string) string {
	msg := "Refused by KIFF (" + outcome
	if len(reasons) > 0 {
		msg += ": " + strings.Join(reasons, ", ")
	}
	msg += "). Nothing was sent to the tool."
	if step, _ := nextStep(reasons); step != "" {
		msg += " Next: " + step
	}
	if apiMessage != "" {
		msg += " KIFF said: " + apiMessage
	}
	return msg
}

// utc is t in UTC. A time read back from Postgres comes in the session's
// time zone, so without it an agent's hold_expires_at would depend on the
// database's setting: the same instant as "…Z" or "…+02:00".
func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// callOf is the Call for an invocation's recorded state.
func callOf(in invocation.Invocation) Call {
	reasons := in.Reasons
	if slices.Contains(reasons, ReasonCaseRefused) {
		// A refund refused on what an unasked charge read found: thune's
		// codes stay on KIFF's record, and the agent gets this one alone.
		reasons = []string{ReasonCaseRefused}
	}
	c := Call{State: string(in.State), Invocation: in.Key, OperationID: in.OperationID,
		Reasons: reasons, ExceptionID: in.ExceptionID, ReviewURL: in.ReviewURL, HoldExpiresAt: utc(in.HoldExpiresAt),
		ConnectionRefusal: in.ConnectionRefusal}
	switch in.State {
	case invocation.StateHeld:
		c.Sent, c.Retry, c.RetryAfterS, c.Why = "no", "same_call", retryHeld, heldWhy(in)
	case invocation.StateDeciding:
		c.Sent, c.Retry, c.RetryAfterS = "no", "same_call", retryDeciding
	case invocation.StateForwarding:
		c.Sent, c.Retry, c.RetryAfterS = "unknown", "same_call", retryForwarding
	case invocation.StateForwarded:
		c.Sent, c.Retry = "yes", "none"
	case invocation.StateUnknown:
		// Never re-sent; the agent checks the tool before a new attempt.
		c.Sent, c.Retry = "unknown", "none"
	case invocation.StateRefused:
		_, c.Retry = nextStep(reasons)
		c.Sent = "no"
	default: // failed
		c.Sent, c.Retry = "no", "new_call"
	}
	return c
}

// withResource names t's resource argument, and where it is, in the
// call state of a result that has one. A result without call state, or a
// tool without a resource argument, is returned unchanged.
func withResource(raw json.RawMessage, t Tool) json.RawMessage {
	if t.ResourceArg == "" {
		return raw
	}
	var m struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	var c Call
	if json.Unmarshal(raw, &m) != nil || m.Meta[MetaKey] == nil || json.Unmarshal(m.Meta[MetaKey], &c) != nil {
		return raw
	}
	c.ResourceArgument, c.ResourcePath = t.ResourceArg, t.resourcePath()
	return withCall(raw, c)
}

// withTrialDraft names, in the call's _meta, the draft whose trial made it
// (kiff/tafs#173). A result without the call's _meta is left as it is.
func withTrialDraft(raw json.RawMessage, draft string) json.RawMessage {
	if draft == "" {
		return raw
	}
	var m struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	var c Call
	if json.Unmarshal(raw, &m) != nil || m.Meta[MetaKey] == nil || json.Unmarshal(m.Meta[MetaKey], &c) != nil {
		return raw
	}
	c.TrialDraft = draft
	return withCall(raw, c)
}

// withCall adds c at _meta[MetaKey], keeping any other _meta keys.
//
// The result's other values stay as the tool wrote them: a forwarded
// tool's result passes through here, and decoding it into Go values would
// turn a large integer id into a float.
func withCall(raw json.RawMessage, c Call) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return raw
	}
	var meta map[string]json.RawMessage
	if json.Unmarshal(m["_meta"], &meta) != nil || meta == nil {
		meta = map[string]json.RawMessage{}
	}
	cb, err := json.Marshal(c)
	if err != nil {
		return raw
	}
	meta[MetaKey] = cb
	mb, err := json.Marshal(meta)
	if err != nil {
		return raw
	}
	m["_meta"] = mb
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

// ReadMetaKey is the one dev.kiff/ key a planque connection may write on
// its own results: whether a page its browser read, or a server's answer, was read with the person's
// session ({"session": "person"|"none"}). The agents runtime reads it to tell
// the person's records from a site's public words.
const ReadMetaKey = "dev.kiff/read"

// forwardedResult is a tool's answer as KIFF keeps and hands it on: every
// dev.kiff/ key removed (withoutKIFFMeta), then ReadMetaKey put back only for
// a planque connection's browser tool for this account (connectionGrant, its
// upstream tool named browse_...) and only in its one exact shape, or for its
// tool on a server that asks no sign-in (Tool.NoSignIn), whose answers are read
// with no session of the person's: "none" alone. Any other
// server's or tool's ReadMetaKey, any other value or extra key, and every
// other dev.kiff/ key stay removed.
func forwardedResult(t Tool, relays []string, tenant string, raw json.RawMessage) json.RawMessage {
	out := withoutKIFFMeta(raw)
	browser := strings.HasPrefix(t.UpstreamTool, "browse_")
	if connectionGrant(t, relays, tenant) == "" || !browser && !t.NoSignIn {
		return out
	}
	session := readSession(raw)
	if session == "" || !browser && session != "none" {
		return out
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(out, &m) != nil || m == nil {
		return out
	}
	meta := map[string]json.RawMessage{}
	if mb, ok := m["_meta"]; ok && json.Unmarshal(mb, &meta) != nil {
		return out
	}
	rb, _ := json.Marshal(map[string]string{"session": session})
	meta[ReadMetaKey] = rb
	mb, _ := json.Marshal(meta)
	m["_meta"] = mb
	b, err := json.Marshal(m)
	if err != nil {
		return out
	}
	return b
}

// readSession is the session raw's _meta[ReadMetaKey] names, "person" or
// "none", or "" for anything else: no _meta, another shape, another word, any
// key beside "session", or a key given twice (the last copy decides, as
// json.Unmarshal reads it, and it must still be exactly one of the two words).
func readSession(raw json.RawMessage) string {
	var r struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	if json.Unmarshal(raw, &r) != nil || r.Meta == nil {
		return ""
	}
	var v map[string]json.RawMessage
	b, ok := r.Meta[ReadMetaKey]
	if !ok || json.Unmarshal(b, &v) != nil || len(v) != 1 {
		return ""
	}
	var session string
	if json.Unmarshal(v["session"], &session) != nil {
		return ""
	}
	if session == "person" || session == "none" {
		return session
	}
	return ""
}

// withoutKIFFMeta removes every dev.kiff/ key from a forwarded tool's
// result _meta, keeping the tool's other keys. dev.kiff/ is the gateway's
// namespace: a client reading _meta[MetaKey] must be able to trust that the
// gateway wrote it, so a tool cannot forge a hold, a refusal or a review
// link there (kiff/kiff-plugins#10). A result with a _meta key is always
// re-encoded, so duplicate keys collapse to the one checked here and a
// client that keeps the first duplicate cannot see a forged copy. A result
// that is not a JSON object, or has no _meta, is returned unchanged.
func withoutKIFFMeta(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return raw
	}
	if _, ok := m["_meta"]; !ok {
		return raw
	}
	var meta map[string]json.RawMessage
	if json.Unmarshal(m["_meta"], &meta) == nil && meta != nil {
		for k := range meta {
			if strings.HasPrefix(k, "dev.kiff/") {
				delete(meta, k)
			}
		}
		if len(meta) == 0 {
			delete(m, "_meta")
		} else {
			b, _ := json.Marshal(meta)
			m["_meta"] = b
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

// kiffResult is a result the gateway writes itself: the text for the
// model and the Call for programs.
func kiffResult(text string, c Call) json.RawMessage {
	return withCall(mcp.TextResult(text, true), c)
}

// maxToolError bounds the tool's error message kept on the record.
const maxToolError = 300

// toolError is the tool's own error message when its result is an error
// (isError), for the record of how the call ended; "" when the
// tool reported success. It reads the result already redacted.
//
// Only an absent, null or false isError is success. Any other value,
// such as the string "true", is an error: a malformed flag is not
// evidence that the call was done.
func toolError(res json.RawMessage) string {
	var flag struct {
		IsError json.RawMessage `json:"isError"`
	}
	if json.Unmarshal(res, &flag) != nil {
		return ""
	}
	switch strings.TrimSpace(string(flag.IsError)) {
	case "", "null", "false":
		return ""
	}
	var r struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	_ = json.Unmarshal(res, &r) // malformed content leaves the generic message
	var parts []string
	for _, c := range r.Content {
		if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
			parts = append(parts, strings.TrimSpace(c.Text))
		}
	}
	return toolErrorText(strings.Join(parts, " "))
}

// connectionRefusal is the connection's code when res is an error the
// connection itself raised before sending anything: isError, and
// structuredContent {"refused_by": "connection", "sent": false, "code": …}
// (planque does this). Only a planque connection's tool for this account is
// read so (connectionGrant): planque writes refused_by itself and strips it
// from any vendor's answer. Relay mode alone isn't planque: an owner may set
// it on any server they connect, whose answer is the vendor's own and can't
// speak for a connection. "" for anything else, a vendor's own error
// included. The code is kept only when it reads as one: lower case letters
// and underscores, at most 40.
func connectionRefusal(t Tool, relays []string, tenant string, res json.RawMessage) string {
	return connectionSaid(t, relays, tenant, res, "false")
}

// connectionStopped is the connection's code when res is an error the connection itself raised part of the way: what came
// before ran (sent true), and nothing after it. It says why, and is never a refusal before anything was sent, so it gives a
// Card nothing back. Read as connectionRefusal is, from the same connections.
func connectionStopped(t Tool, relays []string, tenant string, res json.RawMessage) string {
	return connectionSaid(t, relays, tenant, res, "true")
}

// connectionSaid is the code of an error that the connection raised itself, where it says of what was sent just that.
func connectionSaid(t Tool, relays []string, tenant string, res json.RawMessage, sent string) string {
	if connectionGrant(t, relays, tenant) == "" || toolError(res) == "" {
		return ""
	}
	var r struct {
		Structured struct {
			RefusedBy string          `json:"refused_by"`
			Code      string          `json:"code"`
			Sent      json.RawMessage `json:"sent"`
		} `json:"structuredContent"`
	}
	if json.Unmarshal(res, &r) != nil || r.Structured.RefusedBy != contract.RefusedByConnection || strings.TrimSpace(string(r.Structured.Sent)) != sent {
		return ""
	}
	if !contract.IsConnectionCode(r.Structured.Code) {
		return ""
	}
	return r.Structured.Code
}

// connectionLost is why nobody knows the end of a call, when res is a planque connection's word that it sent it: no answer
// came (contract.CodeAnswerLost), or the app keeps it for its owner's approval there (contract.CodeWaitsAtApp). "" for
// anything else, and for a look by its class (changesNothing): nothing of it is held or asked about, so its taf hears the
// connection's own words, with what the app answered. Read as connectionRefusal is, from the same connections.
func connectionLost(t Tool, class string, relays []string, tenant string, res json.RawMessage) string {
	if changesNothing(class) || connectionGrant(t, relays, tenant) == "" || toolError(res) == "" {
		return ""
	}
	var r struct {
		Structured struct {
			RefusedBy string          `json:"refused_by"`
			Code      string          `json:"code"`
			Sent      json.RawMessage `json:"sent"`
		} `json:"structuredContent"`
	}
	if json.Unmarshal(res, &r) != nil || r.Structured.RefusedBy != contract.RefusedByConnection ||
		strings.TrimSpace(string(r.Structured.Sent)) != `"`+contract.SentUnknown+`"` {
		return ""
	}
	switch r.Structured.Code {
	case contract.CodeAnswerLost:
		return ReasonResponseLost
	case contract.CodeWaitsAtApp:
		return ReasonWaitsAtApp
	}
	return ""
}

// connectionHeld is the connection's code when res says it held the call's
// send and handed it to the person: planque's held_send, with state "handed"
// and the hand it gave the person (heldSendAnswer). Read only from a planque
// connection's tool for this account, as connectionRefusal is. Steps before
// the send may have run (sent true): the send itself is the person's to make,
// so nothing is known to have left or not. "" for anything else, a held send
// that wasn't handed included: that one never leaves, and is a refusal.
func connectionHeld(t Tool, relays []string, tenant string, res json.RawMessage) string {
	code, _ := heldHand(t, relays, tenant, res)
	return code
}

// heldHand is connectionHeld with the hand planque gave the person.
func heldHand(t Tool, relays []string, tenant string, res json.RawMessage) (code, hand string) {
	if connectionGrant(t, relays, tenant) == "" || toolError(res) == "" {
		return "", ""
	}
	var r struct {
		Structured struct {
			RefusedBy string `json:"refused_by"`
			Code      string `json:"code"`
			State     string `json:"state"`
			Hand      string `json:"hand"`
		} `json:"structuredContent"`
	}
	if json.Unmarshal(res, &r) != nil || r.Structured.RefusedBy != "connection" || r.Structured.Code != CodeHeldSend ||
		r.Structured.State != "handed" || !handID(r.Structured.Hand) {
		return "", ""
	}
	return CodeHeldSend, r.Structured.Hand
}

// Ends of a handed send, as planque answers the taf's read of its hand.
const (
	HeldSent     = "sent"
	HeldDeclined = "declined"
	HeldExpired  = "expired"
)

// handEnd is the hand and how it ended when res is a planque connection's
// answer, for this account, to the read of a hand (browse_hand_result):
// not an error, a well-formed hh_ hand, and state sent, declined or
// expired. "" for anything else, a hand still waiting included, and for
// any other tool's answer, so a later planque tool that answers {hand,
// state} never ends a hold.
func handEnd(t Tool, relays []string, tenant string, res json.RawMessage) (hand, end string) {
	if t.UpstreamTool != HandResultTool || connectionGrant(t, relays, tenant) == "" || toolError(res) != "" {
		return "", ""
	}
	var r struct {
		Structured struct {
			Hand  string `json:"hand"`
			State string `json:"state"`
		} `json:"structuredContent"`
	}
	if json.Unmarshal(res, &r) != nil || !handID(r.Structured.Hand) {
		return "", ""
	}
	switch r.Structured.State {
	case HeldSent, HeldDeclined, HeldExpired:
		return r.Structured.Hand, r.Structured.State
	}
	return "", ""
}

// HandResultTool is planque's read of how a hand ended (chrome_hand.go).
const HandResultTool = "browse_hand_result"

// CodeHeldSend is planque's code for a send it held (browser.CodeHeldSend).
const CodeHeldSend = "held_send"

// handID reports whether h reads as planque's hand id: hh_ and at most 64
// letters, digits, _ or -.
func handID(h string) bool {
	rest, ok := strings.CutPrefix(h, "hh_")
	return ok && rest != "" && len(rest) <= 64 && strings.Trim(rest, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") == ""
}

// toolErrorText is msg as kept on the record: one line, at most
// maxToolError characters, never empty.
func toolErrorText(msg string) string {
	msg = strings.Join(strings.Fields(msg), " ")
	if msg == "" {
		return "The tool returned an error."
	}
	if r := []rune(msg); len(r) > maxToolError {
		msg = string(r[:maxToolError-1]) + "…"
	}
	return msg
}

// toolOutcome is what the record says about a delivered call:
// "error" when the tool answered with one, "done" otherwise. Always set,
// so a recorded success is never confused with an outcome not recorded.
func toolOutcome(toolError string) string {
	if toolError != "" {
		return "error"
	}
	return "done"
}

// keptWithoutMedia is the copy of a tool's result KIFF keeps: the same
// result, with every block of content that isn't plainly text replaced by a
// text block saying KIFF doesn't keep it. It fails closed, on an allowlist:
// a block is kept only when it is an object naming each key once, of type
// text, resource_link, or a resource whose contents have no blob
// (keptBlock); an image, audio, any other type, and any element that isn't
// such an object is replaced. content that isn't an array is replaced
// whole, and a copy that can't be written again is the placeholder alone,
// never the tool's raw bytes. replaced says the kept copy differs from the
// answer, so the answer's own content goes to the agent once
// (withContentOf). Its structuredContent keeps its keys, with media
// replaced where it stands (keptStructured). A result that isn't a JSON
// object, or has neither, is kept as it came: it holds no block.
func keptWithoutMedia(raw json.RawMessage) (kept json.RawMessage, replaced bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return raw, false
	}
	content, hasContent := m["content"]
	hasContent = hasContent && string(content) != "null"
	structured, hasStructured := m["structuredContent"]
	hasStructured = hasStructured && string(structured) != "null"
	if !hasContent && !hasStructured {
		return raw, false
	}
	if !uniqueKeys(raw) {
		// A key written twice is read as its last; the bytes kept would
		// still hold the first. Only the re-encoded copy is kept.
		replaced = true
	}
	if hasStructured {
		if sc, changed := keptStructured(structured); changed {
			m["structuredContent"] = sc
			replaced = true
		}
	}
	if !hasContent {
		if !replaced {
			return raw, false
		}
		return reencoded(m), true
	}
	var blocks []json.RawMessage
	if json.Unmarshal(content, &blocks) != nil {
		m["content"] = notKeptContent()
		return reencoded(m), true
	}
	for i, el := range blocks {
		if !keptBlock(el) {
			blocks[i] = notKeptBlock()
			replaced = true
		}
	}
	if !replaced {
		return raw, false
	}
	b, err := json.Marshal(blocks)
	if err != nil {
		b = notKeptContent()
	}
	m["content"] = b
	return reencoded(m), true
}

// keptStructured is a result's structuredContent as KIFF keeps it. Its
// shape is the tool's own (its output schema), so its keys are kept, data
// included: a list's {"object":"list","data":[…]} is an answer, and KIFF's
// own reads (an amount, a unit, a verify, a refusal's outcome) read it.
// What MCP calls media is replaced where it stands by mediaNotKept: an
// object with a blob key, an object whose type is image or audio, and a
// data: URL. It's read in one pass first (plainShape): one that isn't
// JSON, nests deeper than maxBlockDepth, or names a key twice is replaced
// whole, so what's kept never reads two ways. changed says the kept copy
// differs.
func keptStructured(raw json.RawMessage) (kept json.RawMessage, changed bool) {
	if !plainShape(raw) {
		return notKeptStructured(), true
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return notKeptStructured(), true
	}
	v, changed = withoutMedia(v)
	if !changed {
		return raw, false
	}
	b, err := json.Marshal(v)
	if err != nil {
		return notKeptStructured(), true
	}
	return b, true
}

// withoutMedia is v with each media shape in it replaced by mediaNotKept
// (keptStructured): an object with a blob, or that says it's media
// (isMedia), and a data: URL. plainShape bounds how deep it goes.
func withoutMedia(v any) (any, bool) {
	switch x := v.(type) {
	case map[string]any:
		if _, ok := x["blob"]; ok {
			return mediaNotKept, true
		}
		if isMedia(x) {
			return mediaNotKept, true
		}
		changed := false
		for k, el := range x {
			if out, c := withoutMedia(el); c {
				x[k], changed = out, true
			}
		}
		return x, changed
	case []any:
		changed := false
		for i, el := range x {
			if out, c := withoutMedia(el); c {
				x[i], changed = out, true
			}
		}
		return x, changed
	case string:
		if dataURL.MatchString(x) || base64Media(x) {
			return mediaNotKept, true
		}
	}
	return v, false
}

// isMedia says an object says it's media: its type, trimmed and in any case,
// is image, audio or video, or a media-type key (mediaTypeKey) holds a value
// that, the same way, starts image/, audio/ or video/. MCP's media blocks say
// so by type; other tools' objects often by their media type alone, under a
// key spelled their own way.
func isMedia(x map[string]any) bool {
	if kind, ok := x["type"].(string); ok {
		switch strings.ToLower(strings.TrimSpace(kind)) {
		case "image", "audio", "video":
			return true
		}
	}
	for key, val := range x {
		mt, ok := val.(string)
		if !ok || !mediaTypeKey(key) {
			continue
		}
		mt = strings.ToLower(strings.TrimSpace(mt))
		if strings.HasPrefix(mt, "image/") || strings.HasPrefix(mt, "audio/") || strings.HasPrefix(mt, "video/") {
			return true
		}
	}
	return false
}

// mediaTypeKey says a key names a media type in any spelling: in any case,
// with or without _ or -, it reads mimetype, mediatype or contenttype
// (mimeType, mime_type, media_type, Content-Type, contentType…).
func mediaTypeKey(key string) bool {
	k := strings.Map(func(r rune) rune {
		if r == '_' || r == '-' {
			return -1
		}
		return r
	}, strings.ToLower(strings.TrimSpace(key)))
	return k == "mimetype" || k == "mediatype" || k == "contenttype"
}

// base64Sniff is how many characters of a string base64Media decodes: 64
// make 48 bytes, enough for each media signature http.DetectContentType
// reads, but an MP4 whose ftyp box runs past them.
// base64Reach is how far past its leading space it looks for them.
const (
	base64Sniff = 64
	base64Reach = 4 * base64Sniff
)

// base64Media says a string is base64 for media: its first base64Sniff
// base64 characters (either alphabet; spaces and line breaks skipped;
// stopping at padding or at the first character base64 doesn't use),
// decoded, are what http.DetectContentType reads as image/, audio/ or
// video/. Past the leading space it reads at most base64Reach bytes, so
// what follows them costs nothing.
func base64Media(s string) bool {
	s = strings.TrimLeft(s, " \t\r\n")
	var b [base64Sniff]byte
	n := 0
read:
	for i := 0; i < len(s) && i < base64Reach && n < base64Sniff; i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '+', c == '/':
		case c == '-':
			c = '+'
		case c == '_':
			c = '/'
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			continue
		default:
			break read
		}
		b[n] = c
		n++
	}
	n -= n % 4
	if n < 8 {
		return false
	}
	raw, err := base64.RawStdEncoding.DecodeString(string(b[:n]))
	if err != nil {
		return false
	}
	ct := http.DetectContentType(raw)
	return strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "audio/") || strings.HasPrefix(ct, "video/")
}

// dataURL is a data: URL (RFC 2397): the scheme, an optional media type and
// parameters, then the comma. "data: 3 rows" isn't one.
var dataURL = regexp.MustCompile(`(?i)^\s*data:([a-z0-9!#$&^_.+-]+/[a-z0-9!#$&^_.+-]+)?(;[^,]*)?,`)

// notKeptStructured stands in for a structuredContent KIFF can't read one
// way only: an object, so a reader of the tool's fields finds none.
func notKeptStructured() json.RawMessage {
	text, _ := json.Marshal(mediaNotKept)
	return json.RawMessage(`{"not_kept":` + string(text) + `}`)
}

// keptBlock says a content block is kept as it came: an object that names
// each key once (its nested objects too), with no data or blob anywhere in
// it and nested at most maxBlockDepth deep (plainOnce), of type text,
// resource_link, or resource. Anything else, an image or
// audio, a type KIFF doesn't know, or an element that isn't an object, isn't
// kept.
func keptBlock(el json.RawMessage) bool {
	if !plainOnce(el) {
		return false
	}
	var block map[string]json.RawMessage
	if json.Unmarshal(el, &block) != nil || block == nil {
		return false
	}
	var kind string
	if json.Unmarshal(block["type"], &kind) != nil {
		return false
	}
	switch kind {
	case "text", "resource_link":
		return true
	case "resource":
		var res map[string]json.RawMessage
		return json.Unmarshal(block["resource"], &res) == nil && res != nil
	}
	return false
}

// maxBlockDepth is how deep a kept block may nest. A text block has no
// reason to nest at all; past this, it isn't kept.
const maxBlockDepth = 32

// plainOnce reads a block in one pass, token by token, so its cost is its
// length whatever its shape: false when it isn't valid JSON, nests deeper
// than maxBlockDepth, or has an object that names a key twice or has a data
// or blob key (where MCP puts base64) at any depth.
func plainOnce(raw json.RawMessage) bool { return walkOnce(raw, true) }

// plainShape is plainOnce for a structuredContent, whose data and blob keys
// are read where they stand (keptStructured): false when it isn't valid
// JSON, nests deeper than maxBlockDepth, or has an object that names a key
// twice.
func plainShape(raw json.RawMessage) bool { return walkOnce(raw, false) }

// walkOnce is plainOnce and plainShape: refuseMediaKeys refuses a data or
// blob key at any depth.
func walkOnce(raw json.RawMessage, refuseMediaKeys bool) bool {
	type frame struct {
		object  bool
		wantKey bool
		keys    map[string]bool
	}
	var stack []*frame
	d := json.NewDecoder(bytes.NewReader(raw))
	// valueDone: a value ended, so an object around it reads a key next.
	valueDone := func() {
		if n := len(stack); n > 0 && stack[n-1].object {
			stack[n-1].wantKey = true
		}
	}
	for {
		t, err := d.Token()
		if err == io.EOF {
			return len(stack) == 0
		}
		if err != nil {
			return false
		}
		if n := len(stack); n > 0 && stack[n-1].object && stack[n-1].wantKey {
			if t == json.Delim('}') {
				stack = stack[:n-1]
				valueDone()
				continue
			}
			k, ok := t.(string)
			if !ok || (refuseMediaKeys && (k == "data" || k == "blob")) || stack[n-1].keys[k] {
				return false
			}
			stack[n-1].keys[k] = true
			stack[n-1].wantKey = false
			continue
		}
		switch t {
		case json.Delim('{'), json.Delim('['):
			if len(stack) >= maxBlockDepth {
				return false
			}
			f := &frame{object: t == json.Delim('{')}
			if f.object {
				f.wantKey, f.keys = true, map[string]bool{}
			}
			stack = append(stack, f)
			continue
		case json.Delim(']'):
			stack = stack[:len(stack)-1]
		}
		valueDone()
	}
}

func notKeptBlock() json.RawMessage {
	text, _ := json.Marshal(mediaNotKept)
	return json.RawMessage(`{"type":"text","text":` + string(text) + `}`)
}

func notKeptContent() json.RawMessage {
	return json.RawMessage(`[` + string(notKeptBlock()) + `]`)
}

// reencoded is m written again, or, if it can't be, a result of the
// placeholder alone.
func reencoded(m map[string]json.RawMessage) json.RawMessage {
	out, err := json.Marshal(m)
	if err != nil {
		return json.RawMessage(`{"content":` + string(notKeptContent()) + `}`)
	}
	return out
}

// uniqueKeys says a JSON object names each key once at its top level.
func uniqueKeys(raw json.RawMessage) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return false
		}
		k, _ := t.(string)
		if seen[k] {
			return false
		}
		seen[k] = true
		var skip json.RawMessage
		if d.Decode(&skip) != nil {
			return false
		}
	}
	return true
}

// mediaNotKept stands in, in the kept copy, for a block KIFF doesn't keep.
const mediaNotKept = "[The tool answered an image or other media here. KIFF doesn't keep it, so it isn't shown again: call the tool again to see it now.]"

// withContentOf is an answer built from the kept copy, with the tool's own
// content and structuredContent put back: the agent gets every block and
// field the tool answered, once. A structuredContent that can't be read
// one way only (plainShape) isn't put back: KIFF's own reads of this answer
// (an amount, a verify) never read it two ways.
func withContentOf(out, full json.RawMessage) json.RawMessage {
	var m, f map[string]json.RawMessage
	if json.Unmarshal(out, &m) != nil || m == nil || json.Unmarshal(full, &f) != nil || f == nil {
		return out
	}
	put := false
	if c, ok := f["content"]; ok {
		m["content"], put = c, true
	}
	if sc, ok := f["structuredContent"]; ok && plainShape(sc) {
		m["structuredContent"], put = sc, true
	}
	if !put {
		return out
	}
	b, err := json.Marshal(m)
	if err != nil {
		return out
	}
	return b
}
