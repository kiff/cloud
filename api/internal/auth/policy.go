package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/signedroutes"
)

// RoutePolicy is the membership capability table applied at the API's edge
// for people on an account. Each rule maps a route pattern to the
// capability it needs. A read (GET, HEAD) not named needs CapRead; any
// other request not named needs the admin role, so a route added later
// is closed to non-admins until someone decides who may use it.
//
// Handlers keep their own checks (an agent's key, the hold gate, step-up);
// the policy is the floor that makes "the UI may hide controls; the API
// independently refuses" true for every route at once. Account keys are
// not policed here: they carry their own roles and their handlers check
// them. Runtime keys reach only RuntimeKeyRules (DefaultRoutePolicy).
type RoutePolicy struct {
	mux *http.ServeMux
	// keys, when set, is the runtime-key allowlist (RuntimeKeyRules).
	keys *http.ServeMux
	// readOnly is the read-only account key's allowlist
	// (ReadOnlyKeyRules). Unset, that key reaches nothing.
	readOnly *http.ServeMux
	// phones, when set, is the allowlist for a phone's session
	// (PhoneSessionRules); signed, the routes it reaches only with the
	// phone's signature (PhoneSignedRules).
	phones *http.ServeMux
	signed *http.ServeMux
	// approval, the signed routes that grant authority
	// (PhoneApprovalRules): signed by the approval key, once the session
	// has one.
	approval *http.ServeMux
	// approver, the signed routes that a view-only session never calls
	// (PhoneApproverRules).
	approver *http.ServeMux
	// granted, the writes a phone's session makes once each with a live
	// device grant (DeviceGrantRoutes).
	granted *http.ServeMux
	// byBody, the signed routes that grant authority by their body
	// (PhoneApprovalByBodyRules): the device key or an approval counts here,
	// and the handler asks for the approval when the body grants authority.
	byBody *http.ServeMux
	// approvalSoon, the signed routes moving to PhoneApprovalRules
	// (PhoneApprovalSoonRules): either the device key or an approval counts.
	approvalSoon *http.ServeMux
	// window, the approval routes that are routine (PhoneWindowRules):
	// inside an open approval window, the device key signs them.
	window *http.ServeMux
	// mayBeSigned, the routes verified only when they come signed
	// (PhoneMaySignRules); the handler decides when it needs one.
	mayBeSigned *http.ServeMux
	// made records the signed setup calls already made (key and signed
	// message), until they could no longer verify, so none is replayed.
	// In memory unless WithSignedRequests gives it a shared, durable record.
	made SignedRequests
	// windows keeps the approval windows (kiff/tafs#494). Nil: no window
	// is ever open, so every approval route needs the approval key.
	windows WindowStore
	// passkeys and rp check a passkey's assertion for a session that
	// approves with one (ApprovalModePasskey). Nil: such a session approves
	// nothing.
	passkeys PasskeyStore
	rp       RelyingParty
	now      func() time.Time
	// asks closes a computer's ask when its phone sends the asked request
	// with AskHeader, signed by its approval (WithAsks). Nil: no ask closes
	// here.
	asks AskCloser
	// goOn says how a device refused for want of a signature goes on (WithGoOn). Nil: refusals say nothing of it.
	goOn GoOn
}

// AskHeader names, on a phone's signed request, the ask of a computer it
// paired that the request answers (design/add-this-mac.md): the phone sends
// the stored request itself, signed with its approval key.
const AskHeader = "Kiff-Ask"

// AskStatusHeader answers, on a request that named an ask, how it went:
// "done" when the signed request was the one asked, "changed" when the ask
// had ended or an approval didn't sign it (it ran as the phone's own act),
// "other_request" when the ask is open and asked for something else (nothing
// ran), "cancelled", "no_such_ask".
const AskStatusHeader = "Kiff-Ask-Status"

// AskCloser closes a computer's ask (asks.Closer).
type AskCloser interface {
	CloseAsk(ctx context.Context, id, tenant, phone, service, method, path, bodySHA256 string, now time.Time) (string, error)
	// AnswerAsk closes the ask with the request its phone signed, and says when it's another request than the one asked
	// (asks.Closer.AnswerAsk).
	AnswerAsk(ctx context.Context, id, tenant, phone, service, method, path, bodySHA256 string, body []byte, now time.Time) (string, error)
	// Cancelled reports whether ask id, waiting on phone in tenant, was
	// cancelled by its computer.
	Cancelled(ctx context.Context, id, tenant, phone string, now time.Time) (bool, error)
	// TakeAsk takes the ask for an answer about to act (asks.Closer.TakeAsk);
	// ReleaseAsk gives it back when the answer didn't go through.
	TakeAsk(ctx context.Context, id, tenant, phone, service, method, path, bodySHA256 string, now time.Time) (string, error)
	ReleaseAsk(ctx context.Context, id, tenant, phone string, now time.Time) error
	// ActingAsk marks a closed ask as being acted on, and SaidAsk keeps what
	// KIFF's own act came to, by its status (asks.Closer).
	ActingAsk(ctx context.Context, id, service string, slipped bool) (string, error)
	SaidAsk(ctx context.Context, id, tenant string, status int, now time.Time) error
}

// WithAsks closes the asks KIFF's own routes answer, through closer.
func (p *RoutePolicy) WithAsks(closer AskCloser) *RoutePolicy {
	p.asks = closer
	return p
}

// closeAsk closes the ask a phone's request names, once the policy has
// verified the request's signature. Only the approval itself closes one (the
// approval key's signature, or the passkey's assertion, never a window's
// tap): each ask is one act and one signature. It stops a request whose ask
// the computer cancelled, one that isn't what its open ask asked for, and one
// whose ask can't be read; any
// other runs as the phone's own act, signed for what it is. It tells the phone
// how the ask went (AskStatusHeader).
func (p *RoutePolicy) closeAsk(w http.ResponseWriter, r *http.Request, id Identity, with SignedWith) bool {
	ask := r.Header.Get(AskHeader)
	if ask == "" || p.asks == nil {
		return true
	}
	now := time.Now()
	if p.now != nil {
		now = p.now()
	}
	// The computer's Cancel is final: an answer that names a cancelled ask
	// never runs, whatever signed it.
	if cancelled, err := p.asks.Cancelled(r.Context(), ask, id.Tenant, id.DeviceID, now); err != nil || cancelled {
		if err != nil {
			slog.WarnContext(r.Context(), "asks: reading an ask failed", slog.String("err", err.Error()))
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
			return false
		}
		w.Header().Set(AskStatusHeader, "cancelled")
		writeJSON(w, http.StatusConflict, map[string]string{"error": "ask_cancelled",
			"detail": "the computer cancelled this ask: nothing was sent"})
		return false
	}
	if !with.Critical() || with.Window != "" {
		w.Header().Set(AskStatusHeader, "changed")
		return true
	}
	var body []byte
	if r.Body != nil {
		b, err := io.ReadAll(io.LimitReader(r.Body, maxSignedBody+1))
		if err != nil {
			return true
		}
		body = b
		r.Body = io.NopCloser(bytes.NewReader(b))
	}
	sum := sha256.Sum256(body)
	status, err := p.asks.AnswerAsk(r.Context(), ask, id.Tenant, id.DeviceID, "kiff", r.Method, r.URL.RequestURI(), hex.EncodeToString(sum[:]), body, now)
	if err != nil {
		// Not known whether this is what the computer asked for: it doesn't run.
		slog.WarnContext(r.Context(), "asks: closing an ask failed", slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
		return false
	}
	w.Header().Set(AskStatusHeader, status)
	// The cancel landed between the read above and the close: the close
	// and the cancel are one write each on an open ask, so only one wins.
	if status == "cancelled" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "ask_cancelled",
			"detail": "the computer cancelled this ask: nothing was sent"})
		return false
	}
	// One ask, one act: what was signed isn't what the computer asked for, and that ask is still open.
	if status == "other_request" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "ask_other_request",
			"detail": "this isn't the request the computer asked for: nothing was sent, and its ask is still open"})
		return false
	}
	return true
}

// saidTime bounds what an act came to being written. The person's answer never waits on whether it was.
const saidTime = 2 * time.Second

// acting marks the ask that r's signature just closed as being acted on, and keeps the status that r is answered with.
func (p *RoutePolicy) acting(w http.ResponseWriter, r *http.Request) *statusHeld {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), saidTime)
	defer cancel()
	if _, err := p.asks.ActingAsk(ctx, r.Header.Get(AskHeader), "kiff", false); err != nil {
		slog.WarnContext(ctx, "asks: marking an act failed", slog.String("err", err.Error()))
	}
	return &statusHeld{ResponseWriter: w}
}

// sayAsk keeps what the act that answered r's ask came to, for the computer that asked. It changes nothing of r's answer: a
// write that fails is read as unknown.
func (p *RoutePolicy) sayAsk(r *http.Request, id Identity, status int) {
	now := time.Now()
	if p.now != nil {
		now = p.now()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), saidTime)
	defer cancel()
	if err := p.asks.SaidAsk(ctx, r.Header.Get(AskHeader), id.Tenant, status, now); err != nil {
		slog.WarnContext(ctx, "asks: keeping what an act came to failed", slog.String("err", err.Error()))
	}
}

// statusHeld keeps the status a request was answered with.
type statusHeld struct {
	http.ResponseWriter
	status int
}

func (s *statusHeld) WriteHeader(code int) {
	if s.status == 0 && code >= 200 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusHeld) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the writer underneath.
func (s *statusHeld) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// end says the status once the request is over: 200 where the handler wrote nothing, as net/http answers, and 500 where it
// panicked, which goes on.
func (s *statusHeld) end(say func(status int)) {
	if broke := recover(); broke != nil {
		say(http.StatusInternalServerError)
		panic(broke)
	}
	if s.status == 0 {
		s.status = http.StatusOK
	}
	say(s.status)
}

