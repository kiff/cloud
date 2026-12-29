package mandate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
)

// Outcome is what the mandate check contributes to a decision.
type Outcome string

const (
	// OutcomeWithinLimit means every applicable cap has room.
	OutcomeWithinLimit Outcome = "within_limit"
	// OutcomeNotCovered means no active mandate applies. The check is a
	// no-op; permissions already decided whether the subject may act.
	OutcomeNotCovered Outcome = "not_covered"
	// OutcomeLimitReached means an applicable cap has no room for this
	// draw.
	OutcomeLimitReached Outcome = "limit_reached"
	// OutcomeExpired means a mandate covers the action but is revoked
	// or outside its validity window.
	OutcomeExpired Outcome = "expired"
	// OutcomeProposalReused means this proposal id already drew on a
	// card. The id is spent: authorizing it again would return a fresh
	// allowed while the ledger still counted one draw.
	OutcomeProposalReused Outcome = "proposal_reused"
	// OutcomeUncountableDraw means a covering sum card cannot count a
	// present parameter exactly. It must not authorize a zero draw.
	OutcomeUncountableDraw Outcome = "uncountable_draw"

	// OutcomePerActionExceeded is an action larger than a covering
	// grant's per-action limit allows. Its own outcome rather than
	// limit_reached: the Card may have plenty left, and the answer to
	// the person is "this one is too big", not "the Card is spent".
	OutcomePerActionExceeded Outcome = "per_action_exceeded"

	// OutcomeResourceOutside is a call on a resource a covering grant
	// does not name: refund_order for order_id ord_9 under a Card
	// for ord_123 only. Outside the Card, like a per-action breach: held
	// for its owner or refused, never "not covered".
	OutcomeResourceOutside Outcome = "resource_not_on_card"

	// OutcomeUnreadableResource is a call whose scoped parameter cannot be
	// matched exactly: longer than any scope can list, or sent twice in
	// different cases. Refused, never held: an owner approving it could
	// not tell one such call from another.
	OutcomeUnreadableResource Outcome = "unreadable_resource"

	// OutcomeCategoryClosed is a call whose class (K4) a covering Card
	// hasn't opened: an irreversible, delete or money call on an action the
	// owner didn't open that category for. Refused, never held: opening a
	// category is a change to the Card, with the approval key.
	OutcomeCategoryClosed Outcome = "category_closed"
	// OutcomeRecipientUnbound is a send a Card set to refuse opened, to an
	// address that isn't someone who wrote in: the gateway read, at the call,
	// no message from it that its own mail provider vouched for, within the
	// Card's window for the action (Request.RecipientChecked).
	OutcomeRecipientUnbound Outcome = "recipient_unbound"
)

