package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/contract"
)

// Execution permits. A decide request for a call whose
// connection is in verify or relay mode carries a permit request; an
// allowed decision then returns the call's one permit, which the tool or
// relay verifies itself.

// Refusal reasons for permit requests.
const (
	reasonPermitsUnavailable  = "permits_unavailable"
	reasonPermitNeedsID       = "permit_needs_proposal_id"
	reasonPermitInvalid       = "invalid_permit_request"
	reasonPermitAlreadyIssued = "permit_already_issued"
	reasonPermitNotIssued     = "permit_not_issued"
	reasonPermitNoTarget      = "permit_not_configured"
	reasonPermitSubstituted   = "permit_target_mismatch"
	reasonPermitParameters    = "permit_parameters_mismatch"
	reasonPurchaseCard        = "purchase_card_refused"
	reasonPurchasePay         = "purchase_pay_refused"
	reasonPermitNotConsumed   = "permit_not_consumed"
	reasonPermitRequired      = "permit_required"
	reasonPermitBindingLate   = "permit_binding_late"
	reasonPermitUnsignable    = "permit_args_unsignable"
)

// decidedChecker is the part of the mandate authorizer that says whether a
// proposal id was already decided on a Card (mandate.Authorizer.Decided).
type decidedChecker interface {
	Decided(ctx context.Context, tenantID, proposalID string) (bool, error)
}

// WithProposalsPermits installs the permit issuer. Nil leaves permits
// off: a request that asks for one is refused, so nothing runs without.
func WithProposalsPermits(i *permit.Issuer) ProposalsOption {
	return func(h *ProposalsHandler) { h.permits = i }
}

// WithProposalsPermitTargets installs where each action's permit goes. It
// is installed whether or not permits are on: an action with a target is
// decided only with a permit request, so every decision of it records its
// binding at the first decision.
func WithProposalsPermitTargets(t permit.Targets) ProposalsOption {
	return func(h *ProposalsHandler) { h.permitTargets = t }
}

// permitRequired refuses a decide request without a permit request for an
// action connected in verify or relay mode. Otherwise an operation could
// be held, approved and released with no binding, and a later request
// could bind it to another call.
func (h *ProposalsHandler) permitRequired(ctx context.Context, id auth.Identity, prop kiffproposal.ActionProposal, spec domain.Spec) (proposalResponse, bool) {
	if h.permitTargets == nil {
		return proposalResponse{}, false
	}
	// A gateway call whose amount couldn't be read is only ever recorded as
	// blocked (evaluate, amountRefusal): it can't be held or allowed, so
	// nothing needs binding, and it has no amount to ask a permit with.
	if unverified, _ := takeAmountUnverified(spec, prop); unverified {
		return proposalResponse{}, false
	}
	_, ok, err := h.permitTargets.Get(ctx, id.Tenant, cardDomainFor(ctx, spec), prop.ActionName)
	if err != nil {
		h.logger.ErrorContext(ctx, "proposals: permit target unavailable; refusing",
			slog.String("tenant", id.Tenant), slog.String("proposal_id", prop.ID), slog.String("err", err.Error()))
		h.recordRejection(ctx, id, prop, outcomeBlocked, []string{reasonPermitsUnavailable})
		return proposalResponse{ProposalID: prop.ID, Outcome: string(outcomeBlocked), Reasons: []string{reasonPermitsUnavailable},
			Message: "KIFF could not read whether this action needs an execution permit, so it was not authorized; retry later"}, true
	}
	if !ok {
		return proposalResponse{}, false
	}
	h.recordRejection(ctx, id, prop, outcomeInvalid, []string{reasonPermitRequired})
	return proposalResponse{ProposalID: prop.ID, Outcome: string(outcomeInvalid), Reasons: []string{reasonPermitRequired},
		Message: "this action's tool checks KIFF's execution permit, so it is decided only with a permit request (the call's arguments); call it through the KIFF gateway"}, true
}