// PhoneApprovalRules are the signed calls that grant authority
// (kiff/tafs#233): issuing or raising a Card, submitting or confirming a
// draft (a phone's draft is confirmed by submitting it, its trial too),
// and resuming. Once a session has an approval key, whose own access
// control requires Face ID or the passcode, these count only with its
// signature, so code that skips the prompt can't grant anything. Every
// other signed call keeps the session's device key: what reads or takes
// authority away may run with no one at the screen.
var PhoneApprovalRules = signedroutes.KIFFs(signedroutes.ByApproval)

// PhoneApprovalByBodyRules are signed routes that grant authority by what
// their body asks: the policy takes the device key's signature or an
// approval (the approval key's, or the passkey's assertion), and the handler
// refuses with critical_key_required a request whose body grants authority
// without an approval. A draft's submit with Cards issues them, so it needs
// the approval; one with no_tools issues nothing and mints a key that holds
// no Card (kiff/agents#91), so Coach can exist before its Cards and the
// fingerprint comes with its first Card. A view-only session makes only that
// first no_tools draft for Setup, and gets no claim secret for it: the device
// that approves nothing never holds what mints a key.
var PhoneApprovalByBodyRules = signedroutes.KIFFs(signedroutes.ByBody)

// ViewOnlyByBodyRules are the routes of PhoneApprovalByBodyRules whose handler
// itself takes a view-only session's request and checks it: a draft's submit
// takes only Setup's first no_tools draft from one (createDraft). Every other
// by-body route, one added later included, refuses a view-only session here.
var ViewOnlyByBodyRules = []string{
	"POST /v1/me/agent-drafts",
}

// PhoneApprovalSoonRules are signed routes moving to PhoneApprovalRules. Until
// they move, KIFF takes either the session's device key, as before, or an
// approval: the approval key's signature, or on a passkey session the
// passkey's assertion. So an app can sign them as approvals before KIFF
// requires it, and SignedWith says which one came. Each is critical when it
// moves: no window covers it.
var PhoneApprovalSoonRules = signedroutes.KIFFs(signedroutes.ByEither)

// PhoneApproverRules are signed routes that only a session which approves something itself may call. The device key signs most of
// them, and that key says which device it is, not that its person was there: on a computer it may lie on a disk. So a view-only
// session, a computer whose phone approves for it among them, is refused, and told where it's done.
var PhoneApproverRules = signedroutes.KIFFs(signedroutes.ByApprover, signedroutes.ByEither)

// PhoneWindowRules are the approval routes that are routine
// (kiff/tafs#494): inside an open approval window, one the phone's
// approval key opened behind its fingerprint within the last minutes, the
// device key signs them, with the window's id in the signed message. Each
// is routine only by its content, which its handler checks with
// SignedWithFrom and refuses with critical_key_required otherwise: "No" to
// "Did this happen?" gives a Card its room back, and issuing a Card is
// routine for a new one and for a reissue that widens nothing, as is a
// draft's confirm: a revision is routine only if every term is the same or
// narrower than the Card in force (mandate.Widens). A draft's submit,
// which can confirm in one step, stays critical.
// The approval routes not listed here (extra room, resume, sharing) are
// critical: the approval key, every time, and a window never counts.
var PhoneWindowRules = []string{
	"POST /v1/me/did-this-happen/{proposal}",
	"POST /v1/me/mandates",
	"POST /v1/me/agent-drafts/{id}/confirm",
}

// PhoneMaySignRules are phone routes that need a signature only for some
// requests, which their handler tells apart: removing another device that
// holds an approval key takes that approval (the approval key's signature,
// for a session held to it), and removing the session's own device takes
// none. Sent signed, the policy verifies it as for an approval route.
var PhoneMaySignRules = signedroutes.KIFFs(signedroutes.BySome)

// PhoneSignedRules are setup calls a phone's session makes only with its
// key's signature over the request (KIFF-Device-Signature):
// starting a taf creates its agent, issues its Cards and mints its
// gateway key. Each one is the owner's act behind Face ID, so a stolen
// token alone makes none of them. A key minted this way is always bound
// to an agent (KeysHandler).
var PhoneSignedRules = signedroutes.KIFFs(signedroutes.ByDevice, signedroutes.ByApprover, signedroutes.ByApproval, signedroutes.ByBody, signedroutes.ByEither)

// maxSignedBody bounds a signed setup call's body, read to verify it.
const maxSignedBody = 1 << 20

// PhoneSessionRules are the only routes a developer session bound to a
// phone's key reaches. Such a session answers held calls only
// with the key's signature; if it could reach anything else, a stolen
// token could mint a credential without that requirement (a keyless
// device session, an API key, an approver grant) and approve with it.
// So it reads its Cards and held calls, answers with
// a signature, revokes a Card, and manages its own sign-in. A route not
// named here is refused, including routes added later.
//
// change-card is an answer: its handler requires the phone's
// kiff.answer.v1 signature, as for approve-once and reject. A held call's
// proposal_id is its receipt's trace_id, so the phone reads the receipt
// of a call it answered; and it lists the drafts waiting for someone who
// may confirm them.
var PhoneSessionRules = []string{
	// KIFF's Card grammar, to draw a Card's form: no account data.
	"GET /v1/contract/card-grammar",
	// The money calls KIFF can't prove, for "Did this happen?".
	"GET /v1/me/did-this-happen",
	// Setup's read Card for a connection's re-ask, as its approve would
	// issue it, with the person's "It only reads" picks: the phone shows its
	// "You said…" lines and signs their digest in the approve. Issues nothing.
	"GET /v1/me/setup-reads/preview",
	// The person's own part of Download my data (the holds they answered,
	// their devices): tafs cloud reads it with the phone's session when they
	// tap, as it reads the calls above.
	"GET /v1/me/export/mine",
	// KIFF's words for a connection's profile, which the phone renders and
	// checks before the owner signs the approval (connection profiles: the owner's approval). It reads
	// nothing of the account and changes nothing.
	"POST /v1/profiles/words",
	// Accepting the account's deletion: the body carries
	// the intent signed by the approval key, behind the screen lock, which
	// the handler verifies; nothing is erased until it finishes.
	"POST /v1/account-deletions",
	// Starting a new taf that waits: one tap, unsigned, sent on with the
	// phone's session. The person signed its Cards already, behind their
	// screen lock; this grants nothing more, and only lets it begin.
	"POST /v1/me/agents/{id}/start",
	// The name a taf's person gave it, sent on with the phone's session as
	// the start is. It grants nothing; a change's card is headed by it.
	"PUT /v1/me/agents/{id}/name",
	"GET /v1/me",
	// Groups and who each agent is shared with, and the person's own
	// access to each agent: the tafs app shows what KIFF says.
	"GET /v1/groups",
	"GET /v1/agents/{id}/grants",
	"GET /v1/me/access",
	// The same of each taf at once, for an app's list of them all.
	"GET /v1/me/shares",
	// The account's agents, each with when it was archived: the apps list
	// a removed taf's leftover connections to clear from it. Read only:
	// adding an agent (POST) stays a signed setup call.
	"GET /v1/me/agents",
	// What one of them may do by its Cards in force, in KIFF's own lines: a taf's Card tab. Read only, of the Cards that its
	// handler shows this person (GET /v1/me/mandates has the same).
	"GET /v1/me/agents/{agent}/card-lines",
	// Reading another person's work, from the app: recorded by KIFF before
	// it grants the read, unsigned as it grants nothing to act. The person
	// whose work it is reads who read it; an admin, the account's reads.
	"POST /v1/oversight/reads",
	"GET /v1/me/oversight-reads",
	"GET /v1/oversight/reads",
	// The account's people, so the app can add one to a group or share
	// an agent with them. Read only: inviting or changing anyone stays on
	// the dashboard.
	"GET /v1/tenant/members",
	// A person's run grant for an agent they may use: no signature, as it
	// adds nothing beyond that use, which KIFF checks, and the app asks
	// for one with every message.
	"POST /v1/me/run-grants",
	"GET /v1/me/mandates",
	"GET /v1/me/mandates/{id}/statement",
	"POST /v1/me/mandates/{id}/revoke",
	"POST /v1/me/mandates/{id}/buying/stop",
	"POST /v1/me/purchases/resume",
	"GET /v1/me/card-exceptions",
	"GET /v1/me/card-exceptions/{id}",
	"POST /v1/me/card-exceptions/{id}/approve-once",
	"POST /v1/me/card-exceptions/{id}/reject",
	"POST /v1/me/card-exceptions/{id}/change-card",
	"POST /v1/me/card-exceptions/{id}/allow-draft",
	"POST /v1/me/agent-drafts/{id}/replay",
	// "Your step": the steps a taf handed to its owner, and the answer,
	// "done" or "skipped", signed with kiff.handoff.v1 by the device key.
	"GET /v1/me/handoffs",
	"GET /v1/me/handoffs/{id}",
	"POST /v1/me/handoffs/{id}/answer",
	"GET /v1/receipts/{trace_id}",
	// Whether this phone signed a request another KIFF service received
	// (kiff/tafs#206): the session forwarded with the signature, never a
	// signature on its own.
	"POST /v1/me/device-signature",
	// What an ask's act came to, said by the service that acted: the phone's
	// session forwarded, with the slip KIFF gave for that one ask.
	"POST /v1/asks/{id}/came-to",
	// A grant for the gateway's two writes of Coach's listed tools, with no new
	// signature, checked against the account's contract now (coach_grant.go).
	"POST /v1/me/coach-grant",
	// What a job's signed yes gave Coach, and the Cards for it: KIFF's own
	// record says both, and the request says neither (draft_coach.go).
	"GET /v1/me/coach-given",
	"POST /v1/me/coach-given/cards",
	// The account's record of every call (kiff/tafs#102): what a taf did,
	// for the app's Activity and Record. Read only.
	"GET /v1/me/activity",
	// A purchase's signed receipt (Thune), for the Record: read only, and
	// the apps check it against the receipt key they pin.
	"GET /v1/me/purchases/{case_id}/receipt",
	// A shop's purchases charged through a merchant account KIFF hasn't
	// seen for it, and the owner's yes to it, signed with the approval key
	// behind the screen lock over the ask's line, which the handler checks.
	"GET /v1/me/purchase-merchants",
	"POST /v1/me/purchase-merchants/{ask}/allow",
	// The account's two meters, counts only.
	"GET /v1/me/usage",
	"GET /v1/me/usage/tasks",
	// The credits its tafs' runs used, and those runs (read only).
	"GET /v1/me/usage/credits",
	"GET /v1/me/usage/credits/runs",
	// The period's credits a day at a time, for its export: only for
	// someone who manages billing (below).
	"GET /v1/me/usage/credits/days",
	// What each channel sells the account now, for the plan screens (read only;
	// a purchase is the store's own signed proof, below).
	"GET /v1/offering",
	// A purchase made in the app through Apple: the transaction is Apple's
	// signed JWS, carrying the account's appAccountToken, so it needs no
	// signature of the phone's. The handler refuses another account's.
	"POST /v1/me/billing/apple/transactions",
	// The same through Google Play: the purchase token is read back from
	// Play, and must carry the account's app_account_token.
	"POST /v1/me/billing/google/purchases",
	// A member asks an admin for a pack, and may withdraw it; neither
	// spends anything. Declining is signed (PhoneSignedRules).
	"GET /v1/me/pack-requests",
	"POST /v1/me/pack-requests",
	"POST /v1/me/pack-requests/{id}/withdraw",
	"GET /v1/me/devices",
	"DELETE /v1/me/devices/{id}",
	// A computer's asks (design/add-this-mac.md): the computer reads its
	// own ask, and its phone reads the asks waiting on it.
	"GET /v1/me/asks",
	"GET /v1/me/asks/{id}",
	"GET /v1/me/passkeys",
	// The person's own code sign-in setting (codesignin): the phone reads it and turns it
	// off (an off only ever removes a way in, and the person is told by email). Turning it
	// on is refused to a device session by the handler: that needs a recent sign-in at kiff.dev.
	"GET /v1/me/sign-in",
	"PUT /v1/me/sign-in",
	// The open approval window, with KIFF's words for the next tap (kiff/tafs#494).
	"GET /v1/me/window",
	"GET /v1/me/agent-drafts",
	"GET /v1/me/agent-drafts/{id}",
	"DELETE /v1/me/agent-drafts/{id}",
	"GET /v1/me/agent-drafts/{id}/trial",
	"DELETE /v1/me/agent-drafts/{id}/trial",
	// A draft that only waits (kiff/tafs#107): going back to an earlier
	// version's Card terms, or drafting a stale one again. Submitting either
	// confirms nothing; the owner confirms with the phone's signature.
	"POST /v1/me/agent-drafts/restore",
	// How a draft would read, written nowhere (batch connections): tafs cloud
	// shows the phone KIFF's lines for the draft the phone then signs.
	"POST /v1/me/agent-drafts/preview",
	"POST /v1/me/agent-drafts/{id}/redraft",
	"POST /v1/me/agent-drafts/{id}/complete",
	"GET /v1/me/alert-targets",
	// The owner's halt: halting is one tap; resuming
	// is signed (PhoneSignedRules); reading shows halting or halted.
	"POST /v1/agents/{id}/halt",
	"POST /v1/halt",
	// Stopping voice calls at the credits only lowers what they can spend:
	// one tap. Letting them go on is signed (PhoneSignedRules).
	"DELETE /v1/me/usage/voice",
	"POST /v1/agents/{id}/resume",
	"POST /v1/resume",
	"GET /v1/agents/{id}/halt",
	"GET /v1/halt",
	// Reporting a payment halts its taf, so it is one tap like a halt.
	"POST /v1/receipts/{trace_id}/report",
	"POST /v1/auth/device/logout",
	// A voice call's session (voice_session.go): view-only, reaching only
	// reads this list already gives the phone, so it adds nothing to what
	// the phone's own token can do.
	"POST /v1/me/sessions/voice",
}