// Request is the proposal being evaluated, reduced to what a mandate
// cares about.
type Request struct {
	// OwnerAsk, when set, is the reason code for why every call of this
	// request is the owner's to approve, however much room the Cards have
	// (words.OwnerAsks); OwnerAskWhy is KIFF's own line for it, in English.
	// The Cards' limits still apply, and on top each covering Card asks as a
	// count total of 0 does (askEachCall). Approving it approves that one
	// call, and a Card set to refuse what's outside it refuses the call. The
	// gateway sets it, for example for a tool that moves money where no
	// permit binds the call. Never the caller's words: only codes KIFF words.
	OwnerAsk    string `json:",omitempty"`
	OwnerAskWhy string `json:",omitempty"`
	// OwnerAskValues are, for an invoice's ask, what the gateway read of the
	// invoice and the call's recipients, subject and message, so the hold is
	// worded with them in the reader's language (words.Words.OwnerAskText).
	OwnerAskValues map[string]string `json:",omitempty"`
	// LostBefore is an earlier call like this one that was sent, whose answer was lost, and of which nobody has said yet whether
	// it went through. While it stands, nothing of this one is authorized: it waits for that answer (AnswerLost), whatever its
	// Cards say. What refuses it still does.
	LostBefore string `json:",omitempty"`
	// CaseRead: the call is a refund case's own read, KIFF reading the
	// charge for a refund it then decides, its answer never reaching the
	// agent (apps/api takes it only from a call the gateway signed). It is
	// never held for the owner: what refuses it still does (a Card set to
	// stop, a closed category, anything not an owner's question), and the
	// Cards it would have asked on don't draw it (Authorizer.decide).
	CaseRead bool `json:",omitempty"`
	// OwnerAskUnlessCounted, with OwnerAsk, lets the Cards answer a call
	// instead of its owner (K4: the Card is the rule). An irreversible call
	// runs within a count every covering Card in force opened its class
	// with; a money call within the per-action amount and the total every
	// covering Card in force opened money with (CardsAnswer). An ask the
	// gateway sent for the tool (a key KIFF holds, a link handed out, the
	// owner's profile, a refund's own case) never carries it.
	OwnerAskUnlessCounted bool `json:",omitempty"`
	// OwnAsks says that, beside a run's hold (OwnerAsk OwnerAskRunRecord),
	// the call also asks its owner on its own: its tool's code, or its
	// class's (apps/api classInto), as it would without the hold.
	// OwnAsksUnlessCounted is OwnerAskUnlessCounted for that own ask. Where
	// the own ask stands (ownAskStands), a Card set to stop refuses the call
	// as it would without the hold: the hold only ever adds an ask.
	OwnAsks              bool `json:",omitempty"`
	OwnAsksUnlessCounted bool `json:",omitempty"`
	// RefusedBeforeSend, when set, is why the call was refused before it
	// could be sent (the gateway's invoice refusal): KIFF draws and holds
	// nothing, and closes a hold still open for this proposal.
	RefusedBeforeSend string `json:",omitempty"`
	// K4 says the call is decided by its class (every account's are);
	// Class is the call's, as the gateway computed it, and ClassArgs the
	// call's values for the arguments an opening can name.
	K4        bool              `json:",omitempty"`
	Class     string            `json:",omitempty"`
	ClassArgs map[string]string `json:",omitempty"`
	// ClassFloor is the lowest class a Card's Kind may give the call, as the
	// gateway read its tables for this call (kiff_class_floor). Empty: the
	// class itself.
	ClassFloor string `json:",omitempty"`
	// RecipientChecked: the gateway read, at the call, who it reaches (a send
	// whose tool names its recipient and a lookup for it). RecipientWroteAt is
	// when that address last wrote in, as the mailbox received the message and
	// its own mail provider vouched for its From, or zero when it never did, or
	// the read failed. Set only from a call the gateway signed. A Card's opening
	// lets such a send run unasked only to an address that wrote in within the
	// Card's own window (recipientBound).
	RecipientChecked bool      `json:",omitempty"`
	RecipientWroteAt time.Time `json:",omitempty"`
	// ReachesUnbound: the call can reach someone (its tool takes an address,
	// or is named a send) with nothing binding who (no recipient lookup, no
	// recipients on file), and no review says it reaches no one. It asks its
	// owner whatever its class or a Card's kind or count says (reachBound). Set
	// only from a call the gateway signed.
	ReachesUnbound bool `json:",omitempty"`
	// ReachUnsaid: a write only because a Card's signed kind lowered its class.
	// The person said what the tool does, and no one said who sees what it
	// writes. It asks its owner until they give it a number (reachBound).
	ReachUnsaid bool `json:",omitempty"`
	// RecordLeaves: only what the call carries raised it to irreversible, a value from the person's records in a page's address. It
	// asks its owner on a Card that doesn't open the class too: the tool is on their Card, and what's new is what leaves with this
	// one call. Their yes is to that call alone. Set only from a call the gateway signed.
	RecordLeaves bool `json:",omitempty"`
	// ClassWas are the classes the call's tool had before the one it has, each with when (contract.ClassSpan), so a Card is read by
	// what KIFF knew of the tool when it was signed (asksOfNewer). Set only from a call the gateway signed.
	ClassWas []contract.ClassSpan `json:",omitempty"`
	// PlainSince is since when KIFF can tell that a call such as this is a plain change, where it couldn't always
	// (contract.ParamPlainSince). A Card signed before told its owner that each call asks, so on that one it does (askedWhenSigned).
	// Set only from a call the gateway signed.
	PlainSince time.Time `json:",omitzero"`
	// LearnedSince: the call asks since KIFF has learned what its tool does after a Card for it was signed (asksOfNewer). Set as it's
	// decided, never by a caller. It words the hold, by Class, and takes no part in the fingerprint.
	LearnedSince bool `json:",omitempty"`
	// SaidOf is the digest of the call's tool as the gateway read it now, where its owner's own word may decide the call (Grant.SaidOf),
	// or "": what the call carries or what's known of the tool decides it then. Set only from a call the gateway signed.
	SaidOf string `json:",omitempty"`
	// ReachesBy, with ReachesUnbound, is the call's one address argument when
	// it's also its resource: a Card whose grant scopes it to listed addresses
	// binds who (scopedRecipient), so its count may answer the call.
	ReachesBy string `json:",omitempty"`
	Subject   string
	// Domain is the current name (slug) of the domain the request is in;
	// DomainID is that domain's immutable id. A card issued with a
	// DomainID matches the id, so it survives a rename; one issued before
	// matches the name.
	Domain      string
	DomainID    string
	Environment string
	Action      string
	EntityState string
	// EntityID is what the action is being taken on, carried so the
	// draw can name it. It takes no part in the decision.
	EntityID string
	// Parameters are the proposal's numeric parameters, already
	// validated against the action contract by the time this runs.
	Parameters map[string]int64
	// Purchase marks a pay whose purchase case KIFF opened; PurchaseAmount
	// and PurchaseCurrency are that case's most it can charge, in minor
	// units, and its checkout's currency: KIFF's own, set in process, never
	// read from a request's body. With the purchase terms read
	// (Authorizer.ReadsPurchaseTerms), a buying grant's rule in that
	// currency is drawn on the Card's ledger with this amount; a purchase
	// with no amount or no currency is outside the Card.
	Purchase bool `json:"-"`
	// Along, when set, runs with the decision in the Card transaction that
	// made it, before it commits: a purchase's case is approved there with
	// its draw, or ended with its refusal, so the case and the Card's ledger
	// commit together or not at all. Its error rolls the decision back and
	// comes out of Authorize as an *AlongError. Set in process, never read
	// from a request.
	Along func(ctx context.Context, tx CardTx, d Decision) error `json:"-"`
	// purchaseTerms are the terms purchaseTermsFor read from each Card's
	// purchase rule, by Card id and quantity key: past one, a purchase is
	// refused on any Card.
	purchaseTerms    map[string]bool
	PurchaseAmount   int64  `json:"-"`
	PurchaseCurrency string `json:"-"`
	// AmountArg is the argument the call carries its money amount under, as
	// the gateway sent it (kiff_amount_arg, the tool's amount argument). A
	// sum bounds a money call only on it: a cap or a total on any other
	// number the call carries is not a bound. Empty: no sum bounds it.
	AmountArg string
	// AmountUnit is the currency that amount is in, as the gateway knows it for
	// the tool; "" when it doesn't, and no total alone bounds the call then
	// (sumBounds). Set only from a call the gateway signed.
	AmountUnit string `json:",omitempty"`
	// Uncountable names present proposal parameters that could not be
	// represented exactly as int64. Only a covering sum card consults it.
	Uncountable map[string]bool
	// Resources are the proposal's string parameters, keyed by lowercase
	// name, that a grant's resource scope can name.
	Resources map[string]string `json:",omitempty"`
	// Unreadable are string parameters no scope can match exactly, keyed
	// by lowercase name: a value longer than MaxResourceLength, or a name
	// sent in two cases. Each carries a digest of what was sent, so two
	// different calls never look the same to an approval; a scope that
	// names one refuses the call (OutcomeUnreadableResource).
	Unreadable map[string]string `json:",omitempty"`
	// Declares are the string parameters the action's contract declares,
	// keyed by lowercase name: a per-item total applies only to an action
	// that declares its parameter, and holds such a call that names none.
	// It takes no part in the fingerprint.
	Declares map[string]bool `json:",omitempty"`
	// TrialDraft is the draft whose trial made the call (kiff/tafs#173),
	// whose Cards Subject (its TrialSubject) holds. Kept on a held call
	// for its owner's record; it takes no part in the decision.
	TrialDraft string `json:",omitempty"`
	// AsksNoOne: a practice run's read, made for real, or a trial's call: one
	// that would ask its owner is told so, and nothing is held for them.
	AsksNoOne bool `json:"-"`
	// NobodyWaits: a look that its caller says nobody waits for. It AsksNoOne, and where its owner set a count on it, it isn't made
	// (OutcomeCounted), so the count is there for the run that somebody waits for.
	NobodyWaits bool `json:"-"`
	// ConnectionFirst: where a new call would be held for its owner, it isn't yet (OutcomeConnectionFirst). The gateway asks the
	// call's connection first whether its app is signed in, and then has the call decided again, without this.
	ConnectionFirst bool `json:"-"`
	// AskedBy is the person whose run made the call, as their run grant
	// says: the hold is theirs ("asked by"), and they may never answer it.
	// It takes no part in the decision or the fingerprint.
	AskedBy string `json:",omitempty"`
	// EachCallWhy is why a call that asks every call asks, as the gateway
	// said it: "hands_out_read" (a read whose answer hands out access) or
	// "records" (a browser call carrying a value from the person's records).
	// It words the hold for its owner and takes no part in the decision or
	// the fingerprint.
	EachCallWhy string `json:",omitempty"`
	// FormTo and FormFrom are the site a page's form is sent to and the
	// page's own, where the browser read that they differ. They word the hold
	// for its owner and take no part in the decision or the fingerprint.
	FormTo string `json:",omitempty"`
	// AddressTo is the site that this step sends its Card's own delivery address to, where that's all it asks for: it's no shop on
	// the Card. AddressNamed says that the Card names shops. They word the hold and take no part in the decision or the fingerprint.
	AddressTo    string `json:",omitempty"`
	AddressNamed bool   `json:",omitempty"`
	FormFrom     string `json:",omitempty"`
	// ReachesOnly are the addresses that this mail goes to alone, as its connection fixes them and its owner approved them, where
	// the call itself names nobody. A held mail names them, and the owner's yes holds for them alone (askValuesDiffer). They take no part
	// in the decision or the fingerprint.
	ReachesOnly []string `json:",omitempty"`
	// FigureArg is the argument of the call that a reviewed row says is money,
	// on a call no Card counts by it, and FigureCurrency the currency it's in,
	// "" where nobody says. FigurePlaces are that currency's decimal places
	// where the vendor counts it otherwise than ISO 4217. They word the hold
	// for its owner, and take no part in the fingerprint nor in the decision, but for one thing: a call that KIFF came to know as
	// money after its Card was signed is asked only with a figure to show (asksOfNewer).
	FigureArg      string `json:",omitempty"`
	FigureCurrency string `json:",omitempty"`
	FigurePlaces   string `json:",omitempty"`
	// TafAbout and TafReason are the taf's own words about the call: what
	// it's about ("Order 1042") and why, already one plain line each. Kept
	// on a held call for its owner to read as the taf's; they take no part
	// in the decision or the fingerprint.
	TafAbout  string `json:",omitempty"`
	TafReason string `json:",omitempty"`
	// Observe is true when the tenant is in observe mode. The caller
	// executes anyway, so an action outside a Card is reported as
	// owner_required but not held: there is nothing for an owner to
	// answer.
	Observe bool `json:"-"`
}