// coveringKey carries, through one decide request, what the Card check
// found for an allowed call: the Cards that covered it, so the permit can
// name its Card, and whether this request itself consumed the authority.
type coveringKey struct{}

type covering struct {
	ids      []string
	consumed bool
	// approval is the held call whose owner's approval this request
	// redeemed; "" when the Cards' room allowed it.
	approval string
	// toBuy: the Card that buys let it go, as what a purchase needs (classInto).
	toBuy bool
}

func withCoveringSlot(ctx context.Context) context.Context {
	return context.WithValue(ctx, coveringKey{}, &covering{})
}

func recordCovering(ctx context.Context, ids []string, consumed bool, approval string) {
	if approval == "" {
		// A case's pay redeems no hold of its own: the owner's approval of
		// its case is what authorizes it (withPurchaseApproval).
		approval = purchaseApprovalOf(ctx)
	}
	if slot, ok := ctx.Value(coveringKey{}).(*covering); ok {
		slot.ids, slot.consumed, slot.approval = ids, consumed, approval
	}
}

// recordToBuy notes, for the permit, whether the call was decided as what a purchase needs, under the yes to it.
func recordToBuy(ctx context.Context, toBuy bool) {
	if slot, ok := ctx.Value(coveringKey{}).(*covering); ok {
		slot.toBuy = toBuy
	}
}

func coveringOf(ctx context.Context) covering {
	if slot, ok := ctx.Value(coveringKey{}).(*covering); ok {
		return *slot
	}
	return covering{}
}

