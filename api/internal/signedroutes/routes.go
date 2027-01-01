// Package signedroutes is the one place that says which requests want a person's signature, what each is signed with, and what a
// computer that can't sign may do about it. The route policy (auth) and a computer's asks (asks) both read it.
package signedroutes

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// The services whose routes want a person's signature.
const (
	ServiceKIFF = "kiff"
	ServiceTafs = "tafs"
	// ServiceGateway is KIFF's gateway, where the account's tools connect.
	ServiceGateway = "gateway"
	// ServicePlanque is planque, where a Coach connection is approved.
	ServicePlanque = "planque"
)

// SignedBy is what a route's signature is made with.
type SignedBy int

const (
	// ByDevice: the session's device key, whatever keeps it. On a computer it may lie on a disk and ask nobody, so it says which
	// device sent the request and never that its person was there. Only for what is plain, or takes something away.
	ByDevice SignedBy = iota + 1
	// ByApprover: the device key, and only of a session that approves something itself: one with an approval key or a passkey, or
	// a phone from before approval modes. For what lets more be spent, lets data or authority out, can't be undone, or changes who
	// may act. It still doesn't prove that the person was there: the approval's own signature will, once every app sends it.
	ByApprover
	// ByApproval: the approval key or the device's passkey, behind the fingerprint. It grants authority.
	ByApproval
	// ByBody: the device key, or an approval where the body grants authority, which the handler tells (createDraft).
	ByBody
	// ByEither: the device key of a session that approves something itself, as ByApprover, or an approval already: the route is
	// moving to ByApproval.
	ByEither
	// BySome: a signature for some requests only, which the handler tells apart.
	BySome
	// ByHandler: the route's own handler checks the signature, and the policy asks for none. planque's too, which checks the
	// phone through KIFF's device verify.
	ByHandler
	// ByCheck: another service's route, which has KIFF check the signature (POST /v1/me/device-signature).
	ByCheck
)

// AskWord is what a computer that can't sign may do about a route.
type AskWord struct {
	may int
	// Drawn, on a route that may be asked for, is the act a phone's app has to say it draws (says=<act> on its reads) before a
	// computer asks it: a phone people have today gets no request it can't show. "" for an act every phone that's asked draws.
	Drawn string
	// DrawnTrial is the same for the request whose body has it done as a trial (asks.AsTrial), which is another act on the same
	// route. "" where the route has no trial.
	DrawnTrial string
	// Rests, where it's not 0, is an act of one thing at a time: only one ask of it is open, whichever computer asks, and after one
	// that was declined, taken back or ran out, the same isn't asked for again from that computer for so long. KIFF holds both.
	Rests time.Duration
}

var (
	// AskOwn: the computer's own device key signs it, so nobody is asked.
	AskOwn = AskWord{may: 1}
	// AskYes: it may ask its person's phone for it.
	AskYes = AskWord{may: 2}
	// AskNever: no ask may name it. A compromised computer must not get its phone to add a computer, a key or a person,
	// change how anyone signs in, release the account's data, delete the account, or lift its own pause.
	AskNever = AskWord{may: 3}
)

// AskOnceDrawn is AskYes for a phone whose app says that it draws act.
func AskOnceDrawn(act string) AskWord { return AskWord{may: AskYes.may, Drawn: act} }

// OrTrial is the word on a route whose body may have it done as a trial, which a phone's app says that it draws by act.
func (a AskWord) OrTrial(act string) AskWord {
	a.DrawnTrial = act
	return a
}

// DrawnFor is the act a phone's app has to say it draws before it's asked for this request, a trial or not, or "".
func (a AskWord) DrawnFor(trial bool) string {
	if trial && a.DrawnTrial != "" {
		return a.DrawnTrial
	}
	return a.Drawn
}

// Resting is the word with Rests.
func (a AskWord) Resting(d time.Duration) AskWord {
	a.Rests = d
	return a
}

// Is reports whether the two words let a computer do the same, whatever a phone has to draw first.
func (a AskWord) Is(b AskWord) bool { return a.may == b.may }

// Route is a route that wants a person's signature, and what a computer may do about it.
type Route struct {
	Service string
	Pattern string
	By      SignedBy
	Ask     AskWord
}