// Usage answers what a subject has already drawn against one aggregate
// inside a window. Implementations read the draw ledger.
//
// An error must not be swallowed. A mandate that cannot read its own
// usage cannot bound anything, and the caller is required to refuse —
// see Evaluate's contract and ErrUsageUnavailable.
type Usage interface {
	Used(mandateID string, q Quantity, since time.Time) (int64, error)
}

// UsageFunc adapts a function to Usage.
type UsageFunc func(mandateID string, q Quantity, since time.Time) (int64, error)

func (f UsageFunc) Used(id string, q Quantity, since time.Time) (int64, error) {
	return f(id, q, since)
}

// ErrUsageUnavailable is returned when current usage cannot be
// established.
//
// The caller MUST refuse the proposal on this error. That is the
// opposite default to usage.ProposalLimiter, which allows when
// uncertain — correctly, because blocking a customer's production
// traffic over *our* billing meter is the worse failure
// (TestLimiter_FlushFailureIsAllowedWhenUncertain pins it).
//
// A mandate is not a meter. It is the authority itself, and allowing
// when uncertain means acting with authority nobody could confirm. The
// two limiters sit next to each other in this tree with opposite
// defaults on purpose; see TestMandateFailsClosedUnlikeTheUsageLimiter.
var ErrUsageUnavailable = errors.New("mandate: current usage unavailable; refuse")

// Decision is the result of evaluating one proposal.
type Decision struct {
	Outcome Outcome
	// MandateID names the mandate that produced a non-covering outcome.
	MandateID string
	// Quantity and Limit describe the cap that was reached.
	Quantity Quantity
	Limit    int64
	Used     int64
	// Draw is what this proposal would consume if allowed.
	Draw   int64
	Reason string
	// ExceptionID names the held exception for OutcomeOwnerRequired and
	// OutcomeOwnerRejected; Breaches lists every Card it is outside of.
	ExceptionID string
	Breaches    []Breach
	// ExceptionExpiresAt is when a held exception stops waiting for its
	// owner, for OutcomeOwnerRequired and OutcomeOwnerExpired.
	ExceptionExpiresAt *time.Time
	// Refusal is, for OutcomeOwnerRejected, the next step and note the
	// owner gave with the refusal; nil for a plain refusal.
	Refusal *Refusal
	// NewlyHeld is true only on the decision that first held the work
	// for its owner, never on a retry of it, so the owner is told once.
	NewlyHeld bool
	// NextSteps, on the decision that first held the work, lists the next
	// steps its Cards offer the owner besides approve and reject,
	// so the held-call email can show them.
	NextSteps []string
	// Covering names the Cards that covered an allowed request, for the
	// execution permit's card claim.
	Covering []string
	// Consumed is true only on the decision whose request itself used the
	// authority: a fresh evaluation that drew on the Cards, or the request
	// that redeemed an owner's approval. A later answer for the same
	// proposal (an approval already redeemed) is false, so it can never
	// mint an execution permit.
	Consumed bool
}