// permitGate establishes that the permit will sign the call the Card
// evaluates, and binds the operation to it:
//
//   - the tool and audience are the action's target, which the account's
//     owner or an admin configured; a request naming others is refused, and
//     an action with no target gets no permit;
//   - the parameters the Card reads must be exactly the target's governed
//     argument as it appears in the signed arguments, so a caller cannot
//     have the Card judge one amount and the permit carry another;
//   - the binding is stored at the operation's first decision, whatever its
//     outcome, and a later request for the same id naming a different call
//     is refused.
//
// stop is true with the response to send when the request must not be
// evaluated.
func (h *ProposalsHandler) permitGate(ctx context.Context, id auth.Identity, prop kiffproposal.ActionProposal,
	spec domain.Spec, idempotent bool, req permit.Request) (b permit.Binding, resp proposalResponse, stop bool) {
	refuse := func(oc outcome, reason, msg string) (permit.Binding, proposalResponse, bool) {
		h.recordRejection(ctx, id, prop, oc, []string{reason})
		return permit.Binding{}, proposalResponse{ProposalID: prop.ID, Outcome: string(oc), Reasons: []string{reason}, Message: msg}, true
	}
	unavailable := func(err error) (permit.Binding, proposalResponse, bool) {
		h.logger.ErrorContext(ctx, "proposals: permit binding unavailable; refusing",
			slog.String("tenant", id.Tenant), slog.String("proposal_id", prop.ID), slog.String("err", err.Error()))
		return refuse(outcomeBlocked, reasonPermitsUnavailable,
			"KIFF could not check or record what this operation is bound to, so it was not authorized; retry later")
	}
	if h.permits == nil {
		return refuse(outcomeBlocked, reasonPermitsUnavailable,
			"this KIFF deployment does not issue execution permits, so a call that needs one cannot be authorized")
	}
	if !idempotent {
		return refuse(outcomeInvalid, reasonPermitNeedsID,
			"a permit is issued for one operation: send the proposal id that names it")
	}
	// The target is the one in the domain whose Cards authorize this
	// decision (the same domain the Card check uses), so a same-named
	// action in another domain never gets this tool's permit.
	target, ok, err := h.permits.Targets.Get(ctx, id.Tenant, cardDomainFor(ctx, spec), prop.ActionName)
	if err != nil {
		h.logger.ErrorContext(ctx, "proposals: permit target unavailable; refusing",
			slog.String("tenant", id.Tenant), slog.String("proposal_id", prop.ID), slog.String("err", err.Error()))
		return refuse(outcomeBlocked, reasonPermitsUnavailable,
			"KIFF could not read where this action's permit goes, so it was not authorized; retry later")
	}
	if !ok {
		return refuse(outcomeInvalid, reasonPermitNoTarget,
			"this action is not connected in verify or relay mode in this domain, so KIFF issues no permit for it")
	}
	want, err := req.BindingFor(target)
	if errors.Is(err, permit.ErrSubstituted) {
		return refuse(outcomeInvalid, reasonPermitSubstituted,
			"the permit request names another tool or audience than the one this action is connected to")
	}
	if errors.Is(err, permit.ErrUnsignable) {
		return refuse(outcomeInvalid, reasonPermitUnsignable,
			"an argument is a number beyond 2^53 - 1, which a permit cannot sign exactly; send it as a string")
	}
	if err != nil {
		return refuse(outcomeInvalid, reasonPermitInvalid, "the permit request needs the call's arguments as a JSON object")
	}
	// The gateway's own parameters sit beside the governed argument and
	// aren't ones the permit signs: its read of the call's unit
	// (kiff/tafs#138), an amount it couldn't read, the owner's ask, and the
	// call's class (K4, kiff_class and kiff_class_args). Checked without
	// them, as evaluate decides without them and the dedup compares
	// without them. With the class in, every call on a K4 account that
	// carries a permit, a plain read included, was refused here.
	_, governed := takeObservedUnit(spec, prop)
	_, governed = takeLostBefore(true, governed)
	_, governed = takeAmountUnverified(spec, governed)
	_, governed = takeOwnerAsk(spec, governed)
	_, governed = takeClass(ctx, spec, governed)
	if !req.SameGoverned(target, governed.Parameters) {
		return refuse(outcomeInvalid, reasonPermitParameters,
			"the parameters to decide on must be exactly the governed argument in the arguments the permit signs")
	}
	// A purchase's card: signed only with the exact arguments of the case
	// KIFF approved and is executing, within its time (purchase.AllowsCard).
	if target.Tool == purchase.ToolIssueCard {
		if why := h.purchaseCardRefusal(ctx, id.Tenant, req.Arguments); why != "" {
			return refuse(outcomeBlocked, reasonPurchaseCard, why)
		}
	}
	// A case's pay: a browse_pay that carries a purchase is signed only
	// when that purchase is exactly the case's (purchase.AllowsPay): its
	// lease and holder, amount, currency, shop, digest, checkout, delivery
	// and issued card. Any other is refused, never trimmed.
	if contract.IsBrowsePay(target.Tool) {
		if raw, ok := purchaseArgOf(req.Arguments); ok {
			if why := h.purchasePayRefusal(ctx, id.Tenant, raw); why != "" {
				return refuse(outcomeBlocked, reasonPurchasePay, why)
			}
		}
	}
	// A phone line's claim: the balance pays the line's month, or nothing
	// is decided, drawn or claimed (the phone door's §0b condition 7).
	if target.Tool == PhoneClaimTool {
		msg, blocked, err := h.phoneGate(ctx, id.Tenant, req.Arguments)
		if err != nil {
			h.logger.ErrorContext(ctx, "proposals: phone line's credits unread; refusing",
				slog.String("tenant", id.Tenant), slog.String("proposal_id", prop.ID), slog.String("err", err.Error()))
			return refuse(outcomeBlocked, reasonPhoneCredits, "KIFF could not read this account's credits, so no line was claimed; retry later")
		}
		if blocked {
			return refuse(outcomeBlocked, reasonPhoneCredits, msg)
		}
	}
	// The binding is checked before anything is written, under the
	// operation's lock (decide): an operation the Card already decided
	// without a binding (held while its tool was sealed, say) is never
	// bound now, so no request, concurrent or retried, can find a
	// binding made after the owner approved.
	stored, found, err := h.permits.Store.Get(ctx, id.Tenant, prop.ID)
	if err != nil {
		return unavailable(err)
	}
	if !found {
		if dc, ok := h.mandates.(decidedChecker); ok {
			decided, err := dc.Decided(ctx, id.Tenant, prop.ID)
			if err != nil {
				return unavailable(err)
			}
			if decided {
				return refuse(outcomeInvalid, reasonPermitBindingLate,
					"this operation was decided before its tool required an execution permit, so it cannot get one now; make a new call")
			}
		}
		if stored, _, err = h.permits.Bind(ctx, id.Tenant, prop.ID, want); err != nil {
			return unavailable(err)
		}
	}
	if !stored.Same(want) {
		return refuse(outcomeInvalid, "idempotency_key_reuse",
			"this proposal id was already used for a different tool call (tool, arguments or audience differ); use a new id")
	}
	if stored.JTI != "" {
		// One permit per operation: the decision stands, but
		// nothing new is authorized and nothing is drawn.
		return stored, proposalResponse{ProposalID: prop.ID, Outcome: string(outcomeAllowed), Deduplicated: true,
			Reasons: []string{reasonPermitAlreadyIssued}, PermitIssuedAt: timePtr(stored.MintedAt),
			Message: "this operation already received its execution permit; KIFF issues one per operation. Use a new proposal id for a new call"}, true
	}
	return stored, proposalResponse{}, false
}

