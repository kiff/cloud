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
// first, at most limit.
func (s *Store) Submissions(ctx context.Context, limit int) ([]Submission, error) {
	rows, err := s.Pool.Query(ctx, `SELECT tenant_id, case_id, version, lease_holder, pay_grant, pay_assignment, pay_submitted_at
		FROM purchase.cases WHERE state = 'executing' AND pay_assignment <> '' ORDER BY pay_submitted_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Submission
	for rows.Next() {
		var sub Submission
		if err := rows.Scan(&sub.Tenant, &sub.CaseID, &sub.Version, &sub.Holder, &sub.Grant, &sub.Assignment, &sub.SubmittedAt); err != nil {
			return nil, err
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
	now := r.Store.now()
	pulled, err := r.Pull.Pull(ctx, sub)
	if err != nil {
		// No answer from planque is no answer: past Wait, the owner is asked.
		pulled = Pulled{}
	}
	money, err := r.Store.Settlement(ctx, sub.Tenant, sub.CaseID, sub.Version)
	if err != nil {
		return "", err
	}
	v, ended := Judge(pulled, money, now.Sub(sub.SubmittedAt), r.Wait)
	switch v {
	case VerdictOrdered:
		return v, r.Store.FinishOrdered(ctx, sub.Tenant, sub.CaseID, sub.Version, sub.Holder, pulled.OrderRef, now)
	case VerdictNotOrdered:
		return v, r.Store.Finish(ctx, sub.Tenant, sub.CaseID, sub.Version, sub.Holder, OutcomeNotOrdered, ended)
	case VerdictAsk:
		return v, r.Store.Finish(ctx, sub.Tenant, sub.CaseID, sub.Version, sub.Holder, OutcomeUnknown, "")
	}
	return v, nil
}