// Allowed reports whether the decide path may continue.
func (d Decision) Allowed() bool {
	return d.Outcome == OutcomeWithinLimit || d.Outcome == OutcomeNotCovered
}

// DrawFor computes what one proposal consumes against a quantity.
//
// A sum over a parameter the proposal did not carry draws zero rather
// than erroring: the action contract decides whether a parameter is
// required, and a mandate must not become a second, silent way to make
// one mandatory.
func DrawFor(q Quantity, params map[string]int64) int64 {
	if q.Kind == KindCount {
		return 1
	}
	var draw int64
	found := false
	for name, value := range params {
		if strings.EqualFold(name, q.Parameter) {
			if found {
				// Ambiguous case variants must never pick one value
				// nondeterministically. Evaluate refuses a negative draw.
				return -1
			}
			draw, found = value, true
		}
	}
	return draw
}

// Evaluate decides whether a request fits inside every mandate covering
// it.
//
// Mandates are conjunctive: where several cover one action, all must
// have room. A subject with a generous per-domain mandate and a tight
// per-action one is bound by the tighter, which is the only reading
// that makes issuing a second mandate a safe act.
// names reports whether a mandate names this request's subject, domain
// and environment.
func names(m Mandate, req Request) bool {
	if m.TenantID != "" && req.Subject != "" && !m.HeldBy(req.Subject) {
		return false
	}
	// A card scoped to a domain applies only to a request known to be
	// in that domain. An empty request domain is not a wildcard: it
	// would let a card issued for one domain authorize, and draw for,
	// the same action in another domain of the tenant.
	switch {
	case m.DomainID != "":
		// Matched by id, never by name: a rename keeps the card, and
		// another domain that now carries the card's old name does not
		// inherit it. An unknown request domain id matches nothing.
		if m.DomainID != req.DomainID {
			return false
		}
	case m.Domain != "" && !strings.EqualFold(m.Domain, req.Domain):
		return false
	}
	// The same for environments: a card scoped to one applies only to a
	// request known to be in it, never to one whose environment is
	// unknown.
	if m.Environment != "" && !strings.EqualFold(m.Environment, req.Environment) {
		return false
	}
	return true
}

// appliesTo reports whether a mandate names this request's subject,
// domain and environment and covers its action in the entity's state —
// in force or not.
func appliesTo(m Mandate, req Request) bool {
	return names(m, req) && m.Covers(req.Action, req.EntityState)
}

// AnyGrantsAction reports whether any of ms names the request's subject
// and grants its action, in any entity state and in force or not. It
// reads nothing and draws nothing. Deliberately wider than what one
// proposal would draw on: it answers "does this agent hold a card for
// this action at all", which the decide path must know before it has
// resolved the entity's state.
func AnyGrantsAction(ms []Mandate, req Request) bool {
	for _, m := range ms {
		if !names(m, req) {
			continue
		}
		for _, g := range m.Grants {
			if strings.EqualFold(g.Action, req.Action) {
				return true
			}
		}
	}
	return false
}

