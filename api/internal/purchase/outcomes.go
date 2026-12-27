package purchase

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/kiff/cloud/contract"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// A pay that executes a purchase case is handed over: planque's pay task acts
// on it after the call returns, so the gateway records the call done once the
// hand-over is taken, before anything is bought. Read as the gateway records
// it, the owner's line said "approved by you, done" for a pay whose order was
// never placed (1 Dec, a test purchase). PayOutcomes reads such a call as its
// case says instead: sending while it's approved or executing, unknown while
// the case can't tell whether the card was charged (never "nothing bought"),
// done once it's bought, and not bought, by the purchase, when it ended with
// nothing bought.

// RefusedByPurchase is the RefusedBy of a pay whose case ended with nothing
// bought; its Code is the case's outcome (OutcomeNotOrdered). CodePurchase is
// the Code of a pay that's sending while its case hasn't ended.
const (
	RefusedByPurchase = "purchase"
	CodePurchase      = "purchase"
)

// CaseStates reads each case's latest state, and which calls are a case's
// pay as KIFF signed it.
type CaseStates interface {
	States(ctx context.Context, tenant string, caseIDs []string) (map[string]string, error)
	// PayCalls is which of proposalIDs KIFF bound as a case's pay
	// (browse_pay carrying a purchase, checked against its case before
	// signing): only those calls' leases name their case.
	PayCalls(ctx context.Context, tenant string, proposalIDs []string) (map[string]bool, error)
}

// PayOutcomes is a tooloutcome.Reader whose done calls that executed a
// purchase case read as that case says. A call has one case at most: the one
// its lease names when KIFF bound it as that case's pay (never a lease another
// tool's arguments carry, which the caller wrote), else the one it opened
// (CaseIDFor its id, which only a pay opens). Every other outcome is the
// gateway's, as recorded.
type PayOutcomes struct {
	Tools tooloutcome.Reader
	// Args, optional, reads a call's arguments, for the lease a handed-over
	// pay carries.
	Args  tooloutcome.ArgumentsReader
	Cases CaseStates
}

// Outcomes reads proposalIDs' outcomes. If the cases can't be read, it
// answers the error, never the gateway's "done" for a pay that may not have
// bought anything.
func (p PayOutcomes) Outcomes(ctx context.Context, tenantID string, proposalIDs []string) (map[string]tooloutcome.Outcome, error) {
	found, err := p.Tools.Outcomes(ctx, tenantID, proposalIDs)
	if err != nil || p.Cases == nil {
		return found, err
	}
	var done []string
	for id, o := range found {
		// A pay found at the vendor (status evidence) still reads as its
		// case says: the evidence is planque's word, the case KIFF's.
		if o.Status == tooloutcome.Done {
			done = append(done, id)
		}
	}
	if len(done) == 0 {
		return found, p.charged(ctx, tenantID, found)
	}
	sort.Strings(done)
	caseOf, err := p.casesOf(ctx, tenantID, done)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(caseOf))
	seen := map[string]bool{}
	for _, id := range done {
		if c := caseOf[id]; !seen[c] {
			seen[c] = true
			ids = append(ids, c)
		}
	}
	states, err := p.Cases.States(ctx, tenantID, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range done {
		if state, ok := states[caseOf[id]]; ok {
			found[id] = caseOutcome(found[id], state)
		}
	}
	return found, p.charged(ctx, tenantID, found)
}

// casesOf is the case each of the done calls ids executes: the one its lease
// names when KIFF bound it as that case's pay, else the one it opened.
func (p PayOutcomes) casesOf(ctx context.Context, tenantID string, done []string) (map[string]string, error) {
	caseOf := map[string]string{}
	for _, id := range done {
		caseOf[id] = CaseIDFor(tenantID, id)
	}
	if p.Args == nil {
		return caseOf, nil
	}
	pays, err := p.Cases.PayCalls(ctx, tenantID, done)
	if err != nil {
		return nil, err
	}
	var bound []string
	for _, id := range done {
		if pays[id] {
			bound = append(bound, id)
		}
	}
	if len(bound) > 0 {
		args, err := p.Args.Arguments(ctx, tenantID, bound)
		if err != nil {
			return nil, err
		}
		for _, id := range bound {
			if c := leaseCaseOf(args[id]); c != "" {
				caseOf[id] = c
			}
		}
	}
	return caseOf, nil
}