// mintPermit attaches the operation's one permit to an allowed decision,
// only when this request itself consumed the authority: a fresh draw on
// the Card, or the redeeming of the owner's approval. An answer that
// repeats an earlier authorization (an approval already redeemed) gets no
// permit, so an old approval can never authorize a new call.
// A permit that cannot be minted leaves the decision allowed but
// without one, so the tool refuses to run it: it fails closed.
func (h *ProposalsHandler) mintPermit(ctx context.Context, id auth.Identity, prop kiffproposal.ActionProposal, b permit.Binding, resp *proposalResponse) {
	if outcome(resp.Outcome) != outcomeAllowed {
		return
	}
	cov := coveringOf(ctx)
	if !cov.consumed {
		resp.Reasons = append(resp.Reasons, reasonPermitNotConsumed)
		return
	}
	card := ""
	if len(cov.ids) > 0 {
		card = cov.ids[0]
	}
	if cov.toBuy {
		ctx = permit.WithToBuy(ctx)
	}
	// A phone line's claim: its month is held before its permit, which
	// names the hold; no hold, no permit, so the relay claims nothing.
	if b.Tool == PhoneClaimTool && b.JTI == "" {
		var ok bool
		if ctx, ok = h.holdPhone(ctx, id.Tenant, cov.approval, prop.ID, resp); !ok {
			return
		}
	}
	tok, minted, err := h.permits.Mint(ctx, id.Tenant, prop.ActorID, prop.ID, card, runGrantSubjectOf(ctx), agentRunOf(ctx), cov.approval, b)
	switch {
	case err != nil:
		h.logger.ErrorContext(ctx, "proposals: permit not minted",
			slog.String("tenant", id.Tenant), slog.String("proposal_id", prop.ID), slog.String("err", err.Error()))
		resp.Reasons = append(resp.Reasons, reasonPermitNotIssued)
	case !minted:
		resp.Reasons = append(resp.Reasons, reasonPermitAlreadyIssued)
		if cur, _, err := h.permits.Bind(ctx, id.Tenant, prop.ID, b); err == nil {
			resp.PermitIssuedAt = timePtr(cur.MintedAt)
		}
	default:
		resp.Permit = tok
	}
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

type agentRunKey struct{}

// withAgentRun marks ctx as deciding a call made by run, as the call's
// KIFF-Run header said.
func withAgentRun(ctx context.Context, run string) context.Context {
	return context.WithValue(ctx, agentRunKey{}, run)
}

// agentRunOf is the run ctx decides a call of, or "".
func agentRunOf(ctx context.Context) string {
	s, _ := ctx.Value(agentRunKey{}).(string)
	return s
}

// validAgentRun reports whether run has the form a run id takes: 1 to 128
// letters, digits and . _ : -. Anything else is refused, never signed.
func validAgentRun(run string) bool {
	if len(run) == 0 || len(run) > 128 {
		return false
	}
	for _, c := range run {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == ':', c == '-':
		default:
			return false
		}
	}
	return true
}