func Evaluate(ms []Mandate, req Request, usage Usage, now time.Time) (Decision, error) {
	covering := make([]Mandate, 0, len(ms))
	var expired *Mandate

	for i := range ms {
		m := ms[i]
		if !appliesTo(m, req) {
			continue
		}
		if !m.Active(now) {
			if expired == nil {
				expired = &ms[i]
			}
			continue
		}
		covering = append(covering, m)
	}

	if len(covering) == 0 {
		// An expired mandate that covers the action is reported rather
		// than ignored. Silently falling back to "no mandate applies"
		// would turn an expiry into a widening of authority, which is
		// the failure this primitive exists to prevent.
		if expired != nil {
			return Decision{
				Outcome:   OutcomeExpired,
				MandateID: expired.ID,
				Reason:    "the mandate covering this action is revoked or outside its validity window",
			}, nil
		}
		return Decision{Outcome: OutcomeNotCovered}, nil
	}

	// K4: a gated class is refused unless every covering Card opened it
	// for this action, before anything is counted.
	if req.K4 && GatedClass(req.Class) {
		for _, m := range covering {
			if !Opened(m, req) && !((req.othersRecord() || req.RecordLeaves || m.asksOfNewer(req)) && req.OwnerAsk != "") {
				return Decision{Outcome: OutcomeCategoryClosed, MandateID: m.ID,
					Reason: fmt.Sprintf("this Card doesn't open %s calls for %s", req.Class, req.Action)}, nil
			}
		}
	}
	// A send the gateway checked the recipient of, on a Card set to refuse:
	// to anyone who didn't write in within the Card's window, it's refused,
	// as a Card set to refuse can't ask, whatever the call's class. A Card that
	// holds asks instead (reachBound).
	if req.K4 && req.RecipientChecked {
		for _, m := range covering {
			if m.OnExceed == OnExceedRefuse && !recipientBound(m, req, now) {
				return Decision{Outcome: OutcomeRecipientUnbound, MandateID: m.ID,
					Reason: "KIFF couldn't confirm the send goes only to one person who wrote in within this Card's window, as their own mail provider vouched"}, nil
			}
		}
	}
	// What the action is taken on, then how large it is: both are
	// outside the Card however much its totals have left, and both would
	// still refuse on a fresh Card.
	for _, m := range covering {
		if d, breached := resourceBreach(m, req); breached {
			return d, nil
		}
	}
	for _, m := range covering {
		if d, breached := perActionBreach(m, req); breached {
			return d, nil
		}
	}

	for _, m := range covering {
		for _, agg := range m.Aggregates {
			if err := agg.validateMeasure(); err != nil {
				return Decision{}, err
			}
			if agg.Quantity.Kind == KindSum {
				for name := range req.Uncountable {
					if strings.EqualFold(name, agg.Quantity.Parameter) {
						return Decision{
							Outcome:   OutcomeUncountableDraw,
							MandateID: m.ID,
							Quantity:  agg.Quantity,
							Reason:    fmt.Sprintf("%s cannot be counted as an integer", agg.Quantity),
						}, nil
					}
				}
			}
			q, item, applies, named := agg.Quantity.forCall(m, req)
			if !applies {
				continue
			}
			if !named {
				return Decision{
					Outcome:   OutcomeResourceOutside,
					MandateID: m.ID,
					Quantity:  agg.Quantity,
					Reason:    unnamedItemReason(agg.Quantity.Per),
				}, nil
			}
			draw := DrawFor(agg.Quantity, req.Parameters)
			ceiling := agg.Ceiling(m, now)
			if draw < 0 {
				return Decision{
					Outcome:   OutcomeLimitReached,
					MandateID: m.ID,
					Quantity:  agg.Quantity,
					Limit:     ceiling,
					Draw:      draw,
					Reason:    fmt.Sprintf("negative draw %d for %s", draw, agg.Quantity),
				}, nil
			}
			since, err := agg.Window.Start(now, m.Loc())
			if err != nil {
				return Decision{}, err
			}
			counted := agg
			counted.Quantity = q
			used, err := limitUsed(usage, m, counted, now, since)
			if err != nil {
				return Decision{}, fmt.Errorf("%w: mandate %s: %v", ErrUsageUnavailable, m.ID, err)
			}
			if !withinCeiling(used, draw, ceiling) {
				return Decision{
					Outcome:   OutcomeLimitReached,
					MandateID: m.ID,
					Quantity:  agg.Quantity,
					Limit:     ceiling,
					Used:      used,
					Draw:      draw,
					Reason:    limitReason(agg, item, ceiling, used, draw),
				}, nil
			}
		}
	}

	ids := make([]string, 0, len(covering))
	for _, m := range covering {
		ids = append(ids, m.ID)
	}
	return Decision{Outcome: OutcomeWithinLimit, Covering: ids}, nil
}

// perActionBreach checks one covering Card's per-action limits: those of
// every grant matching the request's action and state, so the tightest
// binds. A negative or ambiguous amount, or one that cannot be counted
// exactly, is refused rather than read as small.
func perActionBreach(m Mandate, req Request) (Decision, bool) {
	for _, g := range m.grantsFor(req.Action, req.EntityState) {
		for _, lim := range g.PerAction {
			for name := range req.Uncountable {
				if strings.EqualFold(name, lim.Quantity.Parameter) {
					return Decision{
						Outcome:   OutcomeUncountableDraw,
						MandateID: m.ID,
						Quantity:  lim.Quantity,
						Reason:    fmt.Sprintf("%s cannot be counted as an integer", lim.Quantity),
					}, true
				}
			}
			amount := DrawFor(lim.Quantity, req.Parameters)
			if amount < 0 {
				return Decision{
					Outcome:   OutcomePerActionExceeded,
					MandateID: m.ID,
					Quantity:  lim.Quantity,
					Limit:     lim.Max,
					Draw:      amount,
					Reason:    fmt.Sprintf("negative amount %d for %s", amount, lim.Quantity),
				}, true
			}
			if amount > lim.Max {
				return Decision{
					Outcome:   OutcomePerActionExceeded,
					MandateID: m.ID,
					Quantity:  lim.Quantity,
					Limit:     lim.Max,
					Draw:      amount,
					Reason:    fmt.Sprintf("%s of %d is above the per-action limit of %d", lim.Quantity, amount, lim.Max),
				}, true
			}
		}
	}
	return Decision{}, false
}

// resourceBreach checks one covering Card's resource scopes: those of
// every grant matching the request's action and state, so each binds. A
// scoped parameter the call does not carry is outside the scope.
func resourceBreach(m Mandate, req Request) (Decision, bool) {
	for _, g := range m.grantsFor(req.Action, req.EntityState) {
		if g.Resources == nil {
			continue
		}
		param := strings.ToLower(g.Resources.Parameter)
		if _, unreadable := req.Unreadable[param]; unreadable {
			return Decision{
				Outcome:   OutcomeUnreadableResource,
				MandateID: m.ID,
				Reason:    fmt.Sprintf("%s is too long, or sent more than once, to match this card's resources exactly", g.Resources.Parameter),
			}, true
		}
		value, present := req.Resources[param]
		if present && slices.Contains(g.Resources.Values, value) {
			continue
		}
		return Decision{
			Outcome:   OutcomeResourceOutside,
			MandateID: m.ID,
			Reason:    resourceReason(g.Resources.Parameter, value, present),
		}, true
	}
	return Decision{}, false
}

// limitReason says which total a call would pass, and for a per-item
// total, on which item.
func limitReason(a Aggregate, item string, ceiling, used, draw int64) string {
	if a.Guard() {
		return fmt.Sprintf("KIFF's safety ceiling of %d calls per %s reached: %d used, this action draws %d",
			ceiling, a.Window, used, draw)
	}
	of := ""
	if a.Quantity.Per != "" {
		of = " for this " + a.Quantity.Per
		if item != "" {
			of = fmt.Sprintf(" for %s %q", a.Quantity.Per, item)
		}
	}
	return fmt.Sprintf("%s limit %d per %s reached%s: %d used, this action draws %d",
		a.Quantity, ceiling, a.Window, of, used, draw)
}

// unnamedItemReason is why a call is held when it names no value for a
// per-item total its action declares: the total can't be counted.
func unnamedItemReason(param string) string {
	return fmt.Sprintf("the call names no %s, and this card counts per %s", param, param)
}