// PayStatus is one pay as its own taf's runtime may read it (GET
// /v1/me/pays/{proposal}): how it ended, as Activity shows it; whether KIFF
// asked the owner "Did this happen?"; and, once done, whether the money on
// the purchase card is captured or only authorized, with the sum and the shop.
type PayStatus struct {
	Status tooloutcome.Status
	Asked  bool
	// Money is PayCaptured, PayAuthorized or PayDiffers for a done pay
	// whose case's money says so; "" otherwise, which says none of them.
	Money string
	// Paid is, beside a Money, how much and at which shop, as its order was
	// drawn: nil where KIFF can't say all of it.
	Paid *Paid
	// Ended is, for a pay its case ended not bought, the step planque's pay
	// task named (contract's list); "" for any other pay, any other reason,
	// or none. It's read on the same row as the status, never instead of it.
	Ended string
	// Charged is what was taken all the same for a pay that ended with nothing bought, or nil.
	Charged *tooloutcome.Charge
}

// CaseEnded reads why a case ended with nothing bought: its latest version's
// ended while that version is not bought, else "". Store is one (EndedOf).
type CaseEnded interface {
	EndedOf(ctx context.Context, tenant, caseID string) (string, error)
}

// A done pay's money, as PayStatus names it.
const (
	PayCaptured   = "captured"
	PayAuthorized = "authorized"
	// PayDiffers is money captured that isn't the payment approved: more
	// than was authorized, or with no authorization.
	PayDiffers = "differs"
)

// CaseMoney reads a case's money as KIFF settled it from the card's events,
// and what was paid. Store is one (MoneyOf).
type CaseMoney interface {
	MoneyOf(ctx context.Context, tenant, caseID string) (string, Paid, error)
}

// Pay reads one call as a pay. A call with no outcome yet is sending:
// allowed, and nothing settled. If the outcome or the money can't be read,
// it answers the error, never a guess.
func (p PayOutcomes) Pay(ctx context.Context, tenantID, proposalID string) (PayStatus, error) {
	found, err := p.Outcomes(ctx, tenantID, []string{proposalID})
	if err != nil {
		return PayStatus{}, err
	}
	o, ok := found[proposalID]
	if !ok {
		return PayStatus{Status: tooloutcome.Sending}, nil
	}
	st := PayStatus{Status: o.Status, Asked: o.Status == tooloutcome.Unknown, Charged: o.Charged}
	if p.Cases != nil && o.Status == tooloutcome.RefusedByTool && o.RefusedBy == RefusedByPurchase {
		return p.notBought(ctx, tenantID, proposalID, st)
	}
	if o.Status != tooloutcome.Done || p.Cases == nil {
		return st, nil
	}
	// Done only when a case says it was bought: a pay with no case (purchase
	// opening off, or no purchase on it) keeps the gateway's done in
	// Outcomes, and here reads as sending, never as bought.
	cases, err := p.casesOf(ctx, tenantID, []string{proposalID})
	if err != nil {
		return PayStatus{}, err
	}
	caseID := cases[proposalID]
	states, err := p.Cases.States(ctx, tenantID, []string{caseID})
	if err != nil {
		return PayStatus{}, err
	}
	if states[caseID] != StateDone {
		return PayStatus{Status: tooloutcome.Sending}, nil
	}
	m, ok := p.Cases.(CaseMoney)
	if !ok {
		return st, nil
	}
	money, paid, err := m.MoneyOf(ctx, tenantID, caseID)
	if err != nil {
		return PayStatus{}, err
	}
	st.Money = payMoney(money)
	if st.Money != "" && paid.Total > 0 && paid.Shop != "" && Exponent(paid.Currency) >= 0 {
		st.Paid = &paid
	}
	return st, nil
}

