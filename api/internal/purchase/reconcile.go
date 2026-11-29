package purchase

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Submission is a case whose pay planque-pay is running: what KIFF needs to
// pull its outcome (planque/purchase_result on the grant's relay).
type Submission struct {
	Tenant      string
	Agent       string
	CaseID      string
	Version     int
	Holder      string
	Grant       string
	Assignment  string
	SubmittedAt time.Time
}

// ErrNotExecuting: the case isn't executing under this holder, or its pay
// was already submitted.
var ErrNotExecuting = errors.New("purchase: the case isn't this holder's execution, or its pay is already submitted")

// Submitted records that the lease's holder handed the case's pay to
// planque-pay: once, while it executes.
func (s *Store) Submitted(ctx context.Context, tenant, caseID string, version int, holder, grant, assignment string) error {
	if holder == "" || grant == "" || assignment == "" {
		return ErrNotExecuting
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET pay_grant = $5, pay_assignment = $6, pay_submitted_at = $7, updated_at = $7
		WHERE tenant_id = $1 AND case_id = $2 AND version = $3 AND state = 'executing' AND lease_holder = $4 AND pay_assignment = ''`,
		tenant, caseID, version, holder, grant, assignment, s.now())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotExecuting
	}
	return nil
}

// Submissions are the executing cases whose pay was submitted, oldest
// first, at most limit; tenant "" is every account's.
func (s *Store) Submissions(ctx context.Context, limit int) ([]Submission, error) {
	return s.SubmissionsOf(ctx, "", limit)
}

// SubmissionsOf is Submissions for one account (tenant), or every one ("").
func (s *Store) SubmissionsOf(ctx context.Context, tenant string, limit int) ([]Submission, error) {
	rows, err := s.Pool.Query(ctx, `SELECT tenant_id, body->>'agent', case_id, version, lease_holder, pay_grant, pay_assignment, pay_submitted_at
		FROM purchase.cases WHERE state = 'executing' AND pay_assignment <> '' AND ($2 = '' OR tenant_id = $2) ORDER BY pay_submitted_at LIMIT $1`, limit, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Submission
	for rows.Next() {
		var sub Submission
		var agent *string
		if err := rows.Scan(&sub.Tenant, &agent, &sub.CaseID, &sub.Version, &sub.Holder, &sub.Grant, &sub.Assignment, &sub.SubmittedAt); err != nil {
			return nil, err
		}
		if agent != nil {
			sub.Agent = *agent
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// Puller asks planque for a submission's outcome.
type Puller interface {
	Pull(ctx context.Context, sub Submission) (Pulled, error)
}

// Reconciler settles submitted pays: it pulls each one's outcome from
// planque and judges it against Stripe's money (Judge). Ordered and not
// ordered finish the case; past Wait with no settled answer, the case goes
// to unknown, where the owner is asked "Did this happen?"; otherwise it's
// pulled again on the next run. It never pays, retries or re-sends.
type Reconciler struct {
	Store *Store
	Pull  Puller
	// Wait is how long a pay may stay unsettled before the owner is asked.
	Wait time.Duration
	// Batch bounds one run; 0 is 100.
	Batch int
}

// Run is one pass: what it moved, by verdict, and the first error, if any;
// one case's error doesn't stop the others.
func (r *Reconciler) Run(ctx context.Context) (map[Verdict]int, error) {
	batch := r.Batch
	if batch <= 0 {
		batch = 100
	}
	subs, err := r.Store.Submissions(ctx, batch)
	if err != nil {
		return nil, err
	}
	moved := map[Verdict]int{}
	var first error
	keep := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	for _, sub := range subs {
		v, err := r.one(ctx, sub)
		if err != nil {
			keep(fmt.Errorf("purchase: reconciling %s v%d: %w", sub.CaseID, sub.Version, err))
			continue
		}
		moved[v]++
	}
	return moved, first
}

func (r *Reconciler) one(ctx context.Context, sub Submission) (Verdict, error) {
	pulled, err := r.Pull.Pull(ctx, sub)
	if err != nil {
		// No answer from planque is no answer: past Wait, the owner is asked.
		pulled = Pulled{}
	}
	return r.Settle(ctx, sub, pulled)
}

// Submission is one account's submitted case version, by its lease holder
// and assignment: ErrNotExecuting when it isn't one.
func (s *Store) Submission(ctx context.Context, tenant, caseID string, version int, holder, assignment string) (Submission, error) {
	sub := Submission{Tenant: tenant, CaseID: caseID, Version: version}
	err := s.Pool.QueryRow(ctx, `SELECT lease_holder, pay_grant, pay_assignment, pay_submitted_at FROM purchase.cases
		WHERE tenant_id = $1 AND case_id = $2 AND version = $3 AND state = 'executing' AND pay_assignment <> ''`,
		tenant, caseID, version).Scan(&sub.Holder, &sub.Grant, &sub.Assignment, &sub.SubmittedAt)
	if err != nil || sub.Holder != holder || sub.Assignment != assignment {
		return Submission{}, ErrNotExecuting
	}
	return sub, nil
}

// Settle judges what planque answered for sub against Stripe's money and
// moves the case as the verdict says (Run's step, for a pull made
// elsewhere: the gateway's, on the grant's relay).
func (r *Reconciler) Settle(ctx context.Context, sub Submission, pulled Pulled) (Verdict, error) {
	now := r.Store.now()
	money, err := r.Store.Settlement(ctx, sub.Tenant, sub.CaseID, sub.Version)
	if err != nil {
		return "", err
	}
	v, ended := Judge(pulled, money, now.Sub(sub.SubmittedAt), r.Wait)
	switch v {
	case VerdictOrdered:
		if err := r.Store.FinishOrdered(ctx, sub.Tenant, sub.CaseID, sub.Version, sub.Holder, pulled.OrderRef, now); err != nil {
			return v, err
		}
		// A key's first settled, reconciled order teaches KIFF the shop
		// (known.go). Not learning never fails the settlement.
		_, _ = r.Store.LearnMerchant(ctx, sub.Tenant, sub.CaseID, sub.Version, money)
		return v, nil
	case VerdictNotOrdered:
		return v, r.Store.Finish(ctx, sub.Tenant, sub.CaseID, sub.Version, sub.Holder, OutcomeNotOrdered, ended)
	case VerdictAsk:
		return v, r.Store.Finish(ctx, sub.Tenant, sub.CaseID, sub.Version, sub.Holder, OutcomeUnknown, "")
	}
	return v, nil
}