func resourceReason(param, value string, present bool) string {
	if !present {
		return fmt.Sprintf("the call names no %s, and this card applies only to the %s values it lists", param, param)
	}
	// Quoted in ASCII: a look-alike letter or an invisible character in the
	// value reads as its escape, never as the address the owner meant.
	return fmt.Sprintf("%s %+q is not one this card applies to", param, value)
}

// Opened reports whether m opens req's class for its action: a grant for the
// action with an opening of that class, for any value or for the call's.
// ClassByUnknown is the gateway's word for a call that only the universal
// classes' "unknown is closed" made irreversible (gateway.ClassByUnknown).
const ClassByUnknown = "unknown"

// ClassByUnproved is the gateway's word for a write that nothing reviewed
// proves the effect of, made irreversible so it stays closed until a Card
// opens it for its tool (gateway.ClassByUnproved). No Card carries it over,
// and a Card that opens it and counts answers its calls: its owner consented
// once, at setup (handlers classInto).
const ClassByUnproved = "unproved"

// ClassByName is the gateway's word for a look by its app's own mark that a word in its name alone held (gateway.ClassByName).
const ClassByName = "name"

// ClassByRecord is the gateway's word for opening a page whose address carries a value from the person's records
// (gateway.ClassByRecord).
const ClassByRecord = "record"

// CountedOpening reports whether every Card of ms that covers req and is in
// force opened req's class for it (Opened) and holds a count total of the owner's above 0 for the whole Card (never
// KIFF's own ceiling): the owner chose how
// many of these calls run on their own. No covering Card is false. A look at somebody else's record needs no count: what its
// owner opened is what it reads (othersRecord), and it runs then like any look.
func CountedOpening(ms []Mandate, req Request, now time.Time) bool {
	n := 0
	for _, m := range ms {
		if !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		if !Opened(m, req) || !req.othersRecord() && !m.OwnerCountsFor(req.Action) ||
			slices.ContainsFunc(m.grantsFor(req.Action, req.EntityState), Grant.LooksByMark) { // what isn't that look asks, whatever is counted
			return false
		}
		n++
	}
	return n > 0 && reachBound(ms, req, now)
}

// reachBound says whether who req reaches is known: it reaches no one the
// gateway said it can, or every Card of ms that covers it and is in force binds
// who, by the addresses it lists (scopedRecipient) or by who wrote in
// (recipientBound). It rests on that fact and never on req's class: a person who
// signs a tool as a write says what it does, not who it may write to: where
// that kind alone makes it a write (ReachUnsaid), a number of theirs that counts
// it bounds it, and KIFF's own ceiling doesn't. So does their word that nobody
// else sees what it does, of the tool as it is now (Grant.SaidOf).
func reachBound(ms []Mandate, req Request, now time.Time) bool {
	numbered := false
	for _, m := range ms {
		if !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		if (req.ReachesUnbound && !scopedRecipient(m, req)) || (req.RecipientChecked && !recipientBound(m, req, now)) {
			return false
		}
		numbered = numbered || m.NumberedFor(req.Action) || m.saysOf(req.Action, req.EntityState, req.SaidOf)
	}
	return !req.ReachUnsaid || numbered
}

// scopedRecipient says whether m binds who req reaches by its own terms: every
// grant of m for req's action scopes the call's one address argument
// (ReachesBy) to the addresses it lists, so a call to any other is outside the
// Card (resourceBreach). A door's answer to its listed recipient.
func scopedRecipient(m Mandate, req Request) bool {
	if req.ReachesBy == "" {
		return false
	}
	gs := m.grantsFor(req.Action, req.EntityState)
	for _, g := range gs {
		if g.Resources == nil || !strings.EqualFold(g.Resources.Parameter, req.ReachesBy) || len(g.Resources.Values) == 0 {
			return false
		}
	}
	return len(gs) > 0
}

// ListsWho says whether every grant of m for action lists the addresses its calls may go to, in the argument by: what scopedRecipient
// reads of a call, for a Card's lines.
func (m Mandate) ListsWho(action, by string) bool {
	n := 0
	for _, g := range m.Grants {
		if !strings.EqualFold(g.Action, action) {
			continue
		}
		if by == "" || g.Resources == nil || !strings.EqualFold(g.Resources.Parameter, by) || len(g.Resources.Values) == 0 {
			return false
		}
		n++
	}
	return n > 0
}

// recipientBound says whether req's recipient wrote in within m's own window
// for req's action: the window of the person's count on it (OwnerCountOf),
// from its start to now, and with several, within every one of them (the
// narrowest), so a wider count never stretches it. With no such count, a
// window KIFF can't read, or no message the gateway read, it isn't: a send is
// opened only on a count the person typed, and only to someone who wrote in.
func recipientBound(m Mandate, req Request, now time.Time) bool {
	if req.RecipientWroteAt.IsZero() || req.RecipientWroteAt.After(now) {
		return false
	}
	counted := false
	for _, a := range m.Aggregates {
		if !a.OwnerCountOf(req.Action) {
			continue
		}
		start, err := a.Window.Start(now, m.Loc())
		if err != nil || req.RecipientWroteAt.Before(start) {
			return false
		}
		counted = true
	}
	return counted
}

// BoundedMoney reports whether every Card of ms that covers req and is in
// force opened money for it (Opened) under
// the words that it runs within the Card's bounds (Opening.Within: a money
// Card signed before them asks each call until it's signed again), and
// whether those Cards together bound it as the owner signed: a total of the
// owner's over a window, in the amount the call carries, which no payment can
// pass either; or a count of its calls, with a per-action limit on that amount
// (never KIFF's own guard, a total per item, or one of 0). Every
// covering Card's limits apply to the call (Evaluate), so a rule written as
// two Cards, one that holds over a per-action amount and one that stops at a
// day's total, bounds it as one Card holding both would. Then a money call
// runs within those bounds on its own, as the Cards say, and over either it
// is outside them. A call count alone never bounds money: it says nothing of
// how much, and neither does a figure in a currency nobody knows the call to
// be in (Request.AmountUnit): 50 of another isn't the 50 they signed. No
// covering Card is false.
func BoundedMoney(ms []Mandate, req Request, now time.Time) bool {
	if req.AmountUnit == "" {
		return false
	}
	n, perAction, total := 0, false, false
	for _, m := range ms {
		if !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		if !Opened(m, req) || !openedAs(m, req, Opening.within) {
			return false
		}
		perAction = perAction || perActionBounds(m, req) || sumBounds(m, req)
		total = total || totalBounds(m, req)
		n++
	}
	return n > 0 && perAction && total
}