// All is every route that wants a signature. Each says in its own line what it's signed with and what a computer may
// do about it: a row with no word doesn't build. What the policy demands and what an ask may name are both worked out from
// here, so neither is kept by hand beside it.
//
// A new route is AskNever until somebody decides that a computer may ask for it, and the tests name every AskYes and every
// AskNever there is, so that a word that changes is read by somebody.
var All = []Route{
	// The owner's answer to "Did this happen?", behind the device's unlock.
	// "No" to "Did this happen?" gives a Card its room back.
	{ServiceKIFF, "POST /v1/me/did-this-happen/{proposal}", ByApproval, AskOnceDrawn("did_happen")},
	// "Not sure": asking for help checking it decides nothing, so any
	// device's key takes it (kiff/tafs#498).
	{ServiceKIFF, "POST /v1/me/did-this-happen/{proposal}/check", ByDevice, AskOwn},
	{ServiceKIFF, "POST /v1/me/agents", ByApprover, AskNever},
	// Some phones show a computer's new Card and some have nothing to show for it.
	{ServiceKIFF, "POST /v1/me/mandates", ByApproval, AskOnceDrawn("new_card")},
	// A domain draft, activated by the digest the person was shown.
	{ServiceKIFF, "POST /v1/me/domain/draft/activate", ByApprover, AskNever},
	{ServiceKIFF, "POST /v1/keys", ByApprover, AskNever},
	// Revoking an agent's key, when its taf is removed or a run's fresh
	// agent is done. The handler refuses an account or connector
	// key from a phone.
	{ServiceKIFF, "DELETE /v1/keys/{id}", ByDevice, AskOwn},
	// A draft a phone submits is confirmed by submitting it.
	{ServiceKIFF, "POST /v1/me/agent-drafts", ByBody, AskNever},
	// Confirmed as a trial it's another act: a version to try, that a phone mustn't show as one that goes live.
	{ServiceKIFF, "POST /v1/me/agent-drafts/{id}/confirm", ByApproval, AskYes.OrTrial("try_version")},
	// Going back from trying a version (kiff/tafs#173): its trial Cards are
	// revoked. Starting one is a confirm, above.
	{ServiceKIFF, "DELETE /v1/me/agent-drafts/{id}/trial", ByDevice, AskOwn},
	// Held-call alerts to the phone's app backend, and turning them off.
	// The handler limits which URLs and outcomes.
	{ServiceKIFF, "POST /v1/me/alert-targets", ByDevice, AskOwn},
	{ServiceKIFF, "DELETE /v1/me/alert-targets/{id}", ByApprover, AskNever},
	// Extra room on a Card. A replay can't add it twice: the
	// revision id makes a second grant a no-op, and expected_base_limit
	// refuses one made against a stale view of the Card.
	{ServiceKIFF, "POST /v1/me/mandates/{id}/extra-room", ByApproval, AskOnceDrawn("more_room")},
	// The account's time zone, the day a Card's "a day" follows
	// (kiff/tafs#96): an account setting, so the owner's act behind the
	// device's unlock. The route keeps its account.settings rule.
	{ServiceKIFF, "PUT /v1/me/time-zone", ByDevice, AskOwn},
	// Resuming a halted agent, or the account, gives
	// back its authority: behind Face ID. Halting only takes it away, so it
	// is one tap, unsigned (PhoneSessionRules).
	{ServiceKIFF, "POST /v1/agents/{id}/resume", ByApproval, AskOnceDrawn("resume")},
	{ServiceKIFF, "POST /v1/resume", ByApproval, AskOnceDrawn("resume")},
	// Deleting the account, from the app. Plain, though nothing undoes it: it's the last of three steps, after the tafs and the
	// connections are erased, so a refusal here would leave somebody with nothing but the account. (kiff/tafs#185, App Store Review
	// Guideline 5.1.1(v)). The signature over this request, behind Face
	// ID, is the handler's recent sign-in.
	{ServiceKIFF, "POST /v1/me/delete", ByDevice, AskNever},
	// The whole account's export, for an admin's Download my data: the
	// biggest read KIFF serves (every receipt and decision, every Card, the
	// account record, the API keys' records), so a stolen token alone exports
	// nothing. The device key's signature binds this GET's method, path and
	// time, used once; the route keeps its account.export rule. A person's
	// own part stays one tap, unsigned (PhoneSessionRules).
	{ServiceKIFF, "GET /v1/me/export", ByDevice, AskOwn},
	// Groups and sharing, administered from the tafs app: each
	// change is the person's act behind Face ID. The handlers check who
	// may make it.
	{ServiceKIFF, "POST /v1/groups", ByDevice, AskOwn},
	{ServiceKIFF, "PATCH /v1/groups/{id}", ByDevice, AskOwn},
	{ServiceKIFF, "DELETE /v1/groups/{id}", ByApprover, AskNever},
	{ServiceKIFF, "PUT /v1/groups/{id}/members/{subject}", ByEither, AskNever},
	{ServiceKIFF, "DELETE /v1/groups/{id}/members/{subject}", ByApprover, AskNever},
	{ServiceKIFF, "POST /v1/agents/{id}/grants", ByApproval, AskNever},
	{ServiceKIFF, "DELETE /v1/agents/{id}/grants", ByDevice, AskOwn},
	// The session's approval key (kiff/tafs#233), once, for a session that
	// signed in without one: signed by the device key, as signing in is.
	// A second is refused, so code holding the device key alone can't
	// swap in a key of its own; replacing it means signing in again.
	{ServiceKIFF, "POST /v1/me/device/approval-key", ByDevice, AskNever},
	// Re-linking it after the phone's faces or fingerprints changed: signed by
	// the device key, with the new key's own proof. It only asks; the person
	// approves the new key in their browser, so the phone alone can't swap it.
	{ServiceKIFF, "POST /v1/me/device/relink", ByApprover, AskNever},
	// Opening an approval window (kiff/tafs#494): the approval key signs
	// it, behind the fingerprint, so the handler refuses a device-signed
	// opening. Renewing it while the person uses the app, and closing it,
	// take nothing: the device key.
	{ServiceKIFF, "POST /v1/me/window", ByApproval, AskNever},
	{ServiceKIFF, "POST /v1/me/window/{id}/renew", ByApprover, AskNever},
	{ServiceKIFF, "POST /v1/me/window/{id}/close", ByDevice, AskOwn},
	// Pairing a computer (the desktop client contract, §5): the approval key signs
	// it, and the handler refuses a session that has none.
	{ServiceKIFF, "POST /v1/me/pairings", ByApproval, AskNever},
	// A passkey approves: registering or removing one is an approval.
	{ServiceKIFF, "POST /v1/me/passkeys", ByApproval, AskNever},
	{ServiceKIFF, "DELETE /v1/me/passkeys/{id}", ByApproval, AskNever},
	// Going on past the AI fair-use bound lets the tafs spend more.
	{ServiceKIFF, "PUT /v1/me/usage/ai", ByApprover, AskNever},
	// Letting a Company account's voice calls go past its credits, up to the
	// spend limit, lets them spend more. Turning it off is one tap,
	// unsigned (PhoneSessionRules).
	{ServiceKIFF, "PUT /v1/me/usage/voice", ByApprover, AskNever},
	// Raising the spend limit lets the tafs spend more: the signature
	// covers the body, which names the limit it raises from.
	{ServiceKIFF, "PUT /v1/me/usage/limit", ByApprover, AskNever},
	// Declining a member's request for a pack is a billing admin's answer,
	// behind Face ID like the other billing routes. Approving is buying the
	// pack: Apple's signed transaction is its own proof.
	{ServiceKIFF, "POST /v1/me/pack-requests/{id}/decline", ByDevice, AskOwn},
	// A computer asks its phone to approve an act, and cancels its own ask,
	// signed by the computer's own device key: a stolen token alone asks or
	// cancels nothing. The phone's decline and the pause's lift take its
	// approval key (PhoneApprovalRules).
	{ServiceKIFF, "POST /v1/me/asks", ByDevice, AskNever},
	{ServiceKIFF, "POST /v1/me/asks/{id}/cancel", ByDevice, AskOwn},
	{ServiceKIFF, "POST /v1/me/asks/{id}/decline", ByApproval, AskNever},
	{ServiceKIFF, "POST /v1/me/devices/{id}/lift-ask-pause", ByApproval, AskNever},
	// Archiving an agent the phone made, once it's done: the Eval's
	// cleanup after each run, and a taf removed for good (kiff/agents#78).
	// It only takes authority away, but the phone's rules stay tight, so
	// it's signed: a stolen token alone archives nothing. The route keeps
	// its cards.manage rule.
	{ServiceKIFF, "POST /v1/me/agents/{id}/archive", ByDevice, AskOwn},
	// Removing another device that holds an approval key takes that approval; removing the session's own takes none. The
	// handler tells them apart, and one sent signed is verified as an approval.
	{ServiceKIFF, "DELETE /v1/me/devices/{id}", BySome, AskNever},
	// A held call's answers, signed in their body or over the hold: their handler checks them. Changing the Card or allowing a
	// draft widens a Card, which a draft's confirm asks for with its own frame; the read is what the phone shows, and never
	// the computer.
	{ServiceKIFF, "POST /v1/me/card-exceptions/{id}/approve-once", ByHandler, AskYes},
	{ServiceKIFF, "POST /v1/me/card-exceptions/{id}/change-card", ByHandler, AskNever},
	{ServiceKIFF, "POST /v1/me/card-exceptions/{id}/allow-draft", ByHandler, AskNever},
	{ServiceKIFF, "GET /v1/me/card-exceptions/{id}", ByHandler, AskNever},
	// How somebody signs in, and an account's end.
	{ServiceKIFF, "PUT /v1/me/sign-in", ByHandler, AskNever},
	{ServiceKIFF, "POST /v1/account-deletions", ByHandler, AskNever},

	// tafs cloud's, checked through KIFF's device-signature, which closes the ask: switching to a version, going live, a
	// trial installed.
	{ServiceTafs, "POST /v1/tafs/{taf}/versions/{n}/switch", ByCheck, AskYes},
	{ServiceTafs, "POST /v1/tafs/{taf}/versions/{n}/live", ByCheck, AskYes},
	// Asked for only where the trial has no Card of its own: with one, what's asked for is its confirm, above.
	{ServiceTafs, "POST /v1/tafs/{taf}/trial/install", ByCheck, AskOnceDrawn("install_try")},
	// A taf removed for good: the request names it, and carries nothing else (asks.RemoveTafAskable).
	{ServiceTafs, "DELETE /v1/tafs/{taf}", ByCheck, AskOnceDrawn("remove_taf").Resting(10 * time.Minute)},
	// A taf's reply sent to who wrote. This one route takes every action of a case, some with words in them, so an ask of it is a
	// send of the reply that has this hash, and no other (asks.CaseSendAskable).
	{ServiceTafs, "POST /v1/tafs/{taf}/cases/{case}/actions", ByCheck, AskOnceDrawn("case_send").Resting(10 * time.Minute)},
	// The account's data and the account itself.
	{ServiceTafs, "POST /v1/me/data-export", ByCheck, AskNever},
	{ServiceTafs, "POST /v1/account/delete", ByCheck, AskNever},
	// Coach's tools step at the gateway: only the control server's tools (asks.BatchAskable).
	{ServiceGateway, "POST /v1/connections/batch", ByCheck, AskYes},
	// A Coach connection's approval: planque's grant approve alone, its body the grant's and the profile's digests
	// (asks.GrantApproveAskable). planque checks the phone through KIFF's device verify, so its asks close there.
	{ServicePlanque, "POST /v1/accounts/{tenant}/grants/{id}/approve", ByHandler, AskYes},
	// A signed-out connection signed in to afresh: the same approve, and each connection that comes back with it, by the hash of
	// their list. Only of a phone whose app says that it draws that list.
	{ServicePlanque, "POST /v1/accounts/{tenant}/grants/{id}/connect-fresh", ByHandler, AskOnceDrawn("connect_fresh")},
	// The account a new sign-in landed on, before anything goes back to work on it: its hash in the same approve. Its own route and its own
	// word, so a phone whose app draws the list and not the account is never asked for it.
	{ServicePlanque, "POST /v1/accounts/{tenant}/grants/{id}/connect-landed", ByHandler, AskOnceDrawn("connect_landed")},
}

