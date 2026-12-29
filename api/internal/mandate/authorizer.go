package mandate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Authorizer evaluates a proposal against a subject's mandates and, on
// an allowed outcome, records the draw.
//
// Evaluating and drawing is a read-modify-write. Two proposals arriving
// together could each read the same usage, each find room, and both be
// allowed — taking the total past the limit. The window is small and
// the consequence is precisely what a limit exists to prevent, so the
// pair is held under a per-mandate lock.
type Authorizer struct {
	store  Store
	locker Locker
	now    func() time.Time

	// afterDiscover runs between finding a subject's Cards and locking
	// them, and beforeWrite between deciding and recording the draws.
	// Tests use them to commit a move, or lose a connection, in exactly
	// those gaps.
	afterDiscover func()
	beforeWrite   func()

	// purchaseTerms reads each buying grant's purchase rule as the Card's
	// own terms (KIFF_PURCHASE_TERMS): see ReadsPurchaseTerms.
	purchaseTerms bool
}

// ReadsPurchaseTerms sets whether a purchase (Request.PurchaseAmount) is
// drawn on its Card's own ledger: each buying grant's rule in the
// purchase's currency read as the Card's terms (WithPurchaseTerms), beside
// its own, under the Card's lock. Off, the purchase's case decides as before.
func (a *Authorizer) ReadsPurchaseTerms(on bool) { a.purchaseTerms = on }

// PurchaseTermsRead says whether a buying grant's rule is read as its Card's
// terms (ReadsPurchaseTerms).
func (a *Authorizer) PurchaseTermsRead() bool { return a.purchaseTerms }