func (o Opening) within() bool { return o.Within }

// totalIn says o was signed with its Card's total in unit as enough. No unit
// known is never one.
func totalIn(unit string) func(Opening) bool {
	return func(o Opening) bool { return o.Within && unit != "" && strings.EqualFold(o.Total, unit) }
}

// openedAs says whether m opened req's money for it under the words as says:
// with Within, the owner signed it reading that a money call runs within the
// Card's bounds; with Total, that its total alone is enough, in its currency.
// Matched as Opened matches.
func openedAs(m Mandate, req Request, as func(Opening) bool) bool {
	for _, g := range m.Grants {
		if g.Action != req.Action {
			continue
		}
		for _, o := range g.Opens {
			if o.Class != req.Class || !as(o) {
				continue
			}
			if o.Argument == "" {
				return true
			}
			if v, ok := req.ClassArgs[o.Argument]; ok && v == o.Value {
				return true
			}
		}
	}
	return false
}

// perActionBounds says whether one of m's grants for req's action holds a
// per-action limit on an amount req carries.
func perActionBounds(m Mandate, req Request) bool {
	for _, g := range m.grantsFor(req.Action, req.EntityState) {
		for _, lim := range g.PerAction {
			if lim.Quantity.OnAmount(req.AmountArg) && carriesAmount(req, lim.Quantity.Parameter) {
				return true
			}
		}
	}
	return false
}

// totalBounds says whether m holds a total of the owner's above 0, over all
// its calls, that req draws on.
func totalBounds(m Mandate, req Request) bool {
	for _, a := range m.Aggregates {
		if a.OwnerTotalOn(req.Action, req.AmountArg) && (a.Quantity.Kind == KindCount || carriesAmount(req, a.Quantity.Parameter)) {
			return true
		}
	}
	return false
}

// sumBounds says whether m holds a total of the owner's in the amount req
// carries (totalBounds, a sum), signed as enough in the currency the call is in
// (Opening.Total): then each payment is bounded by it too.
func sumBounds(m Mandate, req Request) bool {
	return openedAs(m, req, totalIn(req.AmountUnit)) && slices.ContainsFunc(m.Aggregates, func(a Aggregate) bool {
		return a.OwnerSumOn(req.Action, req.AmountArg) && carriesAmount(req, a.Quantity.Parameter)
	})
}

// carriesAmount says whether req carries param once, as a whole number of 0
// or more that can be counted exactly.
func carriesAmount(req Request, param string) bool {
	for name := range req.Uncountable {
		if strings.EqualFold(name, param) {
			return false
		}
	}
	found := false
	for name, v := range req.Parameters {
		if strings.EqualFold(name, param) {
			if found || v < 0 {
				return false
			}
			found = true
		}
	}
	return found
}

// othersRecord says the call looks at somebody else's pay, ids, bank or health, as the gateway says of its tool's row
// (contract.ClassArgAbout). It asks until a Card opens it by what it reads, whole: an opening of the class whole says nothing of
// whose record is read, so it opens none.
func (r Request) othersRecord() bool {
	return r.Class == ClassIrreversible && r.ClassArgs[contract.ClassArgAbout] != ""
}

// cardsAnswer says whether req's Cards answer its class in place of its
// owner: an irreversible K4 call every covering Card opened and counts
// (CountedOpening), or a money K4 call every covering Card opened and bounds
// (BoundedMoney).
func cardsAnswer(ms []Mandate, req Request, now time.Time) bool {
	if !req.K4 {
		return false
	}
	switch req.Class {
	case ClassIrreversible:
		return CountedOpening(ms, req, now)
	case ClassMoney:
		return BoundedMoney(ms, req, now)
	}
	return false
}

// AsksOfNewer says that a grant for a tool that's now of class was signed, on a Card of signedAt, while KIFF took the tool for another
// one, by the classes it had before (was), and opened that one for its every call. Its owner agreed that such a call may be made, and
// KIFF has since come to know better what it does. So it's never refused for the newer word, and never runs on it: each call asks them,
// whatever the Card counts, until they sign it as what it is. Signed when KIFF knew it already, it's as closed as its page said.
func (g Grant) AsksOfNewer(class string, was []contract.ClassSpan, signedAt time.Time) bool {
	then := contract.ClassOn(was, signedAt)
	return GatedClass(class) && GatedClass(then) && then != class && g.OpensEveryCall(then) && !g.OpensClass(class)
}

// asksOfNewer says that m has such a grant for req and doesn't open it. A payment is asked only with a figure that KIFF can show:
// with none its owner would be asked they don't know what, so it stays closed.
func (m Mandate) asksOfNewer(req Request) bool {
	if len(req.ClassWas) == 0 || Opened(m, req) || req.Class == ClassMoney && !req.figureKnown() {
		return false
	}
	return slices.ContainsFunc(m.grantsFor(req.Action, req.EntityState), func(g Grant) bool { return g.AsksOfNewer(req.Class, req.ClassWas, m.SignedAt) })
}

// figureKnown says that KIFF read how much req moves, and in which currency.
func (r Request) figureKnown() bool {
	return r.AmountArg != "" && r.AmountUnit != "" && carriesAmount(r, r.AmountArg) || r.FigureArg != "" && r.FigureCurrency != ""
}