// KeyScope says which runtime keys may use a route in RuntimeKeyRules.
type KeyScope int

const (
	// AnyRuntimeKey: every runtime key, bound to an agent or not.
	AnyRuntimeKey KeyScope = iota + 1
	// AgentKeyOnly: a key bound to an agent; the handler scopes what it
	// reads to that agent.
	AgentKeyOnly
	// UnboundKeyOnly: a runtime key not bound to an agent, such as the
	// key a KIFF Guard runtime connects with.
	UnboundKeyOnly
	// UnboundOrSetupKey: an unbound key, or the setup agent's own key
	// (IsSetup: Coach). Never another agent's key, a taf's included.
	UnboundOrSetupKey
	// SetupKeyOnly: the setup agent's own key (IsSetup: Coach), and no other.
	SetupKeyOnly
)

type keyScopeHandler struct{ s KeyScope }

func (keyScopeHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

// RuntimeKeyRules are the only routes a runtime key reaches. A
// runtime key is any API key without the account roles: an agent's key,
// a gateway key, or a role-less key minted for a runtime. It acts or
// asks; it does not read or change the rest of the account. Before this
// list, keys skipped the route policy entirely, and handlers that only
// checked the tenant served every agent the account's activity (the
// decision stream, evidence, receipts, proof packs, usage), its
// settings (alert targets, billing budget, notification preferences)
// and its people's things (support tickets, wallet), and let it change
// some of them. A route not named here is refused to runtime keys,
// including routes added later. Account keys and people are unaffected.
// ReadOnlyKeyRules are the routes a read-only account key reaches, all
// reads (GET, and HEAD with it). Deny by default: a route not named
// here is refused to it, a GET added later included, even one the
// table would count as CapRead. Adding a route is a decision about what
// the key may read.
var ReadOnlyKeyRules = []string{
	"GET /v1/contract/card-grammar",
	"GET /v1/me",
	"GET /v1/me/activity",
	"GET /v1/me/card-exceptions",
	"GET /v1/me/card-exceptions/{id}",
	"GET /v1/me/mandates",
	"GET /v1/me/mandates/{id}/statement",
	"GET /v1/me/stream",
}

var RuntimeKeyRules = map[string]KeyScope{
	// Who am I, and my own Card.
	"GET /v1/me": AnyRuntimeKey,
	// KIFF's Card grammar: the same bytes for every caller, no account data.
	"GET /v1/contract/card-grammar": AnyRuntimeKey,
	"GET /v1/me/card":               AgentKeyOnly,
	// The kill switches, read by every caller (planque and tafs cloud with
	// their keys); the read has no write.
	"GET /v1/switches": AnyRuntimeKey,
	"GET /v1/me/holds": AgentKeyOnly, // only the agent's own held calls
	// An agent withdraws one of its own held calls when its run is
	// cancelled; the handler checks the call is the agent's.
	"POST /v1/me/holds/{id}/withdraw": AgentKeyOnly,
	// Another run's identical call joins one that waits; it grants nothing.
	"POST /v1/me/holds/{id}/again": AgentKeyOnly,
	// A taf hands a step it may never take to its owner ("Your step"),
	// reads how it stands, and names its read of the vendor after "Done".
	// The handler keeps each to the key's own agent; only a person answers.
	"POST /v1/me/handoffs":            AgentKeyOnly,
	"GET /v1/me/handoffs":             AgentKeyOnly,
	"GET /v1/me/handoffs/{id}":        AgentKeyOnly,
	"POST /v1/me/handoffs/{id}/check": AgentKeyOnly,
	// A taf's runtime archives the key's own agent when the taf is
	// removed, its last act with the key: it only takes authority away,
	// and archiving revokes the key too. It names no agent: the key's is
	// the only one it can reach.
	"POST /v1/agents/self/archive": AgentKeyOnly,
	// A taf's runtime, or Setup's, reports each of its runs that ended
	// having used AI, once, for its credits. The handler keeps it only for
	// the key's own agent, a taf or Setup, and keeps a run's first report.
	"PUT /v1/me/runs/{run}/usage": AgentKeyOnly,
	// The same runtime asks, before each new run, whether one may start:
	// the balance, for the key's own agent, a taf or Setup.
	"GET /v1/me/credits/allowance":       AgentKeyOnly,
	"GET /v1/me/mandates":                AgentKeyOnly, // only Cards the agent holds
	"GET /v1/me/mandates/{id}/statement": AgentKeyOnly,
	// This only consumes a durable trusted outcome for the caller's own
	// operation. The handler never accepts an agent's effect assertion.
	"POST /v1/me/card-effects/{proposal}/reconcile": AgentKeyOnly,
	"POST /v1/me/card-effects/{proposal}/surcharge": AgentKeyOnly,
	// How one of the agent's own pays ended (sending, done, refused,
	// unknown), whether the owner was asked, and whether its money is
	// captured or authorized: no amount, no shop. The handler answers
	// another agent's or account's pay as none.
	"GET /v1/me/pays/{proposal}": AgentKeyOnly,

	// Acting: decisions, events, and the entities a runtime works on.
	"POST /v1/proposals/decide": AnyRuntimeKey,
	// A product's picture for the purchase companion's cards, fetched by
	// KIFF only from a host planque registered for the account's own page
	// and never kept (internal/thumb); tafs cloud passes it through to the
	// app.
	"POST /v1/commerce/thumb": AnyRuntimeKey,
	// What a person may do with an agent: the runtime that runs
	// it asks before a person's run, and at each turn, with the agent's own
	// key. The handler refuses another agent's.
	"POST /v1/agents/{id}/access": AgentKeyOnly,
	// The same, for the key's own agent, without naming it.
	"POST /v1/me/access": AgentKeyOnly,
	// A run's grant, resolved by the agent's runtime with the agent's own
	// key; the handler refuses another agent's grant.
	"POST /v1/me/run-grants/resolve": AgentKeyOnly,
	// A read grant, resolved the same way before the runtime serves another
	// person's work to the reader KIFF recorded.
	"POST /v1/me/read-grants/resolve": AgentKeyOnly,
	// A trial's call through the gateway (kiff/tafs#107): decided for the
	// key's own agent, and nothing recorded.
	"POST /v1/gateway/trial": AgentKeyOnly,
	// A decided purchase's execution, driven by the gateway with the
	// agent's key: each route is bound to the pay's own call, whose id
	// names its case (handlers.PurchaseExec).
	"POST /v1/purchases/{case_id}/lease":       AgentKeyOnly,
	"POST /v1/purchases/{case_id}/card":        AgentKeyOnly,
	"POST /v1/purchases/{case_id}/card-permit": AgentKeyOnly,
	"POST /v1/purchases/{case_id}/pay":         AgentKeyOnly,
	"POST /v1/purchases/{case_id}/submitted":   AgentKeyOnly,
	"POST /v1/purchases/{case_id}/pulled":      AgentKeyOnly,
	"POST /v1/purchases/{case_id}/refused":     AgentKeyOnly,
	"GET /v1/purchases/submitted":              AgentKeyOnly,
	// A draft grants nothing until an owner confirms it, so
	// an agent or runtime may submit one; it cannot confirm it.
	"POST /v1/me/agent-drafts": AnyRuntimeKey,
	// Setup (Coach) asks how the rules its person agreed would stand before it submits them. A preview keeps nothing and grants
	// nothing; it says which rules an agent has already, so no other agent's or runtime's key reads one.
	"POST /v1/me/agent-drafts/preview": SetupKeyOnly,
	// An agent reads its own agent's drafts, to see one confirmed
	// (kiff/tafs#107); the handler refuses anyone else's.
	"GET /v1/me/agent-drafts/{id}": AgentKeyOnly,
	// Setup (Coach) takes back a draft its own key submitted, while nobody has said yes to it: it only takes away. The handler
	// refuses any other draft. No taf submits one, so no taf's key comes here.
	"DELETE /v1/me/agent-drafts/{id}": SetupKeyOnly,
	// A trial of its own draft (kiff/tafs#173): the agent's runtime reads
	// it, and ends it when idle, which only takes authority away. The
	// handler refuses another agent's draft.
	"GET /v1/me/agent-drafts/{id}/trial":    AgentKeyOnly,
	"DELETE /v1/me/agent-drafts/{id}/trial": AgentKeyOnly,
	"POST /v1/events/raw":                   AnyRuntimeKey,
	"GET /v1/entities/":                     AnyRuntimeKey,
	"POST /v1/entities/":                    AnyRuntimeKey,
	"PUT /v1/entities/":                     AnyRuntimeKey,
	"DELETE /v1/entities/":                  AnyRuntimeKey,

	// KIFF Guard: a runtime connects, reports what it observed, and in
	// observe mode saves a draft domain. Activating a draft stays a
	// person's or an account key's act.
	"POST /v1/guard/connect":      UnboundKeyOnly,
	"POST /v1/guard/observations": UnboundKeyOnly,
	"PUT /v1/me/domain/draft":     UnboundOrSetupKey, // Coach's is refused with why (domain_holds_no_taf); only the person activates one
}

// runtimeKeyAllowed reports whether runtime key id may use r.
func (p *RoutePolicy) runtimeKeyAllowed(r *http.Request, id Identity) bool {
	h, pattern := p.keys.Handler(r)
	ks, ok := h.(keyScopeHandler)
	if pattern == "" || !ok {
		return false
	}
	switch ks.s {
	case AnyRuntimeKey:
		return true
	case AgentKeyOnly:
		return id.AgentID != ""
	case UnboundKeyOnly:
		return id.AgentID == ""
	case UnboundOrSetupKey:
		return id.AgentID == "" || IsSetup(id)
	case SetupKeyOnly:
		return IsSetup(id)
	}
	return false
}

// isRuntimeKey reports whether id is an API key without the account
// roles. People and account keys are not, and neither is a connector key
// (the auth middleware already keeps it to its own routes) or a
// read-only account key (Wrap keeps it to reads).
func (id Identity) isRuntimeKey() bool {
	return id.APIKey && id.MemberRole == "" && !id.ManagesAccount() && !id.IsConnector() && !id.ReadOnlyAccountKey()
}

type capHandler struct{ c membership.Capability }

func (capHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

// NewRoutePolicy builds a policy from pattern → capability rules. The
// patterns use http.ServeMux syntax and precedence.
func NewRoutePolicy(rules map[string]membership.Capability) *RoutePolicy {
	mux := http.NewServeMux()
	for pattern, c := range rules {
		mux.Handle(pattern, capHandler{c})
	}
	return &RoutePolicy{mux: mux, made: NewMemorySignedRequests()}
}

// WithSignedRequests keeps the record of signed setup calls in made, so a
// replay is refused after a restart and by every API process.
func (p *RoutePolicy) WithSignedRequests(made SignedRequests) *RoutePolicy {
	p.made = made
	return p
}

// WithClock reads the time from now, for tests of the approval window.
// WithPasskeys checks the passkey assertions of sessions that approve with
// their device's own passkey (the desktop client contract, §2.6), for rp.
func (p *RoutePolicy) WithPasskeys(store PasskeyStore, rp RelyingParty) *RoutePolicy {
	p.passkeys, p.rp = store, rp
	return p
}

func (p *RoutePolicy) WithClock(now func() time.Time) *RoutePolicy {
	p.now = now
	return p
}

// WithWindows keeps the approval windows in windows (kiff/tafs#494), so a
// routine approval route accepts the device key inside an open one.
func (p *RoutePolicy) WithWindows(windows WindowStore) *RoutePolicy {
	p.windows = windows
	return p
}

// Required returns the capability a request needs, and false when no
// rule names it and it is not a read (admin only).
func (p *RoutePolicy) Required(r *http.Request) (membership.Capability, bool) {
	if h, pattern := p.mux.Handler(r); pattern != "" {
		if ch, ok := h.(capHandler); ok {
			return ch.c, true
		}
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return membership.CapRead, true
	}
	return "", false
}

// Wrap refuses a person's request their role does not cover. It must
// run inside the auth middleware, which puts the identity on the context.
func (p *RoutePolicy) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := IdentityFrom(r.Context())
		if err == nil && len(id.DeviceKey) > 0 {
			verified := false
			if p.goOn != nil {
				held := &goOnWriter{ResponseWriter: w}
				method, path, ctx := r.Method, r.URL.Path, r.Context()
				defer held.end(func() string { return p.goOn(ctx, id, method, path, verified) })
				w = held
			}
			with, signed, ok := p.phoneAllowed(w, r, id)
			if !ok {
				return
			}
			if signed {
				verified = true
				r = r.WithContext(WithSignedWith(r.Context(), with))
				if !p.closeAsk(w, r, id, with) {
					return
				}
				if w.Header().Get(AskStatusHeader) == "done" {
					said := p.acting(w, r)
					defer said.end(func(status int) { p.sayAsk(r, id, status) })
					w = said
				}
			}
		}
		if err == nil && id.ReadOnlyAccountKey() {
			// A read-only account key makes the GET and HEAD requests
			// ReadOnlyKeyRules names, and nothing else (deny by default).
			// The method matters: the table names some POSTs CapRead
			// (asking for access, drafting an agent), and this key makes
			// none. The route must still need CapRead, so a listed read
			// the table later names another capability for is refused.
			read := r.Method == http.MethodGet || r.Method == http.MethodHead
			listed := false
			if p.readOnly != nil {
				_, pattern := p.readOnly.Handler(r)
				listed = pattern != ""
			}
			if c, named := p.Required(r); !read || !listed || !named || c != membership.CapRead {
				writeJSON(w, http.StatusForbidden, map[string]string{
					"error":   "read_only_key",
					"message": "this key only reads the account; it changes nothing",
				})
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if err == nil && p.keys != nil && id.isRuntimeKey() {
			if !p.runtimeKeyAllowed(r, id) {
				writeJSON(w, http.StatusForbidden, map[string]string{
					"error":   "runtime_key_forbidden",
					"message": "this key acts for an agent or a runtime; this route is for people and account keys",
				})
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if err != nil || id.MemberRole == "" {
			next.ServeHTTP(w, r)
			return
		}
		c, named := p.Required(r)
		allowed := id.MemberRole == membership.RoleAdmin
		if named {
			allowed = membership.Can(id.MemberRole, c)
		}
		if !allowed {
			body := map[string]string{
				"error":   "role_forbidden",
				"role":    string(id.MemberRole),
				"message": "your role on this account (" + string(id.MemberRole) + ") does not allow this",
			}
			if named {
				body["capability"] = string(c)
			}
			writeJSON(w, http.StatusForbidden, body)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// DefaultRoutePolicy is the table for the API's routes. Every write
// route the API registers is named here; a test in the API's server
// keeps it that way.
func DefaultRoutePolicy() *RoutePolicy {
	p := NewRoutePolicy(DefaultRules)
	p.keys = http.NewServeMux()
	for pattern, s := range RuntimeKeyRules {
		p.keys.Handle(pattern, keyScopeHandler{s})
	}
	p.readOnly = http.NewServeMux()
	for _, pattern := range ReadOnlyKeyRules {
		p.readOnly.Handle(pattern, http.NotFoundHandler())
	}
	p.phones = http.NewServeMux()
	for _, pattern := range PhoneSessionRules {
		p.phones.Handle(pattern, http.NotFoundHandler())
	}
	p.signed = http.NewServeMux()
	for _, pattern := range PhoneSignedRules {
		p.signed.Handle(pattern, http.NotFoundHandler())
	}
	p.approval = http.NewServeMux()
	for _, pattern := range PhoneApprovalRules {
		p.approval.Handle(pattern, http.NotFoundHandler())
	}
	p.approver = http.NewServeMux()
	for _, pattern := range PhoneApproverRules {
		p.approver.Handle(pattern, http.NotFoundHandler())
	}
	p.byBody = http.NewServeMux()
	for _, pattern := range PhoneApprovalByBodyRules {
		p.byBody.Handle(pattern, http.NotFoundHandler())
	}
	p.approvalSoon = http.NewServeMux()
	for _, pattern := range PhoneApprovalSoonRules {
		p.approvalSoon.Handle(pattern, http.NotFoundHandler())
	}
	p.window = http.NewServeMux()
	for _, pattern := range PhoneWindowRules {
		p.window.Handle(pattern, http.NotFoundHandler())
	}
	p.mayBeSigned = http.NewServeMux()
	for _, pattern := range PhoneMaySignRules {
		p.mayBeSigned.Handle(pattern, http.NotFoundHandler())
	}
	p.granted = http.NewServeMux()
	for _, pattern := range DeviceGrantRoutes {
		p.granted.Handle(pattern, http.NotFoundHandler())
	}
	return p
}

// DefaultRules is DefaultRoutePolicy's table.
var DefaultRules = map[string]membership.Capability{
	"PUT /v1/me/mandates/{id}/warnings":       membership.CapGovernance,
	"GET /v1/me/approver-grants":              membership.CapKeysManage,
	"POST /v1/me/approver-grants":             membership.CapKeysManage,
	"POST /v1/me/approver-grants/{id}/revoke": membership.CapKeysManage,
	// This public route authenticates only the dedicated scoped token.
	"POST /v1/approver/holds/{id}/answer": membership.CapHoldsAnswer,
	// Keys: minting one is creating a new principal (admin).
	"POST /v1/keys":        membership.CapKeysManage,
	"PATCH /v1/keys/{id}":  membership.CapKeysManage,
	"DELETE /v1/keys/{id}": membership.CapKeysManage,

	// The kill switches: every member reads them; only operators change one
	// (the operator API).
	"GET /v1/switches": membership.CapPersonal,

	// A person's own things.
	"POST /v1/auth/device/approve":    membership.CapPersonal,
	"POST /v1/auth/device/logout":     membership.CapPersonal,
	"POST /v1/me/sessions/voice":      membership.CapPersonal,
	"POST /v1/me/device/approval-key": membership.CapPersonal,
	"POST /v1/me/device/relink":       membership.CapPersonal,
	"POST /v1/me/window":              membership.CapPersonal,
	"POST /v1/me/window/{id}/renew":   membership.CapPersonal,
	"POST /v1/me/window/{id}/close":   membership.CapPersonal,
	"POST /v1/me/pairings":            membership.CapPersonal,
	"POST /v1/me/passkeys":            membership.CapPersonal,
	// kiff.dev's "Add a passkey": owners and admins only (the handler checks a
	// recent sign-in, and a passkey's approval or an email code on top).
	"POST /v1/me/passkeys/browser/start":      membership.CapKeysManage,
	"POST /v1/me/passkeys/browser":            membership.CapKeysManage,
	"DELETE /v1/account/passkeys/held/{id}":   membership.CapKeysManage,
	"DELETE /v1/me/passkeys/{id}":             membership.CapPersonal,
	"DELETE /v1/me/devices/{id}":              membership.CapPersonal,
	"POST /v1/me/asks":                        membership.CapPersonal,
	"POST /v1/me/asks/{id}/cancel":            membership.CapPersonal,
	"POST /v1/me/asks/{id}/decline":           membership.CapPersonal,
	"POST /v1/me/devices/{id}/lift-ask-pause": membership.CapPersonal,
	"POST /v1/me/wallet/nonce":                membership.CapPersonal,
	"POST /v1/me/wallet/verify":               membership.CapPersonal,
	"DELETE /v1/me/wallet":                    membership.CapPersonal,
	"POST /v1/me/attention/seen":              membership.CapPersonal,
	"POST /v1/me/support/tickets":             membership.CapPersonal,
	"POST /v1/me/support/tickets/{id}/reply":  membership.CapPersonal,

	// Acting from a person's own session.
	"POST /v1/proposals/decide": membership.CapActionsPropose,
	// Its handler answers only an agent's key (kiff/tafs#107).
	"POST /v1/gateway/trial": membership.CapActionsPropose,
	// A purchase's execution answers only an agent's key (above).
	"POST /v1/purchases/{case_id}/lease":       membership.CapActionsPropose,
	"POST /v1/purchases/{case_id}/card":        membership.CapActionsPropose,
	"POST /v1/purchases/{case_id}/card-permit": membership.CapActionsPropose,
	"POST /v1/purchases/{case_id}/pay":         membership.CapActionsPropose,
	"POST /v1/purchases/{case_id}/submitted":   membership.CapActionsPropose,
	"POST /v1/purchases/{case_id}/pulled":      membership.CapActionsPropose,
	"POST /v1/purchases/{case_id}/refused":     membership.CapActionsPropose,
	"GET /v1/purchases/submitted":              membership.CapActionsPropose,
	"POST /v1/events/raw":                      membership.CapActionsPropose,
	"POST /v1/entities/":                       membership.CapActionsPropose,
	"PUT /v1/entities/":                        membership.CapActionsPropose,
	"DELETE /v1/entities/":                     membership.CapActionsPropose,
	"POST /v1/approvals/":                      membership.CapActionsPropose,
	"POST /v1/me/attention/{id}/{action}":      membership.CapHoldsAnswer, // claim, release, resolve a work item

	// Holds. change-card is a Card edit reached from a hold.
	"POST /v1/approvals/{id}/grant":                 membership.CapHoldsAnswer,
	"POST /v1/approvals/{id}/deny":                  membership.CapHoldsAnswer,
	"POST /v1/me/card-exceptions/{id}/approve-once": membership.CapHoldsAnswer,
	// Allowing a shop's new merchant account widens where a Card's
	// purchases may be charged: a Card change, signed with the approval key.
	"POST /v1/me/purchase-merchants/{ask}/allow": membership.CapCardsManage,
	"POST /v1/me/card-exceptions/{id}/reject":    membership.CapHoldsAnswer,
	// "Your step": answering a step handed to the owner is answering for
	// the taf, as a hold is.
	"POST /v1/me/handoffs/{id}/answer":             membership.CapHoldsAnswer,
	"POST /v1/me/card-exceptions/{id}/change-card": membership.CapCardsManage,
	// "Allow this from now on": a draft of the narrowest change, and the
	// replay of the held calls against a draft. Neither changes a Card.
	"POST /v1/me/card-exceptions/{id}/allow-draft": membership.CapCardsManage,
	"POST /v1/me/agent-drafts/{id}/replay":         membership.CapCardsManage,

	// Cards and the agents that hold them.
	"POST /v1/me/mandates":                          membership.CapCardsManage,
	"POST /v1/me/mandates/preview":                  membership.CapCardsManage,
	"POST /v1/me/mandates/{id}/extra-room":          membership.CapCardsManage,
	"POST /v1/me/card-effects/{proposal}/reconcile": membership.CapCardsManage,
	"POST /v1/me/card-effects/{proposal}/surcharge": membership.CapCardsManage,
	// "Did this happen?" (connection profiles): whoever answers held calls answers it.
	"GET /v1/me/did-this-happen":                   membership.CapHoldsAnswer,
	"POST /v1/me/did-this-happen/{proposal}":       membership.CapHoldsAnswer,
	"POST /v1/me/did-this-happen/{proposal}/check": membership.CapHoldsAnswer,
	"POST /v1/me/mandates/{id}/archive":            membership.CapCardsManage,
	"POST /v1/me/mandates/{id}/move":               membership.CapCardsManage,
	"POST /v1/me/mandates/{id}/revoke":             membership.CapCardsManage,
	"POST /v1/me/mandates/{id}/buying/stop":        membership.CapCardsManage,
	"POST /v1/me/purchases/resume":                 membership.CapCardsManage,
	"PUT /v1/me/mandates/{id}/holders":             membership.CapCardsManage,
	"PUT /v1/me/mandates/{id}/title":               membership.CapCardsManage,
	"POST /v1/me/agents":                           membership.CapCardsManage,
	// Groups and sharing. A group's managers change its
	// members too, so those routes check in the handler.
	"POST /v1/groups":                          membership.CapMembersManage,
	"PATCH /v1/groups/{id}":                    membership.CapMembersManage,
	"DELETE /v1/groups/{id}":                   membership.CapMembersManage,
	"PUT /v1/groups/{id}/members/{subject}":    membership.CapPersonal,
	"DELETE /v1/groups/{id}/members/{subject}": membership.CapPersonal,
	"POST /v1/agents/{id}/grants":              membership.CapCardsManage,
	"DELETE /v1/agents/{id}/grants":            membership.CapCardsManage,
	// The permission answer: a person asks about themselves (the handler
	// checks), a runtime about whoever its run is for.
	"POST /v1/agents/{id}/access": membership.CapRead,
	"POST /v1/me/access":          membership.CapRead,
	// A key's route only: the handler refuses a person (internal/thumb).
	"POST /v1/commerce/thumb":        membership.CapRead,
	"POST /v1/me/run-grants":         membership.CapRead,
	"POST /v1/me/run-grants/resolve": membership.CapRead,
	// Reading another person's work: the handler checks the reader
	// oversees the agent, and records the read before granting it.
	"POST /v1/oversight/reads":        membership.CapRead,
	"POST /v1/me/read-grants/resolve": membership.CapRead,
	"GET /v1/me/oversight-reads":      membership.CapRead,
	"GET /v1/oversight/reads":         membership.CapMembersManage,
	"POST /v1/me/agents/{id}/archive": membership.CapCardsManage,
	"POST /v1/me/agents/{id}/start":   membership.CapCardsManage,
	"PUT /v1/me/agents/{id}/name":     membership.CapCardsManage,

	// Domains.
	"PUT /v1/me/domain":                 membership.CapDomainsManage,
	"PUT /v1/me/domain/draft":           membership.CapDomainsManage,
	"DELETE /v1/me/domain/draft":        membership.CapDomainsManage,
	"POST /v1/me/domain/draft/activate": membership.CapDomainsManage,
	"POST /v1/me/domain/validate":       membership.CapDomainsManage,
	"POST /v1/me/domains":               membership.CapDomainsManage,
	"PUT /v1/me/domains/{domain}":       membership.CapDomainsManage,
	"PUT /v1/me/domains/{domain}/mode":  membership.CapDomainsManage,
	"DELETE /v1/me/domains/{domain}":    membership.CapDomainsManage,
	// Where each action's execution permit goes. Set with the
	// gateway contract, by the same people.
	"PUT /v1/me/permit-targets": membership.CapDomainsManage,
	// Planque's connector key checks a person's device signature.
	// The handler serves only a connector key; a person is refused there.
	"POST /v1/devices/verify": membership.CapToolsConnect,
	// A service says what an ask's act came to, once, with the slip its check
	// of the signature gave it: planque by its key, tafs cloud and the gateway
	// by the phone's session they were sent.
	"POST /v1/asks/{id}/came-to": membership.CapToolsConnect,
	// Planque's connector key reads a confirmed draft's approval as its person signed it, to check it itself before it
	// connects what the draft names; the handler serves only a connector key.
	"GET /v1/me/agent-drafts/{id}/approval": membership.CapToolsConnect,
	// planque's connector key registers the hosts a page of the account's
	// run loaded its pictures from; the handler serves only a connector key.
	"POST /v1/commerce/picture-hosts": membership.CapToolsConnect,
	// Planque's connector key finds the Chrome extension it paired by its
	// key; the handler serves only a connector key, and only that device.
	"POST /v1/devices/by-key": membership.CapToolsConnect,
	// planque's connector key holds a hosted browser session's credits
	// before it starts, and checks they cover the sessions in line; the
	// handler serves only a connector key.
	"POST /v1/browser/holds":       membership.CapToolsConnect,
	"POST /v1/browser/holds/check": membership.CapToolsConnect,
	// Another KIFF service asks whether the caller's phone signed a request
	// it received: the gateway, connecting the account's control server
	// (kiff/tafs#206), which only someone who may connect tools does.
	"POST /v1/me/device-signature":  membership.CapToolsConnect,
	"POST /v1/me/coach-grant":       membership.CapToolsConnect,
	"POST /v1/me/coach-given/cards": membership.CapCardsManage,
	// Setup's read Card, on the owner's approval of a connection (kiff/tafs#138).
	"POST /v1/me/setup-reads": membership.CapToolsConnect,
	// Its preview for a re-ask, read by the person approving the connection.
	"GET /v1/me/setup-reads/preview": membership.CapToolsConnect,
	// planque's connector key says a vendor signed a connection out; the
	// handler serves only a connector key.
	"POST /v1/me/connections/signed-out": membership.CapToolsConnect,
	// Connection profiles: anyone on the account may read KIFF's
	// words for a profile; only a connector key, for someone who may
	// connect tools, checks the owner's approval of one.
	"POST /v1/profiles/words":       membership.CapRead,
	"POST /v1/me/profile-approvals": membership.CapToolsConnect,

	// Tools a runtime connects.
	"POST /v1/guard/connect": membership.CapToolsConnect,
	// Connecting an agent is for admins and editors; anyone
	// signed in may decline a request.
	"POST /v1/oauth/consent": membership.CapToolsConnect,
	"POST /v1/oauth/deny":    membership.CapPersonal,
	// Signing in inside the tafs apps: the person's own session.
	"POST /v1/auth/app/approve": membership.CapPersonal,
	// Signing in with a code sent by email: the person's own setting.
	"GET /v1/me/sign-in": membership.CapPersonal,
	"PUT /v1/me/sign-in": membership.CapPersonal,
	// Connect links: admins and editors.
	"POST /v1/me/agents/{id}/connect-links":    membership.CapToolsConnect,
	"POST /v1/oauth/connect-links/{id}/revoke": membership.CapToolsConnect,
	// Device flow and Connections.
	"POST /v1/oauth/device/approve":     membership.CapToolsConnect,
	"POST /v1/oauth/device/deny":        membership.CapPersonal,
	"POST /v1/oauth/grants/{id}/revoke": membership.CapToolsConnect,
	"POST /v1/guard/observations":       membership.CapToolsConnect,

	// Account-wide settings, billing, export, deletion.
	"PUT /v1/me/account-kind":   membership.CapAccountSettings,
	"PUT /v1/me/usage/ceiling":  membership.CapBilling,
	"PUT /v1/me/usage/ai":       membership.CapBilling,
	"PUT /v1/me/usage/limit":    membership.CapBilling,
	"PUT /v1/me/usage/voice":    membership.CapBilling,
	"DELETE /v1/me/usage/voice": membership.CapBilling,
	// Who raised the spend limit or turned voice past the credits, and on which device.
	"GET /v1/me/billing/changes": membership.CapBilling,
	// The period's credits by day, taf and Coach: an export is billing's.
	"GET /v1/me/usage/credits/days": membership.CapBilling,
	"POST /v1/me/billing/checkout":  membership.CapBilling,
	// A Solo tier changed in place on kiff.dev, and what the change would do.
	"GET /v1/me/billing/tier":  membership.CapBilling,
	"POST /v1/me/billing/tier": membership.CapBilling,
	// Packs: bought by the billing admin; asked for by anyone on the
	// account, who alone may withdraw their request (the handler checks).
	"POST /v1/me/billing/apple/transactions":       membership.CapBilling,
	"POST /v1/me/billing/google/purchases":         membership.CapBilling,
	"POST /v1/me/pack-requests":                    membership.CapPersonal,
	"POST /v1/me/pack-requests/{id}/withdraw":      membership.CapPersonal,
	"POST /v1/me/pack-requests/{id}/decline":       membership.CapBilling,
	"PUT /v1/me/time-zone":                         membership.CapAccountSettings,
	"PUT /v1/me/account-name":                      membership.CapAccountSettings,
	"PUT /v1/me/shown-name":                        membership.CapAccountSettings,
	"PUT /v1/me/chat-approvals":                    membership.CapAccountSettings,
	"PUT /v1/me/notification-prefs":                membership.CapAccountSettings,
	"POST /v1/me/alert-targets":                    membership.CapAccountSettings,
	"DELETE /v1/me/alert-targets/{id}":             membership.CapAccountSettings,
	"POST /v1/me/alert-targets/{id}/rotate-secret": membership.CapAccountSettings,
	"POST /v1/me/alert-targets/{id}/enable":        membership.CapAccountSettings,
	// A person submitting a draft confirms it when they may; one who may
	// not leaves it for someone who can.
	"POST /v1/me/agent-drafts": membership.CapRead,
	// Drafts that only wait (kiff/tafs#107); confirming them is cards.manage.
	"POST /v1/me/agent-drafts/restore":      membership.CapRead,
	"POST /v1/me/agent-drafts/preview":      membership.CapRead,
	"POST /v1/me/agent-drafts/{id}/redraft": membership.CapRead,
	// Agent keys only (RuntimeKeyRules); a person's session is refused by
	// the handler, which needs a key bound to an agent.
	"POST /v1/me/holds/{id}/withdraw":        membership.CapRead,
	"POST /v1/me/holds/{id}/again":           membership.CapRead,
	"POST /v1/me/handoffs":                   membership.CapRead,
	"POST /v1/me/handoffs/{id}/check":        membership.CapRead,
	"PUT /v1/me/runs/{run}/usage":            membership.CapRead,
	"GET /v1/me/credits/allowance":           membership.CapRead,
	"POST /v1/agents/self/archive":           membership.CapRead,
	"POST /v1/me/agent-drafts/{id}/confirm":  membership.CapCardsManage,
	"POST /v1/me/agent-drafts/{id}/complete": membership.CapCardsManage,
	// The owner's halt and resume.
	"POST /v1/agents/{id}/halt":   membership.CapCardsManage,
	"POST /v1/halt":               membership.CapCardsManage,
	"POST /v1/agents/{id}/resume": membership.CapCardsManage,
	"POST /v1/resume":             membership.CapCardsManage,
	// Reporting a payment halts its taf: the halt's capability.
	"POST /v1/receipts/{trace_id}/report":   membership.CapCardsManage,
	"DELETE /v1/me/agent-drafts/{id}":       membership.CapCardsManage,
	"DELETE /v1/me/agent-drafts/{id}/trial": membership.CapCardsManage,
	// This public route authenticates only the draft's claim secret.
	"POST /v1/agent-drafts/{id}/claim": membership.CapRead,
	"POST /v1/me/billing-portal":       membership.CapBilling,
	"PUT /v1/me/billing-budget":        membership.CapBilling,
	"GET /v1/me/export":                membership.CapExport,
	// A person's own part of Download my data: only what's theirs.
	"GET /v1/me/export/mine": membership.CapPersonal,
	"POST /v1/me/delete":     membership.CapDelete,
	// Erasing the taf's words about one call (what a customer may have
	// written): the account's admins, as for deleting the account.
	"DELETE /v1/me/calls/{proposal_id}/words": membership.CapDelete,
	"POST /v1/account-deletions":              membership.CapDelete,
	// This public route authenticates only the deletion's signed intent,
	// which KIFF accepted from the phone (account deletion). It is registered
	// outside the session mux and the handler reads no identity: this entry
	// only names it for the route checks, it authorizes nothing.
	"POST /v1/account-deletions/finish": membership.CapRead,
	// These public routes authenticate only a voice call's hold key, which
	// tafs cloud keeps; no session reaches them.
	"POST /v1/voice/holds/{id}/open":   membership.CapRead,
	"POST /v1/voice/holds/{id}/check":  membership.CapRead,
	"POST /v1/voice/holds/{id}/settle": membership.CapRead,
	"POST /v1/voice/holds/{id}/extend": membership.CapRead,
	// This public route authenticates only a browser session's hold key,
	// which planque keeps; no session reaches it.
	"POST /v1/browser/holds/{id}/settle": membership.CapRead,
	"POST /v1/account-deletions/status":  membership.CapRead,
	// This public route authenticates only the token in a dashboard
	// deletion's emailed restore link; no session reaches it, and it makes
	// none.
	"POST /v1/account-deletions/restore": membership.CapRead,

	// People and policy.
	"POST /v1/tenant/invites":                      membership.CapMembersManage,
	"POST /v1/tenant/invites/{id}/revoke":          membership.CapMembersManage,
	"PUT /v1/tenant/members/{subject}/role":        membership.CapMembersManage,
	"POST /v1/tenant/members/{subject}/suspend":    membership.CapMembersManage,
	"POST /v1/tenant/members/{subject}/reactivate": membership.CapMembersManage,
	"POST /v1/tenant/members/{subject}/remove":     membership.CapMembersManage,
	"POST /v1/tenant/leave":                        membership.CapPersonal,
	"PUT /v1/tenant/governance":                    membership.CapGovernance,
	"GET /v1/tenant/audit":                         membership.CapMembersManage,

	// The operator console checks its own allow-list per request (and the
	// web's RequireOperator checks it before that); the policy lets the
	// request reach that check on purpose. Neither replaces the other.
	"POST /v1/ops/": membership.CapPersonal,
}

// phoneMux is the phone allowlist; a policy built without one refuses
// every route to a phone's session.
func (p *RoutePolicy) phoneMux() *http.ServeMux {
	if p.phones == nil {
		return http.NewServeMux()
	}
	return p.phones
}

// phoneAllowed applies a phone's session's limits: its own routes,
// and the setup calls only with its key's signature. Anything else is
// refused. It writes the refusal and reports false; signed says the
// request is a setup call whose signature it verified.
func (p *RoutePolicy) phoneAllowed(w http.ResponseWriter, r *http.Request, id Identity) (with SignedWith, signed, ok bool) {
	if p.signed != nil {
		if _, pattern := p.signed.Handler(r); pattern != "" {
			// A session that approves nothing (the desktop client contract, §2.6): no
			// approval route, none that wants a session which approves
			// (PhoneApproverRules), and no signature that stands for an approval (a
			// window's tap, or one signature over two requests), whatever key
			// made it. A route that grants authority by its body is refused too,
			// unless its handler takes a view-only session's request itself
			// (ViewOnlyByBodyRules): a draft's submit takes Setup's first no_tools
			// draft, which issues no Card, and answers it with no claim secret
			// (createDraft).
			header := r.Header.Get(DeviceSignatureHeader)
			if id.ViewOnly() && (p.approvalRoute(r) || p.approverRoute(r) || p.byBodyRoute(r) && !slices.Contains(ViewOnlyByBodyRules, p.byBodyPattern(r)) ||
				signatureWindowNamed(header) || SignedTogether(header)) {
				writeJSON(w, http.StatusForbidden, ViewOnlyRefusal())
				return SignedWith{}, true, false
			}
			// A software-key computer approves only with its security key's
			// fresh assertion: its device key never names a window or signs
			// two requests as one.
			if id.SoftwareKeyPasskey() && (signatureWindowNamed(header) || SignedTogether(header)) {
				writeJSON(w, http.StatusForbidden, softwareKeyRefusal())
				return SignedWith{}, true, false
			}
			// A session that approves with its device's own passkey: what grants
			// authority counts only with that passkey's assertion, never a window
			// or its device key; the rest is signed by the device key as usual.
			if id.ApprovalMode == ApprovalModePasskey && p.approvalRoute(r) {
				with, ok := p.verifyPasskey(w, r, id)
				return with, true, ok
			}
			// A route moving to the approval routes, or one that grants authority by
			// its body: an approval counts (the passkey's assertion, or the approval
			// key's signature), and so does the device key. For a route by its body,
			// the handler then asks for the approval when the body grants authority.
			if p.approvalSoonRoute(r) || p.byBodyRoute(r) {
				if id.ApprovalMode == ApprovalModePasskey && r.Header.Get(PasskeyAssertionHeader) != "" {
					with, ok := p.verifyPasskey(w, r, id)
					return with, true, ok
				}
				with, ok := p.verifyEither(w, r, id)
				return with, true, ok
			}
			with, ok := p.verifySigned(w, r, id, p.grantsAuthority(r, id))
			return with, true, ok
		}
	}
	if p.mayBeSigned != nil && !id.ViewOnly() {
		if _, pattern := p.mayBeSigned.Handler(r); pattern != "" {
			switch {
			case id.ApprovalMode == ApprovalModePasskey && r.Header.Get(PasskeyAssertionHeader) != "":
				with, ok := p.verifyPasskey(w, r, id)
				return with, true, ok
			case r.Header.Get(DeviceSignatureHeader) != "":
				with, ok := p.verifySigned(w, r, id, id.HeldToApprovalKey())
				return with, true, ok
			}
		}
	}
	// A write another KIFF service makes for the phone, with the grant its
	// signed request earned (kiff/tafs#206).
	if p.granted != nil && r.Header.Get(DeviceGrantHeader) != "" {
		if _, pattern := p.granted.Handler(r); pattern != "" {
			// A coach grant admits only the body it was issued for (coach_grant.go).
			if strings.HasPrefix(strings.TrimSpace(r.Header.Get(DeviceGrantHeader)), CoachGrantPrefix) {
				return SignedWith{}, false, p.useCoachGrant(w, r, id, pattern)
			}
			return SignedWith{}, false, p.useGrant(w, r, id, pattern)
		}
	}
	if _, pattern := p.phoneMux().Handler(r); pattern == "" {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error":   "phone_session_forbidden",
			"message": "a phone's session reads Cards and held calls and answers with its key's signature; do this in KIFF",
		})
		return SignedWith{}, false, false
	}
	return SignedWith{}, false, true
}

// routine reports whether the request's route is routine (PhoneWindowRules):
// inside an open approval window, the device key signs it.
func (p *RoutePolicy) routine(r *http.Request) bool {
	if p.window == nil {
		return false
	}
	_, pattern := p.window.Handler(r)
	return pattern != ""
}

// grantsAuthority reports whether the request must be signed by the
// session's approval key: a call that grants authority
// (PhoneApprovalRules), from a session held to it (kiff/tafs#233). Only a
// session from before approval modes with no approval key isn't: it signs
// with its device key, as it always has.
func (p *RoutePolicy) grantsAuthority(r *http.Request, id Identity) bool {
	return id.HeldToApprovalKey() && p.approvalRoute(r)
}

// approvalRoute reports whether the request's route grants authority
// (PhoneApprovalRules).
func (p *RoutePolicy) approvalRoute(r *http.Request) bool {
	if p.approval == nil {
		return false
	}
	_, pattern := p.approval.Handler(r)
	return pattern != ""
}

// approverRoute reports whether the request's route is only for a session
// that approves something itself (PhoneApproverRules).
func (p *RoutePolicy) approverRoute(r *http.Request) bool {
	if p.approver == nil {
		return false
	}
	_, pattern := p.approver.Handler(r)
	return pattern != ""
}

// byBodyRoute reports whether the request's route grants authority by its
// body (PhoneApprovalByBodyRules).
func (p *RoutePolicy) byBodyRoute(r *http.Request) bool {
	return p.byBodyPattern(r) != ""
}

// byBodyPattern is the PhoneApprovalByBodyRules pattern the request's route
// matches, or "".
func (p *RoutePolicy) byBodyPattern(r *http.Request) string {
	if p.byBody == nil {
		return ""
	}
	_, pattern := p.byBody.Handler(r)
	return pattern
}

// approvalSoonRoute reports whether the request's route is moving to the
// approval routes (PhoneApprovalSoonRules).
func (p *RoutePolicy) approvalSoonRoute(r *http.Request) bool {
	if p.approvalSoon == nil {
		return false
	}
	_, pattern := p.approvalSoon.Handler(r)
	return pattern != ""
}

// verifyEither is verifySigned for a route moving to the approval routes: the
// approval key's signature when it is the one that signed (KeyCritical),
// else the device key's, as before. Which key signed is told by the signature
// itself, never by a header the client sets. One signature over two requests
// is checked as verifySigned checks it. A signature naming an approval window,
// from a session with an approval key, is refused: these routes are critical
// when they move, so no window covers them, and a window tap would otherwise
// pass as a device-key change. The app then signs again with the approval key.
func (p *RoutePolicy) verifyEither(w http.ResponseWriter, r *http.Request, id Identity) (SignedWith, bool) {
	header := r.Header.Get(DeviceSignatureHeader)
	if len(id.ApprovalKey) > 0 && signatureWindowNamed(header) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "critical_key_required",
			"message": "this gives someone authority: an approval window doesn't cover it. Sign it with the phone's approval key, behind its fingerprint"})
		return SignedWith{}, false
	}
	if len(id.ApprovalKey) == 0 || SignedTogether(header) || signatureWindowNamed(header) {
		return p.verifySigned(w, r, id, false)
	}
	var body []byte
	if r.Body != nil {
		b, err := io.ReadAll(io.LimitReader(r.Body, maxSignedBody+1))
		if err != nil || len(b) > maxSignedBody {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request too large to sign"})
			return SignedWith{}, false
		}
		body = b
		r.Body = io.NopCloser(bytes.NewReader(b))
	}
	now := time.Now()
	if p.now != nil {
		now = p.now()
	}
	_, _, err := VerifyRequestWindow(id.ApprovalKey, id.Tenant, r.Method, r.URL.RequestURI(), body, header, now)
	return p.verifySigned(w, r, id, err == nil)
}

// verifySigned checks a setup call's KIFF-Device-Signature over the
// tenant, method, path and query, and body, and refuses a signature it
// has already accepted. The body is read and put back for the handler.
// With approval, the signature must be the approval key's, unless the
// route is routine and the phone signed inside an open approval window
// (kiff/tafs#494): then the device key's, with the window's id in the
// signed message, and the window restarts. It returns which key signed.
func (p *RoutePolicy) verifySigned(w http.ResponseWriter, r *http.Request, id Identity, approval bool) (SignedWith, bool) {
	var body []byte
	if r.Body != nil {
		b, err := io.ReadAll(io.LimitReader(r.Body, maxSignedBody+1))
		if err != nil || len(b) > maxSignedBody {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request too large to sign"})
			return SignedWith{}, false
		}
		body = b
		r.Body = io.NopCloser(bytes.NewReader(b))
	}
	now := time.Now()
	if p.now != nil {
		now = p.now()
	}
	header := r.Header.Get(DeviceSignatureHeader)
	key, with := id.DeviceKey, SignedWith{Key: KeyDevice}
	if approval {
		key, with = id.ApprovalKey, SignedWith{Key: KeyCritical}
	}
	// Signed inside a window, on a routine route: the device key, and the
	// window must be open for this phone. On a critical route the window
	// counts for nothing: the approval key must have signed.
	// One signature over two requests (kiff.requests.v1) is the approval
	// key's, whatever the route: it carries another service's request too.
	if SignedTogether(header) {
		key, with = id.ApprovalKey, SignedWith{Key: KeyCritical}
	}
	inWindow := approval && signatureWindowNamed(header) && p.routine(r)
	if inWindow {
		if p.windows == nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "critical_key_required",
				"message": "no approval window is open here: sign it with the phone's approval key, behind its fingerprint"})
			return SignedWith{}, false
		}
		key, with = id.DeviceKey, SignedWith{Key: KeyDevice}
	}
	replayID, named, err := VerifyRequestWindow(key, id.Tenant, r.Method, r.URL.RequestURI(), body, header, now)
	switch {
	case errors.Is(err, ErrAnswerSignedAt):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "signed_at_out_of_range",
			"message": "the signature's time must be RFC 3339, within 5 minutes of KIFF's clock"})
		return SignedWith{}, false
	case err != nil && approval && named != "" || err != nil && approval && signatureWindowNamed(header):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "critical_key_required",
			"message": "this widens what a taf may do, or gives authority back: an approval window doesn't cover it. Sign it with the phone's approval key, behind its fingerprint"})
		return SignedWith{}, false
	case err != nil && approval:
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "approval_key_required",
			"message": "this grants authority: sign it with the phone's approval key, behind Face ID"})
		return SignedWith{}, false
	case err != nil:
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "signature_required",
			"message": "from a phone, this needs " + DeviceSignatureHeader + " over the request: kiff.request.v1, tenant, method, path, sha256 of the body, signed_at"})
		return SignedWith{}, false
	}
	if inWindow {
		open, err := p.windows.OpenFor(r.Context(), id.DeviceID, now)
		if err != nil && !errors.Is(err, ErrWindowNotFound) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "signature_check_unavailable",
				"message": "KIFF couldn't read the approval window; sign it again and retry"})
			return SignedWith{}, false
		}
		// The window counts only for the session that opened it, and only while
		// what opened it is still that session's approval authority
		// (WindowOpenedByApprover): its approval key, or its device's own
		// passkey. A new enrolment, a re-link, or removing the passkey ends it.
		if err != nil || open.ID != named || open.Tenant != id.Tenant || open.Subject != id.Subject || !WindowOpenedByApprover(r.Context(), p.passkeys, open, id.DeviceSessionID, id.ApprovalKey, id.ApprovalMode) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "window_required",
				"message": "the approval window this was signed in isn't open: open one with the phone's approval key, behind its fingerprint, and sign it again"})
			return SignedWith{}, false
		}
		with.Window, with.WindowAgent = open.ID, open.Agent
	}
	// The same request, signed by the same key, is used once, however its
	// signature is encoded. Its signed_at is within MaxAnswerSkew of now, so
	// it can't verify after now + 2*MaxAnswerSkew.
	fresh, err := p.made.Use(r.Context(), replayID, now, now.Add(2*MaxAnswerSkew))
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "signature_check_unavailable",
			"message": "KIFF couldn't check this signed request; sign it again and retry"})
		return SignedWith{}, false
	}
	if !fresh {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "signature_replayed",
			"message": "this signed request was already made; sign it again to repeat it"})
		return SignedWith{}, false
	}
	// A routine approval inside the window is a use: the window slides to
	// WindowIdle from now (ApprovalWindow.Slid). Only after the signature is
	// fresh, so a replay never keeps a window open. A slide that can't be
	// written leaves the approval as it is: the window then ends sooner.
	if with.Window != "" {
		if _, err := p.windows.Slide(r.Context(), with.Window, now); err != nil {
			slog.WarnContext(r.Context(), "window: sliding failed", slog.String("err", err.Error()))
		}
	}
	sum := sha256.Sum256(body)
	if pair, ok := PairOf(id, r.Method, r.URL.RequestURI(), hex.EncodeToString(sum[:]), header); ok {
		with.Pair = &pair
	}
	return with, true
}