// purchaseCardRefusal says why issue_card's arguments get no permit, or "".
type purchaseApprovalKey struct{}

// withPurchaseApproval carries the owner's approval of the case a pay
// executes, for its permit.
func withPurchaseApproval(ctx context.Context, approval string) context.Context {
	if approval == "" {
		return ctx
	}
	return context.WithValue(ctx, purchaseApprovalKey{}, approval)
}

func purchaseApprovalOf(ctx context.Context) string {
	v, _ := ctx.Value(purchaseApprovalKey{}).(string)
	return v
}

// casePayApproval is the owner's approval of the case a pay's purchase
// names, or "" (Card limits decided it, or it can't be read): then the
// permit names none, and planque refuses the pay.
func (h *ProposalsHandler) casePayApproval(ctx context.Context, tenant string, raw json.RawMessage) string {
	if h.purchases == nil {
		return ""
	}
	var a struct {
		Lease struct {
			Case    string `json:"case"`
			Version int    `json:"version"`
		} `json:"lease"`
	}
	if json.Unmarshal(raw, &a) != nil {
		return ""
	}
	approval, err := h.purchases.OwnerApproval(ctx, tenant, a.Lease.Case, a.Lease.Version)
	if err != nil {
		return ""
	}
	return approval
}

// purchaseArgOf is a pay's purchase argument, if its arguments carry one
// (any value, null included: carrying the key is asking to execute a case).
func purchaseArgOf(args json.RawMessage) (json.RawMessage, bool) {
	var a map[string]json.RawMessage
	if json.Unmarshal(args, &a) != nil {
		return nil, false
	}
	raw, ok := a["purchase"]
	return raw, ok
}

// purchasePayRefusal is why a pay's purchase argument isn't its case's, or "".
func (h *ProposalsHandler) purchasePayRefusal(ctx context.Context, tenant string, raw json.RawMessage) string {
	const refused = "a pay carries a purchase only as KIFF built it for the case it approved and is executing, under that execution's lease, within its time; nothing was sent"
	if h.purchasesPaused(ctx) {
		return "purchases are paused right now; nothing was sent"
	}
	if h.purchases == nil {
		return "this KIFF deployment executes no purchases"
	}
	var a struct {
		Lease struct {
			Case    string `json:"case"`
			Version int    `json:"version"`
		} `json:"lease"`
	}
	if json.Unmarshal(raw, &a) != nil || a.Lease.Case == "" || a.Lease.Version <= 0 {
		return refused
	}
	r, checkout, err := h.purchases.Pay(ctx, tenant, a.Lease.Case, a.Lease.Version)
	if err != nil {
		return refused
	}
	if err := purchase.AllowsPay(r, checkout, raw, time.Now()); err != nil {
		return refused
	}
	return ""
}

func (h *ProposalsHandler) purchaseCardRefusal(ctx context.Context, tenant string, args json.RawMessage) string {
	if h.purchasesPaused(ctx) {
		return "purchases are paused right now; no card was made"
	}
	if h.purchases == nil {
		return "this KIFF deployment makes no purchase cards"
	}
	var a struct {
		Case struct {
			CaseID string `json:"case_id"`
		} `json:"case"`
	}
	if json.Unmarshal(args, &a) != nil || a.Case.CaseID == "" {
		return "issue_card's arguments name no purchase case"
	}
	r, err := h.purchases.Latest(ctx, tenant, a.Case.CaseID)
	if err != nil {
		return "KIFF has no approved purchase case for this card"
	}
	if err := purchase.AllowsCard(r, args, time.Now()); err != nil {
		return "a card is made only for the purchase case KIFF approved and is executing, as it is, within its time"
	}
	return ""
}