// asksOfNewer says that a Card of ms that covers req and is in force does.
func asksOfNewer(ms []Mandate, req Request, now time.Time) bool {
	return req.K4 && slices.ContainsFunc(ms, func(m Mandate) bool { return appliesTo(m, req) && m.Active(now) && m.asksOfNewer(req) })
}

// askedWhenSigned says that req, a plain change, asks since a Card of ms that covers it was signed before KIFF could tell so: its owner
// read of each call of the tool what's read of one that can't be undone. Where their Cards let those go within a count of theirs, so
// does this one. A Card whose signature has no date is taken as signed before.
func askedWhenSigned(ms []Mandate, req Request, now time.Time) bool {
	if !req.K4 || req.PlainSince.IsZero() || !slices.ContainsFunc(ms, func(m Mandate) bool { return appliesTo(m, req) && m.Active(now) && m.SignedAt.Before(req.PlainSince) }) {
		return false
	}
	req.Class = ClassIrreversible
	return !CountedOpening(ms, req, now)
}

// CardsAnswer is req without its owner ask when the Cards answer it
// instead (Request.OwnerAskUnlessCounted, cardsAnswer). The Card's limits
// then decide it as they decide any call: within them it runs, outside them
// it is held or refused as the Card says. Anything else keeps its ask.
//
// A call that can reach someone none of its Cards binds (reachBound) asks
// whatever else is true of it, a run's hold on it included.
func CardsAnswer(ms []Mandate, req Request, now time.Time) Request {
	if req.OwnerAskUnlessCounted && cardsAnswer(ms, req, now) {
		req.OwnerAsk, req.OwnerAskWhy = "", ""
	}
	if req.LearnedSince = asksOfNewer(ms, req, now); req.LearnedSince {
		switch req.OwnerAsk {
		case "":
			req.OwnerAsk, req.OwnerAskWhy = contract.OwnerAskEachCall, "KIFF has learned what this tool does since the Card was signed, so each call waits for approval"
		case OwnerAskRunRecord:
			req = WithOwnAsk(req, false)
		}
	}
	if askedWhenSigned(ms, req, now) {
		switch req.OwnerAsk {
		case "":
			req.OwnerAsk, req.OwnerAskWhy = contract.OwnerAskEachCall, "the Card was signed when each call of this tool asked, so each still waits for approval"
		case OwnerAskRunRecord:
			req = WithOwnAsk(req, false)
		}
	}
	if req.K4 && !reachBound(ms, req, now) {
		switch req.OwnerAsk {
		case "":
			req.OwnerAsk, req.OwnerAskWhy = contract.OwnerAskEachCall, "KIFF can't tell who this call reaches, so it waits for approval"
		case OwnerAskRunRecord:
			req = WithOwnAsk(req, false)
		}
	}
	return req
}

// StopsOnly says whether m is a stop on money and nothing more ("never over
// €5"): it holds no total, says it refuses past its limits (one that doesn't
// say is stored as one that asks), and each of its grants
// opens money, caps each call and buys nothing (a purchase rule lets a buy
// run). Its limits refuse what goes past them, and it lets no call run, since
// nothing on it counts them (StoppedOnly). It is the one Card Validate takes
// with no total. A Card KIFF writes with none (Setup's reads) is no stop: it
// opens no money, and decides as it did.
//
// This reads the Card's shape alone. Whether a cap is on the money the tool
// moves is read against the tool when the Card is signed.
func (m Mandate) StopsOnly() bool {
	if len(m.Aggregates) > 0 || len(m.Grants) == 0 || m.OnExceed != OnExceedRefuse {
		return false
	}
	for _, g := range m.Grants {
		if !g.OpensClass(ClassMoney) || len(g.PerAction) == 0 || g.Purchase != nil {
			return false
		}
	}
	return true
}

// StoppedOnly is req asking on every call (contract.OwnerAskEachCall) when every Card
// covering it in force only stops (StopsOnly), whatever the call's class: a
// stop never lets one run by itself. None of them comes home, so the ask is
// refused (withOwnerAsk). Beside any other Card, that Card decides under the
// stop's limits, as it would alone. A request that already
// asks keeps its own ask, and one no Card covers is left as it is.
func StoppedOnly(ms []Mandate, req Request, now time.Time) Request {
	covered := false
	for _, m := range ms {
		if !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		if !m.StopsOnly() {
			return req
		}
		covered = true
	}
	if covered && req.OwnerAsk == "" {
		req.OwnerAsk, req.OwnerAskWhy = contract.OwnerAskEachCall, "the Cards covering this call only stop it past a limit, so none lets it run on its own"
	}
	return req
}

// ownAskStands reports whether req asks its owner on its own, beside a
// run's hold (Request.OwnAsks), once these Cards have answered what they may
// (CardsAnswer's rule).
func ownAskStands(ms []Mandate, req Request, now time.Time) bool {
	return req.OwnAsks && !(req.OwnAsksUnlessCounted && cardsAnswer(ms, req, now))
}

// WithOwnAsk is req also asking its owner on its own (Request.OwnAsks):
// unlessCounted only if every own ask it carries may be answered by a count.
func WithOwnAsk(req Request, unlessCounted bool) Request {
	if !req.OwnAsks {
		req.OwnAsks, req.OwnAsksUnlessCounted = true, unlessCounted
	} else {
		req.OwnAsksUnlessCounted = req.OwnAsksUnlessCounted && unlessCounted
	}
	return req
}

func Opened(m Mandate, req Request) bool {
	about := req.othersRecord()
	for _, g := range m.Grants {
		if g.Action != req.Action {
			continue
		}
		if g.LooksByMark() && (req.Class == ClassIrreversible || req.Class == ClassMoney) {
			return true // the person has this tool on their Card: a call that's more than the look they named asks them (CountedOpening)
		}
		for _, o := range g.Opens {
			if o.Class != req.Class {
				continue
			}
			if o.Argument == "" && !about {
				return true
			}
			if v, ok := req.ClassArgs[o.Argument]; ok && v == o.Value {
				return true
			}
		}
	}
	return false
}