// verifyPasskey checks a request's PasskeyAssertionHeader for a session that
// approves with its device's own passkey (VerifyRequestPasskey) and refuses
// an approval it has already accepted, as verifySigned does for a key's
// signature. The body is read and put back for the handler.
func (p *RoutePolicy) verifyPasskey(w http.ResponseWriter, r *http.Request, id Identity) (SignedWith, bool) {
	header := r.Header.Get(PasskeyAssertionHeader)
	if header == "" || p.passkeys == nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "passkey_required",
			"message": "this grants authority: approve it with this computer's passkey (" + PasskeyAssertionHeader + "), behind Windows Hello"})
		return SignedWith{}, false
	}
	var body []byte
	if r.Body != nil {
		b, err := io.ReadAll(io.LimitReader(r.Body, maxSignedBody+1))
		if err != nil || len(b) > maxSignedBody {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request too large to sign"})
			return SignedWith{}, false
		}
		body = b
		r.Body = io.NopCloser(bytes.NewReader(b))
	}
	now := time.Now()
	if p.now != nil {
		now = p.now()
	}
	sum := sha256.Sum256(body)
	ok, replayID, err := VerifyRequestPasskey(r.Context(), p.passkeys, p.rp, id, r.Method, r.URL.RequestURI(), hex.EncodeToString(sum[:]), header, now)
	switch {
	case errors.Is(err, ErrAnswerSignedAt):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "signed_at_out_of_range",
			"message": "the assertion's t= must be RFC 3339, within 5 minutes of KIFF's clock"})
		return SignedWith{}, false
	case errors.Is(err, ErrPasskeySynced):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "passkey_synced",
			"message": "this computer's own passkey must stay on it: a synced passkey (BE or BS) isn't this computer"})
		return SignedWith{}, false
	case errors.Is(err, ErrPasskeyDevice):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "passkey_not_this_device",
			"message": "this passkey was registered with another device: approve with this computer's own passkey"})
		return SignedWith{}, false
	case errors.Is(err, ErrAssertionUser):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "user_verification_required",
			"message": "the assertion has no user verification (UV): Windows Hello must verify the person"})
		return SignedWith{}, false
	case err != nil:
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "passkey_invalid",
			"message": "the passkey's assertion doesn't approve this request: its challenge is base64url(sha256(kiff.request.v1)) with t= as signed_at"})
		return SignedWith{}, false
	}
	fresh, err := p.made.Use(r.Context(), replayID, now, now.Add(2*MaxAnswerSkew))
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "signature_check_unavailable",
			"message": "KIFF couldn't check this approval; approve it again and retry"})
		return SignedWith{}, false
	}
	if !fresh {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "signature_replayed",
			"message": "this approval was already used; approve it again to repeat it"})
		return SignedWith{}, false
	}
	with := SignedWith{Key: KeyCritical, Passkey: ok.Key.PublicKey, Assertion: passkeyHeaderAssertion(header)}
	if pair, ok := PairOf(id, r.Method, r.URL.RequestURI(), hex.EncodeToString(sum[:]), header); ok {
		with.Pair = &pair
	}
	return with, true
}

// signatureWindowNamed reports whether a DeviceSignatureHeader names a
// window (a v2 signature).
func signatureWindowNamed(header string) bool { return SignatureWindow(header) != "" }