// NewAuthorizer returns nil when store is nil, so a caller can treat
// "no mandate store" as "this deployment has no mandates" rather than
// having to nil-check at every call site.
//
// A nil locker means NoLock, which is correct for a single process and
// wrong across replicas. Production passes idempotency.AdvisoryLocker.
func NewAuthorizer(store Store, locker Locker, now func() time.Time) *Authorizer {
	if store == nil {
		return nil
	}
	if locker == nil {
		locker = NoLock{}
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Authorizer{store: store, locker: locker, now: now}
}

// Authorize decides whether a proposal fits within the subject's
// mandates, and records the draw when it does.
//
// The contract the decide path depends on:
//
//   - A returned error means the answer could not be established, and
//     the caller MUST refuse. This is the opposite default to the
//     billing limiter; see ErrUsageUnavailable.
//   - A Decision with Allowed() false means refuse, with Reason
//     carrying something a person can act on.
//   - Allowed() true means the draw has already been recorded. There is
//     no separate commit step, and no window in which an authorization
//     exists without having consumed budget.
//
// The draw is recorded at authorization rather than at execution,
// because nothing reports execution back. That over-counts
// when an integrator does not run what it was authorized for, which is
// the correct direction to be wrong in: the alternative under-counts,
// and a limit that can be exceeded is not a limit.
func (a *Authorizer) Authorize(ctx context.Context, tenantID, proposalID string, req Request) (Decision, error) {
	if a == nil {
		return Decision{Outcome: OutcomeNotCovered}, nil
	}
	now := a.now()

	// A proposal id that already drew on a card is spent. A
	// genuine retry of that authorization never gets here: the decide
	// path answers it from the recorded decision first. So an id with a
	// draw reaching Authorize is either a reuse or a retry whose cached
	// answer could not be read, and neither can be told apart from a
	// different request under the same id. Refuse both, whatever the
	// cards, entity or amount are now, and leave the draw untouched.
	// Re-evaluating would exclude the old draw, find room, and overwrite
	// it: a new allowed the ledger counts as the same single draw.
	//
	// Asked before anything about the subject's own cards: the id is
	// spent tenant-wide, so a subject with no cards at all cannot reuse
	// it either. Returning not_covered first would hand a spent id a
	// fresh allowed on any action that does not require a card.
	// An owner-approved exception already used under this id: an
	// identical retry gets the same authorization back (one grant
	// consumed, one ledger entry, a caller whose response was lost
	// recovers it); a different request under the id is refused.
	// Consumed is terminal, so reading it outside the locks is safe.
	if proposalID != "" {
		ex, found, err := a.store.GetException(ctx, tenantID, proposalID)
		if err != nil {
			return Decision{}, fmt.Errorf("%w: exception for proposal %s: %v", ErrUsageUnavailable, proposalID, err)
		}
		if found && ex.Status == ExceptionConsumed {
			if !ex.Matches(req) {
				return proposalReusedForException(proposalID), nil
			}
			return redeemedDecision(ex), nil
		}
	}

	if proposalID != "" {
		prior, err := a.store.ProposalDraws(ctx, tenantID, proposalID)
		if err != nil {
			return Decision{}, fmt.Errorf("%w: prior draws for proposal %s: %v", ErrUsageUnavailable, proposalID, err)
		}
		if len(prior) > 0 {
			// Redemption commits its draws and consumed answer atomically. It
			// may have committed between the first answer read and this lookup.
			ex, found, err := a.store.GetException(ctx, tenantID, proposalID)
			if err != nil {
				return Decision{}, fmt.Errorf("%w: reread consumed approval: %v", ErrUsageUnavailable, err)
			}
			if found && ex.Status == ExceptionConsumed {
				if !ex.Matches(req) {
					return proposalReusedForException(proposalID), nil
				}
				return redeemedDecision(ex), nil
			}
			first := prior[0]
			for _, d := range prior[1:] {
				if d.DrawnAt.Before(first.DrawnAt) {
					first = d
				}
			}
			return Decision{
				Outcome:   OutcomeProposalReused,
				MandateID: first.MandateID,
				Reason: fmt.Sprintf("proposal id %s already drew on mandate %s at %s; a new authorization needs a new proposal id",
					proposalID, first.MandateID, first.DrawnAt.UTC().Format(time.RFC3339)),
			}, nil
		}
	}

	// Every mandate naming the subject, including lapsed ones: Evaluate
	// has to see a revoked mandate to report it, rather than mistaking
	// it for no mandate at all.
	//
	// Discover, lock, re-read. The Cards
	// are found before any lock is held, so by the time the locks are
	// taken a Card may have moved to another holder, been revoked, or a
	// new one issued. Every Card found is locked, in a stable order; the
	// set is read again under the locks and must be the same set, or
	// discovery starts over. Reading the terms under the lock is what
	// stops a request that found the old holder from drawing after a
	// move committed.
	if cl, ok := a.store.(CardLocker); ok {
		return a.authorizeInTx(ctx, cl, tenantID, proposalID, req, now)
	}
	// A step that must commit with the decision has no transaction to run
	// in here: the call is refused before anything is decided or drawn.
	if req.Along != nil {
		return Decision{}, &AlongError{Err: ErrNoCardTransaction}
	}
	ms, release, err := a.lockCards(ctx, tenantID, req.Subject)
	if err != nil {
		return Decision{}, err
	}
	defer release()
	d, err := a.decide(ctx, a.store, ms, tenantID, proposalID, req, now)
	if err != nil {
		return Decision{}, err
	}
	if err := a.along(ctx, a.store, req, d); err != nil {
		return Decision{}, err
	}
	return d, nil
}

// Cards lists the account's Cards, as the decide path reads them to say
// a hold's limits in their units.
func (a *Authorizer) Cards(ctx context.Context, tenantID string) ([]Mandate, error) {
	return a.store.List(ctx, tenantID)
}

// Decided reports whether a proposal id has already been decided on a
// Card: it drew, or it has an exception (held, approved, consumed,
// rejected or expired). The permit gate refuses to bind such an id for
// the first time, so a call held before its tool moved to
// verify mode cannot be released with other arguments.
func (a *Authorizer) Decided(ctx context.Context, tenantID, proposalID string) (bool, error) {
	if a == nil || proposalID == "" {
		return false, nil
	}
	if _, found, err := a.store.GetException(ctx, tenantID, proposalID); err != nil || found {
		return found, err
	}
	draws, err := a.store.ProposalDraws(ctx, tenantID, proposalID)
	return len(draws) > 0, err
}

// errCardsChanged rolls back a Card transaction whose re-read found a
// different set of Cards than discovery did.
var errCardsChanged = errors.New("mandate: cards changed while being locked")

// authorizeInTx is Authorize for a store that locks Cards inside the
// transaction that writes the ledger. The re-read, the usage the
// decision is based on and the draws are all on that one transaction,
// holding the Cards' locks until it commits. If the connection is lost
// the locks and the uncommitted draws go together, and the commit error
// makes the answer a refusal: an authorization whose draw may not have
// been recorded is never returned as allowed.
func (a *Authorizer) authorizeInTx(ctx context.Context, cl CardLocker, tenantID, proposalID string, req Request, now time.Time) (Decision, error) {
	for attempt := 0; attempt < lockAttempts; attempt++ {
		found, err := a.store.ForSubject(ctx, tenantID, req.Subject)
		if err != nil {
			return Decision{}, fmt.Errorf("%w: load mandates: %v", ErrUsageUnavailable, err)
		}
		if len(found) == 0 {
			// Nothing covers this subject. Permissions already decided
			// whether it may act at all.
			return Decision{Outcome: OutcomeNotCovered}, nil
		}
		if a.afterDiscover != nil {
			a.afterDiscover()
		}
		ids := make([]string, 0, len(found))
		for _, m := range found {
			ids = append(ids, m.ID)
		}
		var d Decision
		err = cl.WithCards(ctx, tenantID, ids, func(tx CardTx) error {
			locked, err := tx.ForSubject(ctx, tenantID, req.Subject)
			if err != nil {
				return fmt.Errorf("%w: reload mandates: %v", ErrUsageUnavailable, err)
			}
			if !sameCards(found, locked) {
				return errCardsChanged
			}
			if d, err = a.decide(ctx, tx, locked, tenantID, proposalID, req, now); err != nil {
				return err
			}
			return a.along(ctx, tx, req, d)
		})
		var along *AlongError
		switch {
		case errors.Is(err, errCardsChanged):
			continue
		case errors.As(err, &along):
			return Decision{}, err
		case errors.Is(err, ErrUsageUnavailable):
			return Decision{}, err
		case err != nil:
			return Decision{}, fmt.Errorf("%w: card transaction for proposal %s: %v", ErrUsageUnavailable, proposalID, err)
		}
		return d, nil
	}
	return Decision{}, fmt.Errorf("%w: the cards for %s kept changing while being locked", ErrUsageUnavailable, req.Subject)
}

// decide evaluates a request against Cards already read under their
// locks and records its draws through tx, which is the Card transaction
// or, for a store without one, the store itself.
func (a *Authorizer) decide(ctx context.Context, tx CardTx, ms []Mandate, tenantID, proposalID string, req Request, now time.Time) (Decision, error) {
	if len(ms) == 0 {
		// Nothing covers this subject. Permissions already decided
		// whether it may act at all.
		return Decision{Outcome: OutcomeNotCovered}, nil
	}

	// This proposal's own earlier draws are excluded, so a retry
	// recomputes the same answer instead of being refused by itself.
	usage := usageFor(ctx, tx, tenantID, proposalID)

	// The exception already held for this proposal, if any, read under
	// the Card locks.
	fp := RequestFingerprint(req)
	var ex Exception
	var found bool
	if proposalID != "" {
		var err error
		ex, found, err = tx.GetException(ctx, tenantID, proposalID)
		if err != nil {
			return Decision{}, fmt.Errorf("%w: exception for proposal %s: %v", ErrUsageUnavailable, proposalID, err)
		}
	}
	// Refused before it could be sent (the gateway read the invoice again on
	// the approved retry and refused it): nothing is drawn or held, and a
	// hold still open for this call is closed with that reason, so the owner
	// isn't left with a hold that can lead to nothing.
	if req.RefusedBeforeSend != "" {
		if found && ex.Matches(req) && (ex.Status == ExceptionHeld || ex.Status == ExceptionApproved) && !ex.Expired(now) {
			resolve(&ex, ExceptionInvalidated, "", now)
			ex.Reason = ReasonRefusedBeforeSend
			if err := tx.SaveException(ctx, ex); err != nil {
				return Decision{}, fmt.Errorf("%w: %v", ErrUsageUnavailable, err)
			}
		}
		return Decision{Outcome: OutcomeRefusedBeforeSend, ExceptionID: ex.ID,
			Reason: "refused before it could be sent (" + req.RefusedBeforeSend + "); nothing was authorized"}, nil
	}
	if found {
		if !ex.Matches(req) {
			return proposalReusedForException(proposalID), nil
		}
		// Withdrawn by its agent: refused for good, like a
		// rejection. Never re-decided, so a retry can neither hold it again
		// nor let it through once it fits the Card, and the record stays
		// withdrawn.
		if ex.Withdrawn() {
			return withdrawnDecision(ex), nil
		}
		// Asked about one invoice, answered (or not yet) for it: if what the
		// gateway reads now differs (a draft edited after the hold), the
		// answer doesn't apply. The call ends unsent, for good; a new call
		// is held anew with what it says now.
		if ex.AskChanged() {
			return askChangedDecision(ex), nil
		}
		if (ex.Status == ExceptionHeld || ex.Status == ExceptionApproved) && askValuesDiffer(ex, req) {
			resolve(&ex, ExceptionInvalidated, "", now)
			ex.Reason = ReasonAskChanged
			if err := tx.SaveException(ctx, ex); err != nil {
				return Decision{}, fmt.Errorf("%w: %v", ErrUsageUnavailable, err)
			}
			return askChangedDecision(ex), nil
		}
		if ex.Status == ExceptionApproved && ex.AccountingVersion == 0 {
			requireFreshConsent(&ex)
			if ex.Expired(now) {
				expire(&ex)
			} else {
				cards := make(map[string]Mandate, len(ms))
				for _, m := range ms {
					cards[m.ID] = m
				}
				if reason := grantStillStands(ex, cards, now); reason != "" {
					resolve(&ex, ExceptionInvalidated, "", now)
					ex.Reason = reason
				}
			}
			if err := tx.SaveException(ctx, ex); err != nil {
				return Decision{}, fmt.Errorf("%w: preserve legacy consent: %v", ErrUsageUnavailable, err)
			}
			if ex.Status == ExceptionExpired {
				return ownerExpired(ex), nil
			}
			if ex.Status == ExceptionHeld {
				d := ownerRequired(ex)
				d.Reason = ex.Reason
				return d, nil
			}
		}
		switch ex.Status {
		case ExceptionConsumed:
			return redeemedDecision(ex), nil
		case ExceptionRejected:
			return Decision{Outcome: OutcomeOwnerRejected, ExceptionID: ex.ID, Breaches: ex.Breaches, Refusal: ex.Refusal,
				Reason: "the card's owner rejected this action; nothing was authorized"}, nil
		}
		// Not answered before the hold expired: refused, and
		// for good. It is not re-decided, even if it would fit the Card
		// now; a new attempt is a new proposal, held anew. Expiry has no
		// write of its own, so the first retry after it records it.
		if ex.Expired(now) {
			if ex.Status != ExceptionExpired {
				expire(&ex)
				if err := tx.SaveException(ctx, ex); err != nil {
					return Decision{}, fmt.Errorf("%w: %v", ErrUsageUnavailable, err)
				}
			}
			return ownerExpired(ex), nil
		}
		if ex.Status == ExceptionApproved && ex.ExternalAnswer != nil {
			reader := any(tx)
			if _, ok := reader.(externalGrantReader); !ok {
				reader = a.store
			}
			if err := lockExternalApprovalPolicy(ctx, reader, ex); err != nil {
				return Decision{}, fmt.Errorf("%w: external policy lock: %v", ErrUsageUnavailable, err)
			}
			changed, err := refreshExternalApproval(ctx, reader, &ex, now)
			if err != nil {
				return Decision{}, fmt.Errorf("%w: external approval: %v", ErrUsageUnavailable, err)
			}
			if changed {
				if err := tx.SaveException(ctx, ex); err != nil {
					return Decision{}, err
				}
				if ex.Status == ExceptionExpired {
					return ownerExpired(ex), nil
				}
			}
		}
		switch ex.Status {
		case ExceptionHeld, ExceptionApproved:
			// The Cards it names must still be in force and held by this
			// subject, read here under their locks. Revocation and moves
			// withdraw it when they commit; expiry has no write of its
			// own, so it is withdrawn here, before anything is decided.
			held := make(map[string]Mandate, len(ms))
			for _, m := range ms {
				held[m.ID] = m
			}
			if reason := grantStillStands(ex, held, now); reason != "" {
				resolve(&ex, ExceptionInvalidated, "", now)
				ex.Reason = reason
				if err := tx.SaveException(ctx, ex); err != nil {
					return Decision{}, fmt.Errorf("%w: %v", ErrUsageUnavailable, err)
				}
			}
		}
	}

	// What it waited to hear of became known on another way (the app found it, or proved that it did nothing): it's decided
	// anew, as after an answer.
	if found && ex.Status == ExceptionHeld && ex.WaitsOnLost() && !req.waitsOnLost() {
		resolve(&ex, ExceptionChanged, "", now)
		ex.Reason = "what became of the earlier call is known"
	}

	if found && ex.Status == ExceptionHeld && ex.LegacyApproval != nil && ex.ResolvedAt == nil {
		d := ownerRequired(ex)
		d.Reason = ex.Reason
		return d, nil
	}

	// A retry never asks less than its hold: the owner ask a call was held
	// with stays on it, whatever the retry carries. A code the gateway reads
	// from the tool comes back on every retry; one a run asked for (KIFF-Hold)
	// may not, and without any the call would fit the Card and go with no
	// one's yes. Another code in its place (an unreviewed call's own, from
	// classInto) still asks, but would reword what the owner was asked. An
	// approved hold is then redeemed as asked.
	// It keeps the hold's terms too: a retry whose own code may be answered
	// by a count never lets a count answer the hold's. A retry sent without
	// the run's hold keeps its own ask beside it (Request.OwnAsks), so a
	// Card set to stop refuses it as it would the first call.
	if found && ex.Request.OwnerAsk != "" && (ex.Status == ExceptionHeld || ex.Status == ExceptionApproved) {
		if ex.Request.OwnerAsk == OwnerAskRunRecord && req.OwnerAsk != "" && req.OwnerAsk != OwnerAskRunRecord {
			req = WithOwnAsk(req, req.OwnerAskUnlessCounted)
		}
		if ex.Request.OwnAsks {
			req = WithOwnAsk(req, ex.Request.OwnAsksUnlessCounted)
		}
		req.OwnerAsk, req.OwnerAskWhy, req.OwnerAskUnlessCounted = ex.Request.OwnerAsk, ex.Request.OwnerAskWhy, ex.Request.OwnerAskUnlessCounted
		if len(req.OwnerAskValues) == 0 {
			req.OwnerAskValues = ex.Request.OwnerAskValues
		}
	}

	// A held send keeps its recipient check: a retry that carries none (a
	// poll that didn't read the mailbox again) is decided on the hold's own
	// reading, never on less.
	if found && ex.Request.RecipientChecked && !req.RecipientChecked && (ex.Status == ExceptionHeld || ex.Status == ExceptionApproved) {
		req.RecipientChecked, req.RecipientWroteAt = true, ex.Request.RecipientWroteAt
	}
	if found && ex.Request.ReachesUnbound && (ex.Status == ExceptionHeld || ex.Status == ExceptionApproved) {
		req.ReachesUnbound = true
		if req.ReachesBy == "" {
			req.ReachesBy = ex.Request.ReachesBy
		}
	}

	if a.purchaseTerms {
		ms, req = purchaseTermsFor(ms, req)
	}
	req = StoppedOnly(ms, CardsAnswer(ms, req, now), now)
	d, err := Evaluate(ms, req, usage, now)
	if err != nil {
		return Decision{}, err
	}
	d = ownerAsks(d, req)
	lost := req.waitsOnLost() && proposalID != "" && d.Outcome != OutcomeNotCovered
	if req.NobodyWaits && d.Allowed() && countedForOwner(ms, req, now) {
		return Decision{Outcome: OutcomeCounted}, nil
	}
	if d.Allowed() && d.Outcome != OutcomeNotCovered && !lost {
		// It fits the Cards as they stand: the owner changed a Card, or
		// the window reset since it came home. It draws like any other
		// authorized action, and the exception leaves the owner's queue.
		if found && ex.Status != ExceptionChanged {
			resolve(&ex, ExceptionChanged, "", now)
			ex.Reason = "fits the card as it now stands"
		}
		if found {
			if err := tx.SaveException(ctx, ex); err != nil {
				return Decision{}, fmt.Errorf("%w: %v", ErrUsageUnavailable, err)
			}
		}
		return a.drawAll(ctx, tx, ms, nil, tenantID, proposalID, req, now, d)
	}
	if !d.Allowed() && !ownerBreach(d.Outcome) || proposalID == "" {
		return d, nil
	}

	breaches, ok, err := Breaches(ms, req, usage, now)
	if err != nil {
		return Decision{}, err
	}
	if ok && req.OwnerAsk != "" {
		breaches = withOwnerAsk(breaches, ms, req, now)
	}
	if (!ok || len(breaches) == 0) && !lost {
		return d, nil
	}

	// Refuse takes precedence: a Card whose owner chose "it stops"
	// refuses, as does a purchase past its rule's own terms, and approving
	// an exception can never waive either. The run's
	// own hold isn't the Card's to stop: it comes home (see refuses).
	byID := make(map[string]Mandate, len(ms))
	for _, m := range ms {
		byID[m.ID] = m
	}
	spareHold := !ownAskStands(ms, req, now)
	for _, b := range breaches {
		// Past a purchase rule's own terms, on any Card: never held, never
		// waived (purchaseTerm).
		if refuses(b, byID[b.MandateID], spareHold) || req.purchaseTerm(b) {
			return Decision{Outcome: b.Outcome, MandateID: b.MandateID, Quantity: b.Quantity,
				Limit: b.Limit, Used: b.Used, Draw: b.Draw, Reason: b.Reason}, nil
		}
	}
	// A refund case's own read (Request.CaseRead): what is left here only
	// asks its owner, and that read is never held, since its answer stays in
	// KIFF and the refund it serves is decided after it. The Cards it would
	// have asked on don't draw it, so it never counts toward the lookups'
	// totals; every other covering Card draws it as any call.
	if req.CaseRead {
		return a.drawAll(ctx, tx, ms, breachedIDs(breaches), tenantID, proposalID, req, now,
			Decision{Outcome: OutcomeWithinLimit, Reason: ReasonCaseReadUnasked})
	}

	if lost {
		// Nothing refuses it. It waits to hear what became of the first, before anything its Cards would ask, and before an
		// approval it has already is used.
		breaches = lostBreaches(ms, req, now)
	}

	if found && ex.Status == ExceptionApproved && !lost {
		// Approve once, used now. It still stands only if every Card it
		// named is in force and held by this subject (read under their
		// locks), and nothing outside the approved set is breached.
		if reason := grantStillStands(ex, byID, now); reason != "" {
			ex.Status, ex.Reason = ExceptionInvalidated, reason
		} else if !strings.EqualFold(ex.Request.AmountUnit, req.AmountUnit) {
			// The yes was to an amount in one currency. In another, or in one nobody says now, it's another question:
			// its owner is asked it, below.
			ex.Reason = "the amount's currency isn't the one its owner was asked about"
		} else if reviewedThresholds(breaches, ex.Breaches) && unwaivedCumulative(breaches, ex.Breaches) {
			// Approval reserved no room. Keep the reviewed answer unconsumed;
			// the locked redemption must wait for a deliberate revision or
			// normal window aging, never waive the total or send anything.
			return approvedNoRoom(ex, breaches), nil
		} else if reviewedThresholds(breaches, ex.Breaches) {
			return a.redeem(ctx, tx, ms, ex, breaches, tenantID, proposalID, req, now)
		}
	}

	// Hold it for the owner. Observe mode reports without holding: the
	// caller executes anyway, so there is nothing to answer.
	expires := holdExpiry(breaches, byID, now)
	e := Exception{
		ID: ExceptionID(tenantID, proposalID), TenantID: tenantID, ProposalID: proposalID,
		Subject: req.Subject, Action: req.Action, EntityID: req.EntityID, Fingerprint: fp,
		Request: req, Breaches: breaches, Status: ExceptionHeld, CreatedAt: now, ExpiresAt: &expires,
		AccountingVersion: CumulativeAccountingVersion,
	}
	if req.Observe || req.AsksNoOne || req.TrialDraft != "" {
		// A trial's call, or a practice run's read, never waits for its owner
		// (the owner's (A)): it's told it would be asked, and nothing is held.
		return ownerRequired(e), nil
	}
	if req.ConnectionFirst && !found {
		return Decision{Outcome: OutcomeConnectionFirst}, nil
	}
	if found && (ex.Status == ExceptionHeld || ex.Status == ExceptionApproved) {
		// A retry of a held action: it keeps its place and its expiry, so
		// retrying never buys more time.
		e.CreatedAt, e.ExpiresAt = ex.CreatedAt, ex.ExpiresAt
		e.Count, e.LastAt = ex.Count, ex.LastAt
		e.LegacyApproval = ex.LegacyApproval
	}
	if found {
		if ex.Status == ExceptionHeld && ex.ExternalAnswer != nil && ex.ExternalAnswer.Decision == "defer" && ReviewState(e) == ReviewState(ex) {
			// An identical retry is still the review the service deferred.
			// Keep its evidence; it grants no authority and buys no time.
			e.ExternalAnswer = ex.ExternalAnswer
		} else {
			preserveApproval(&ex)
		}
		e.PriorApprovals = ex.PriorApprovals
		e.LegacyApproval = ex.LegacyApproval
	}
	if e.Expired(now) {
		expire(&e)
	}
	if err := tx.SaveException(ctx, e); err != nil {
		return Decision{}, fmt.Errorf("%w: hold exception for proposal %s: %v", ErrUsageUnavailable, proposalID, err)
	}
	if e.Status == ExceptionExpired {
		return ownerExpired(e), nil
	}
	d = ownerRequired(e)
	d.NewlyHeld = !(found && ex.Status == ExceptionHeld)
	if d.NewlyHeld {
		d.NextSteps = NextStepsFor(e, ms)
	}
	return d, nil
}

// drawAll writes the draws for every covering Card not in skip, and
// returns d. The same all-or-nothing, same-Cards rule as always.
func (a *Authorizer) drawAll(ctx context.Context, tx CardTx, ms []Mandate, skip map[string]bool, tenantID, proposalID string, req Request, now time.Time, d Decision) (Decision, error) {
	draws := drawsFor(ms, skip, tenantID, proposalID, req, now)
	if len(draws) > 0 {
		if a.beforeWrite != nil {
			a.beforeWrite()
		}
		if err := tx.RecordAll(ctx, draws); err != nil {
			if errors.Is(err, ErrProposalSpent) {
				// Lost a race to another authorization under the same
				// id, which the lookup above could not yet see.
				return Decision{
					Outcome: OutcomeProposalReused,
					Reason:  fmt.Sprintf("proposal id %s was authorized by another request at the same time; a new authorization needs a new proposal id", proposalID),
				}, nil
			}
			return Decision{}, fmt.Errorf("%w: record draws for proposal %s: %v", ErrUsageUnavailable, proposalID, err)
		}
	}
	d.Consumed = true
	return d, nil
}

// ErrNoCardTransaction: a Request.Along was asked of a store that decides
// with no Card transaction, so it can't commit with the decision.
var ErrNoCardTransaction = errors.New("mandate: no Card transaction for a step that commits with the decision")

// AlongError is a Request.Along that failed: the decision's draws and
// exception it ran beside were rolled back, and nothing was allowed. Err is
// the Along's own error.
type AlongError struct{ Err error }

func (e *AlongError) Error() string { return "mandate: along the draws: " + e.Err.Error() }
func (e *AlongError) Unwrap() error { return e.Err }

// along runs req.Along in tx with d, the decision made there, before the
// transaction commits.
func (a *Authorizer) along(ctx context.Context, tx CardTx, req Request, d Decision) error {
	if req.Along == nil {
		return nil
	}
	if err := req.Along(ctx, tx, d); err != nil {
		return &AlongError{Err: err}
	}
	return nil
}

// redeem uses a reviewed per-action waiver once. Every applicable Card
// draws its full quantities; exception entries record provenance only.
func (a *Authorizer) redeem(ctx context.Context, tx CardTx, ms []Mandate, ex Exception, breaches []Breach, tenantID, proposalID string, req Request, now time.Time) (Decision, error) {
	breached := breachedIDs(breaches)
	ex.Covering = nil
	for _, m := range ms {
		if appliesTo(m, req) && m.Active(now) {
			ex.Covering = append(ex.Covering, m.ID)
		}
	}
	draws := drawsFor(ms, nil, tenantID, proposalID, req, now)
	var entries []ExceptionEntry
	for _, draw := range draws {
		if !breached[draw.MandateID] {
			continue
		}
		entries = append(entries, ExceptionEntry{TenantID: tenantID, ExceptionID: ex.ID, MandateID: draw.MandateID,
			Subject: req.Subject, ProposalID: proposalID, QuantityKey: draw.QuantityKey, Amount: draw.Amount, RecordedAt: now,
			Action: req.Action, EntityID: req.EntityID, AccountingVersion: CumulativeAccountingVersion})
	}
	if a.beforeWrite != nil {
		a.beforeWrite()
	}
	if err := tx.Redeem(ctx, ex, draws, entries, now); err != nil {
		if errors.Is(err, ErrProposalSpent) {
			return proposalReusedForException(proposalID), nil
		}
		return Decision{}, fmt.Errorf("%w: redeem exception %s: %v", ErrUsageUnavailable, ex.ID, err)
	}
	d := redeemedDecision(ex)
	d.Consumed = true // this request turned the approval into a draw
	return d, nil
}

// countedForOwner says whether req would use some of a total that its owner set. KIFF's own ceiling is none.
func countedForOwner(ms []Mandate, req Request, now time.Time) bool {
	theirs := make([]Mandate, len(ms))
	for i, m := range ms {
		m.Aggregates = slices.DeleteFunc(slices.Clone(m.Aggregates), Aggregate.Guard)
		theirs[i] = m
	}
	return len(drawsFor(theirs, nil, "", "", req, now)) > 0
}

// drawsFor is one draw per aggregate of every covering, in-force Card
// not in skip: exactly the Cards the decision was made with, so a Card for another domain, environment or state never draws.
func drawsFor(ms []Mandate, skip map[string]bool, tenantID, proposalID string, req Request, now time.Time) []Draw {
	var draws []Draw
	indexes := map[string]int{}
	for _, m := range ms {
		if skip[m.ID] || !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		for _, agg := range m.Aggregates {
			q, _, applies, named := agg.Quantity.forCall(m, req)
			if !applies || !named {
				continue // an owner's approval of an unnamed call draws on no item
			}
			amount := DrawFor(agg.Quantity, req.Parameters)
			if amount == 0 {
				continue
			}
			terms := chargedLimit(agg, m, now)
			id := key(m.ID, q.Key())
			if i, exists := indexes[id]; exists {
				draws[i].ChargedLimits = append(draws[i].ChargedLimits, terms)
				if draws[i].Measure != terms.Measure {
					draws[i].Measure = ""
				}
				if draws[i].Window != terms.Window {
					draws[i].Window, draws[i].WindowStart = "", time.Time{}
				}
				continue
			}
			indexes[id] = len(draws)
			draws = append(draws, Draw{
				MandateID:         m.ID,
				TenantID:          tenantID,
				Subject:           req.Subject,
				ProposalID:        proposalID,
				QuantityKey:       q.Key(),
				Amount:            amount,
				DrawnAt:           now,
				Action:            req.Action,
				EntityID:          req.EntityID,
				Measure:           agg.EffectiveMeasure(),
				AccountingVersion: CumulativeAccountingVersion,
				Window:            agg.Window,
				WindowStart:       terms.WindowStart,
				ChargedLimits:     []ChargedLimit{terms},
			})
		}
	}
	return draws
}

// grantStillStands checks, under the Card locks, that every Card an
// approval named is still in force and held by the requesting subject.
// ms is what this subject holds now; a Card moved away is missing from
// it. "" means the approval stands; otherwise the invalidation reason.
func grantStillStands(ex Exception, held map[string]Mandate, now time.Time) string {
	// A card_unit ask names no Card and grants nothing: changing the Card
	// is what closes it (CloseCardUnit, ChangeCard).
	if ex.KindOf() == KindCardUnit {
		return ""
	}
	for _, id := range ex.MandateIDs() {
		m, ok := held[id]
		switch {
		case !ok:
			return "holder_changed"
		case m.RevokedAt != nil && !now.Before(*m.RevokedAt):
			return "card_revoked"
		case !m.Active(now):
			return "card_expired"
		}
	}
	return ""
}

func redeemedDecision(ex Exception) Decision {
	if ex.AccountingVersion >= CumulativeAccountingVersion {
		return Decision{Outcome: OutcomeWithinLimit, ExceptionID: ex.ID, Breaches: ex.Breaches, Covering: ex.Covering,
			Reason: "approved once by the Card's owner; full quantities count against every applicable cumulative budget"}
	}
	return Decision{Outcome: OutcomeWithinLimit, ExceptionID: ex.ID, Breaches: ex.Breaches, Covering: ex.MandateIDs(),
		Reason: "approved once by the card's owner, outside the card; the card's balance is unchanged"}
}

// askChangedDecision is a call whose ask's facts changed after its hold.
func askChangedDecision(e Exception) Decision {
	return Decision{Outcome: OutcomeAskChanged, ExceptionID: e.ID, Breaches: e.Breaches,
		Reason: "what the owner was asked about changed before this call was sent, so their answer doesn't apply; nothing was authorized"}
}

// withdrawnDecision is a retry of a call its agent withdrew.
func withdrawnDecision(e Exception) Decision {
	return Decision{Outcome: OutcomeWithdrawn, ExceptionID: e.ID, Breaches: e.Breaches,
		Reason: "its agent withdrew this call when its run was cancelled; nothing was authorized"}
}

// ownerExpired is the decision for a hold nobody answered in time.
func ownerExpired(e Exception) Decision {
	d := Decision{Outcome: OutcomeOwnerExpired, ExceptionID: e.ID, Breaches: e.Breaches, ExceptionExpiresAt: e.ExpiresAt,
		Reason: "nobody answered this action before its hold expired; nothing was authorized"}
	if e.ExpiresAt != nil {
		d.Reason = "nobody answered this action before its hold expired at " + e.ExpiresAt.UTC().Format(time.RFC3339) +
			"; nothing was authorized"
	}
	return d
}

func proposalReusedForException(proposalID string) Decision {
	return Decision{Outcome: OutcomeProposalReused,
		Reason: fmt.Sprintf("proposal id %s was already decided for a different request; a new action needs a new proposal id", proposalID)}
}

// Covers reports whether the request's subject holds any card granting
// its action, in any entity state and in force or not. It records
// nothing, so the decide path can ask it before the idempotency cache
// and before the entity's state is known: an unbound credential must
// not act as an agent that holds a card for the action, whether this
// proposal would draw on it or a replay would return a decision that
// did.
//
// An error means coverage could not be established; the caller must
// refuse, as for Authorize.
func (a *Authorizer) Covers(ctx context.Context, tenantID string, req Request) (bool, error) {
	if a == nil {
		return false, nil
	}
	ms, err := a.store.ForSubject(ctx, tenantID, req.Subject)
	if err != nil {
		return false, fmt.Errorf("%w: load mandates: %v", ErrUsageUnavailable, err)
	}
	return AnyGrantsAction(ms, req), nil
}

// KindClass is the class the call is decided by once the owner's signed
// kinds are read (KindClass over the subject's Cards).
func (a *Authorizer) KindClass(ctx context.Context, tenantID string, req Request) (string, error) {
	if a == nil {
		return req.Class, nil
	}
	ms, err := a.store.ForSubject(ctx, tenantID, req.Subject)
	if err != nil {
		return "", fmt.Errorf("%w: load mandates: %v", ErrUsageUnavailable, err)
	}
	return KindClass(ms, req, a.now()), nil
}

// lockAttempts bounds how often discovery restarts when the Card set
// keeps changing under it. Past that the answer cannot be established,
// and the check fails closed.
const lockAttempts = 3

// lockCards returns the subject's Cards read under their per-Card
// locks, and the release for those locks. An empty set holds no lock.
func (a *Authorizer) lockCards(ctx context.Context, tenantID, subject string) ([]Mandate, func(), error) {
	noop := func() {}
	for attempt := 0; attempt < lockAttempts; attempt++ {
		found, err := a.store.ForSubject(ctx, tenantID, subject)
		if err != nil {
			return nil, noop, fmt.Errorf("%w: load mandates: %v", ErrUsageUnavailable, err)
		}
		if len(found) == 0 {
			return nil, noop, nil
		}
		if a.afterDiscover != nil {
			a.afterDiscover()
		}
		release, err := a.locker.AcquireAll(ctx, cardLockKeys(tenantID, found))
		if err != nil {
			return nil, noop, fmt.Errorf("%w: lock: %v", ErrUsageUnavailable, err)
		}
		locked, err := a.store.ForSubject(ctx, tenantID, subject)
		if err != nil {
			release()
			return nil, noop, fmt.Errorf("%w: reload mandates: %v", ErrUsageUnavailable, err)
		}
		if sameCards(found, locked) {
			return locked, release, nil
		}
		release()
	}
	return nil, noop, fmt.Errorf("%w: the cards for %s kept changing while being locked", ErrUsageUnavailable, subject)
}

func cardLockKeys(tenantID string, ms []Mandate) []string {
	keys := make([]string, 0, len(ms))
	for _, m := range ms {
		keys = append(keys, CardLockKey(tenantID, m.ID))
	}
	return keys
}

// sameCards reports whether two reads found the same Card ids.
func sameCards(a, b []Mandate) bool {
	if len(a) != len(b) {
		return false
	}
	ids := make(map[string]bool, len(a))
	for _, m := range a {
		ids[m.ID] = true
	}
	for _, m := range b {
		if !ids[m.ID] {
			return false
		}
	}
	return true
}

// ownerAsks is d, unless it fits the Cards and req asks its owner anyway
// (Request.OwnerAsk): then it is outside them, for the owner, by req's
// reason.
func ownerAsks(d Decision, req Request) Decision {
	if req.OwnerAsk != "" && d.Allowed() && d.Outcome != OutcomeNotCovered {
		return Decision{Outcome: OutcomeLimitReached, Reason: ownerAskWhy(req)}
	}
	return d
}

// ownerAskWhy is the English line of req's owner ask.
func ownerAskWhy(req Request) string {
	if req.OwnerAskWhy != "" {
		return req.OwnerAskWhy
	}
	return "every call of this tool waits for approval"
}

// withOwnerAsk adds, for every covering Card in force that doesn't already
// ask each call, the breach a count total of 0 makes, with the request's
// reason (Request.OwnerAsk): approving it is approving this call only. When
// a covering Card in force comes home, the ask is on those Cards alone, and
// a Card set to refuse beside them gets none (a money tool's ceilings: its
// own figures still refuse past them). With none, a Card set to refuse
// refuses it, unless it is the run's own hold (refuses). The breach keeps the request's code. The run's hold never
// rewords a Card's own breach, so it never turns one the Card refuses into
// its own.
// An ask with values (an invoice's: Request.OwnerAskValues) also words the
// Card's own ask-each-call breach, so the owner reads what they approve
// however the Card asks.
func withOwnerAsk(bs []Breach, ms []Mandate, req Request, now time.Time) []Breach {
	count := Quantity{Kind: KindCount}
	// A Card in force for this call that comes home takes the ask: a Card
	// set to refuse beside it (a money tool's ceilings) then gets none, so
	// the ask is held, never refused as a spent limit. Its own figures still
	// refuse what goes past them. With no such Card, the refuse Card refuses
	// the ask, as the owner chose.
	home := false
	for _, m := range ms {
		if appliesTo(m, req) && m.Active(now) && m.ComesHome() {
			home = true
			break
		}
	}
	for _, m := range ms {
		if !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		if home && !m.ComesHome() {
			continue
		}
		asks := false
		for i, b := range bs {
			if b.MandateID == m.ID && askEachCall(b) && b.Quantity.Key() == count.Key() {
				asks = true
				if len(req.OwnerAskValues) > 0 && b.OwnerAsk == "" && req.OwnerAsk != OwnerAskRunRecord {
					bs[i].Reason, bs[i].OwnerAsk, bs[i].OwnerAskValues = ownerAskWhy(req), req.OwnerAsk, req.OwnerAskValues
				}
				break
			}
		}
		if !asks {
			bs = append(bs, Breach{MandateID: m.ID, Outcome: OutcomeLimitReached, Quantity: count,
				Limit: 0, Draw: 1, Reason: ownerAskWhy(req), OwnerAsk: req.OwnerAsk, OwnerAskValues: req.OwnerAskValues})
		}
	}
	return bs
}