// KIFFs are KIFF's own routes signed with one of by, as this policy's muxes take them.
func KIFFs(by ...SignedBy) []string {
	var out []string
	for _, r := range All {
		if r.Service != ServiceKIFF {
			continue
		}
		for _, b := range by {
			if r.By == b {
				out = append(out, r.Pattern)
			}
		}
	}
	return out
}

// MethodAndPath splits the route's pattern.
func (r Route) MethodAndPath() (method, path string) {
	method, path, _ = strings.Cut(r.Pattern, " ")
	return method, path
}

// Of is the route that service serves method and path with, or false for one that wants no signature.
func Of(service, method, path string) (Route, bool) {
	mux := http.NewServeMux()
	for _, r := range All {
		if r.Service == service {
			mux.Handle(r.Pattern, http.NotFoundHandler())
		}
	}
	_, pattern := mux.Handler(&http.Request{Method: method, URL: &url.URL{Path: path}, Host: "x"})
	for _, r := range All {
		if r.Service == service && r.Pattern == pattern {
			return r, true
		}
	}
	return Route{}, false
}

// DrawnActs are the acts a phone's app says it draws, each once: what KIFF keeps of what a phone says.
func DrawnActs() []string {
	var out []string
	for _, r := range All {
		for _, act := range []string{r.Ask.Drawn, r.Ask.DrawnTrial} {
			if act != "" && !slices.Contains(out, act) {
				out = append(out, act)
			}
		}
	}
	return out
}

// Checked is the route of a service that has KIFF check its signatures (ByCheck), for method and path. One that isn't named
// here is AskNever: the service wants a signature for it, and nobody has said that a computer may ask for it.
func Checked(method, path string) Route {
	for _, service := range []string{ServiceTafs, ServiceGateway} {
		if r, ok := Of(service, method, path); ok && r.By == ByCheck {
			return r
		}
	}
	return Route{Pattern: method + " " + path, By: ByCheck, Ask: AskNever}
}