// notBought adds to st, a pay its case ended not bought, the step the case
// keeps for it, when it's one on contract's list. If it can't be read, it
// answers the error, never the status without it as if there were none.
func (p PayOutcomes) notBought(ctx context.Context, tenantID, proposalID string, st PayStatus) (PayStatus, error) {
	e, ok := p.Cases.(CaseEnded)
	if !ok {
		return st, nil
	}
	cases, err := p.casesOf(ctx, tenantID, []string{proposalID})
	if err != nil {
		return PayStatus{}, err
	}
	ended, err := e.EndedOf(ctx, tenantID, cases[proposalID])
	if err != nil {
		return PayStatus{}, err
	}
	st.Ended = contract.PayEndedStep(ended)
	return st, nil
}

// EndedOf reads why caseID ended with nothing bought: its latest version's
// ended while that version is not bought, else "" (and "" for a case it
// doesn't hold, or where the purchase schema doesn't exist).
func (s *Store) EndedOf(ctx context.Context, tenant, caseID string) (string, error) {
	if s == nil || s.Pool == nil || caseID == "" {
		return "", nil
	}
	var exists bool
	if err := s.Pool.QueryRow(ctx, `SELECT to_regclass('purchase.cases') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return "", err
	}
	var state, ended string
	err := s.Pool.QueryRow(ctx, `SELECT state, ended FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2
		ORDER BY version DESC LIMIT 1`, tenant, caseID).Scan(&state, &ended)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	if state != StateNotBought {
		return "", nil
	}
	return ended, nil
}

// payMoney is a case's money as a pay's status names it: captured, in whole
// or in part, up to what was authorized; authorized and not captured;
// differs, captured past what was authorized or with no authorization, so
// not the payment that was approved; or none of these.
func payMoney(money string) string {
	switch money {
	case MoneyCaptured, MoneyCapturedLess, MoneySplit:
		return PayCaptured
	case MoneyAuthorized:
		return PayAuthorized
	case MoneyOverCapture, MoneyForceCapture:
		return PayDiffers
	}
	return ""
}

// PostgresPayOutcomes is the gateway's Postgres reader with its Outcomes read
// through the cases (PayOutcomes). It embeds the gateway's reader, so every
// other read the handlers ask it for (a held call's arguments, its evidence,
// what happened) is the gateway's own, as before: the handlers find those by
// asserting their interfaces on the reader they were given.
type PostgresPayOutcomes struct {
	*tooloutcome.Postgres
	Cases CaseStates
}

// Outcomes reads proposalIDs' outcomes, a case's pay as its case says.
func (p PostgresPayOutcomes) Outcomes(ctx context.Context, tenantID string, proposalIDs []string) (map[string]tooloutcome.Outcome, error) {
	return PayOutcomes{Tools: p.Postgres, Args: p.Postgres, Cases: p.Cases}.Outcomes(ctx, tenantID, proposalIDs)
}

// Pay reads one pay, as PayOutcomes.Pay.
func (p PostgresPayOutcomes) Pay(ctx context.Context, tenantID, proposalID string) (PayStatus, error) {
	return PayOutcomes{Tools: p.Postgres, Args: p.Postgres, Cases: p.Cases}.Pay(ctx, tenantID, proposalID)
}

// caseOutcome is a done pay's outcome as its case's state says.
func caseOutcome(o tooloutcome.Outcome, state string) tooloutcome.Outcome {
	switch state {
	case StateDone:
		return o
	case StateNotBought:
		return tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, RefusedBy: RefusedByPurchase, Code: OutcomeNotOrdered, At: o.At}
	case StateUnknown:
		// The pay task couldn't tell: the card may have been charged.
		return tooloutcome.Outcome{Status: tooloutcome.Unknown, Code: CodePurchase, At: o.At}
	}
	return tooloutcome.Outcome{Status: tooloutcome.Sending, Code: CodePurchase, At: o.At}
}

// leaseCaseOf is the case a pay's purchase argument names, or "".
func leaseCaseOf(args json.RawMessage) string {
	var a struct {
		Purchase struct {
			Lease struct {
				Case string `json:"case"`
			} `json:"lease"`
		} `json:"purchase"`
	}
	if len(args) == 0 || json.Unmarshal(args, &a) != nil {
		return ""
	}
	return a.Purchase.Lease.Case
}

// States reads each of caseIDs' latest state in tenant; a case it doesn't
// hold is absent, and where the purchase schema doesn't exist there are none.
func (s *Store) States(ctx context.Context, tenant string, caseIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if s == nil || s.Pool == nil || len(caseIDs) == 0 {
		return out, nil
	}
	var exists bool
	if err := s.Pool.QueryRow(ctx, `SELECT to_regclass('purchase.cases') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return out, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT ON (case_id) case_id, state FROM purchase.cases
		WHERE tenant_id = $1 AND case_id = ANY($2) ORDER BY case_id, version DESC`, tenant, caseIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, state string
		if err := rows.Scan(&id, &state); err != nil {
			return nil, err
		}
		out[id] = state
	}
	return out, rows.Err()
}

// PayCalls reads which of proposalIDs KIFF bound as a case's pay: a permit
// binding for browse_pay, which KIFF signs with a purchase only when it's
// exactly the case's. Where the permit schema doesn't exist there are none.
func (s *Store) PayCalls(ctx context.Context, tenant string, proposalIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if s == nil || s.Pool == nil || len(proposalIDs) == 0 {
		return out, nil
	}
	var exists bool
	if err := s.Pool.QueryRow(ctx, `SELECT to_regclass('cloud_meta.permit_bindings') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return out, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT op FROM cloud_meta.permit_bindings WHERE tenant_id = $1 AND op = ANY($2) AND tool ~ $3`,
		tenant, proposalIDs, contract.BrowsePayPattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var op string
		if err := rows.Scan(&op); err != nil {
			return nil, err
		}
		out[op] = true
	}
	return out, rows.Err()
}

var _ CaseMoney = (*Store)(nil)

// paidWithNoEnd is a CaseStates that knows the account's pays with no known end, and takes their owner's word (Store).
type paidWithNoEnd interface {
	PaidWithNoEnd(ctx context.Context, tenant string) (map[string]Paid, error)
	OwnerSaid(ctx context.Context, tenant, call string, ordered bool) error
}

// Unproven lists the calls their owner is asked about ("Did this happen?"), a pay whose purchase has no known end among them.
func (p PostgresPayOutcomes) Unproven(ctx context.Context, tenantID, proposal string) ([]tooloutcome.Unproven, error) {
	return p.unproven(ctx, tenantID, proposal, false)
}

// UnprovenCall is proposal as one of them, answered or not.
func (p PostgresPayOutcomes) UnprovenCall(ctx context.Context, tenantID, proposal string) (tooloutcome.Unproven, bool, error) {
	calls, err := p.unproven(ctx, tenantID, proposal, true)
	if err != nil || len(calls) == 0 {
		return tooloutcome.Unproven{}, false, err
	}
	return calls[0], true, nil
}

func (p PostgresPayOutcomes) unproven(ctx context.Context, tenantID, proposal string, answered bool) ([]tooloutcome.Unproven, error) {
	c, ok := p.Cases.(paidWithNoEnd)
	if !ok {
		return p.UnprovenAnd(ctx, tenantID, proposal, answered, nil)
	}
	paid, err := c.PaidWithNoEnd(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	calls, err := p.UnprovenAnd(ctx, tenantID, proposal, answered, slices.Collect(maps.Keys(paid)))
	if err != nil {
		return nil, err
	}
	for i, u := range calls {
		if at, ok := paid[u.Proposal]; ok {
			// What it was for is its case's: the shop, and what the order came to.
			calls[i].Status, calls[i].Amount, calls[i].Unit, calls[i].Scale, calls[i].Uncounted = tooloutcome.Unknown, at.Total, at.Currency, Exponent(at.Currency), false
			calls[i].Vendor, calls[i].StatusWords = at.Shop, "It was sent, but its answer was lost, so KIFF can't tell whether it happened."
			calls[i].Words = u.Title + ": " + Money(at.Total, at.Currency) + "."
		}
	}
	return calls, nil
}

// OwnerSaid takes their owner's word of a pay whose purchase has no known end: it was ordered, or it wasn't.
func (p PostgresPayOutcomes) OwnerSaid(ctx context.Context, tenantID, proposal string, happened bool) error {
	if c, ok := p.Cases.(paidWithNoEnd); ok {
		return c.OwnerSaid(ctx, tenantID, proposal, happened)
	}
	return nil
}
