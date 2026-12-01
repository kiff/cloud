package purchase

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// A pay that executes a purchase case is handed over: planque's pay task acts
// on it after the call returns, so the gateway records the call done once the
// hand-over is taken, before anything is bought. Read as the gateway records
// it, the owner's line said "approved by you, done" for a pay whose order was
// never placed (1 Dec, a test purchase). PayOutcomes reads such a call as its
// case says instead: sending until the case ends, done once it's bought, and
// not bought, by the purchase, when it ended with nothing bought.

// RefusedByPurchase is the RefusedBy of a pay whose case ended with nothing
// bought; its Code is the case's outcome (OutcomeNotOrdered). CodePurchase is
// the Code of a pay that's sending while its case hasn't ended.
const (
	RefusedByPurchase = "purchase"
	CodePurchase      = "purchase"
)

// CaseStates reads each case's latest state.
type CaseStates interface {
	States(ctx context.Context, tenant string, caseIDs []string) (map[string]string, error)
}

// PayOutcomes is a tooloutcome.Reader whose done calls that executed a
// purchase case read as that case says. A call is a case's when the case was
// opened by it (CaseIDFor its id) or when its arguments carry the case's lease.
// Every other outcome is the gateway's, as recorded.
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
		if o.Status == tooloutcome.Done && !o.Found {
			done = append(done, id)
		}
	}
	if len(done) == 0 {
		return found, nil
	}
	sort.Strings(done)
	byCase := map[string][]string{}
	for _, id := range done {
		byCase[CaseIDFor(tenantID, id)] = append(byCase[CaseIDFor(tenantID, id)], id)
	}
	if p.Args != nil {
		args, err := p.Args.Arguments(ctx, tenantID, done)
		if err != nil {
			return nil, err
		}
		for _, id := range done {
			if c := leaseCaseOf(args[id]); c != "" {
				byCase[c] = append(byCase[c], id)
			}
		}
	}
	ids := make([]string, 0, len(byCase))
	for c := range byCase {
		ids = append(ids, c)
	}
	sort.Strings(ids)
	states, err := p.Cases.States(ctx, tenantID, ids)
	if err != nil {
		return nil, err
	}
	for c, state := range states {
		for _, id := range byCase[c] {
			found[id] = caseOutcome(found[id], state)
		}
	}
	return found, nil
}

// caseOutcome is a done pay's outcome as its case's state says.
func caseOutcome(o tooloutcome.Outcome, state string) tooloutcome.Outcome {
	switch state {
	case StateDone:
		return o
	case StateNotBought:
		return tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, RefusedBy: RefusedByPurchase, Code: OutcomeNotOrdered, At: o.At}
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
