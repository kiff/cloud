package mandate

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/kiff/cloud/contract"
)

// SearchesAlone says whether g lets a search in a site's own box go by itself (contract.ClassArgStep).
func (g Grant) SearchesAlone() bool {
	return contract.PageTool(g.Action) && slices.ContainsFunc(g.Opens, func(o Opening) bool {
		return o.Class == ClassIrreversible && o.Argument == contract.ClassArgStep && o.Value == contract.StepSearch
	})
}

// PageStep says of req, a step on a page, whether it goes with nobody asked: it's a search or a scroll, and each Card in force for
// it opens the search alone. held says whether any of them does: there every other step asks, whatever else would let it go. A
// Card with no such term leaves a step to what it was.
func PageStep(ms []Mandate, req Request, now time.Time) (goes, held bool) {
	if !contract.PageTool(req.Action) {
		return false, false
	}
	step := req.ClassArgs[contract.ClassArgStep]
	goes = step == contract.StepSearch || step == contract.StepScroll
	for _, m := range ms {
		if !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		grants := m.grantsFor(req.Action, req.EntityState)
		if len(grants) == 0 {
			continue
		}
		alone := slices.ContainsFunc(grants, Grant.SearchesAlone)
		held, goes = held || alone, goes && alone
	}
	return goes && held, held
}

// PageStep is PageStep over the Cards of req's subject. An error is never a yes.
func (a *Authorizer) PageStep(ctx context.Context, tenantID string, req Request) (goes, held bool, err error) {
	if a == nil || !contract.PageTool(req.Action) {
		return false, false, nil
	}
	ms, err := a.store.ForSubject(ctx, tenantID, req.Subject)
	if err != nil {
		return false, true, fmt.Errorf("%w: load mandates: %v", ErrUsageUnavailable, err)
	}
	goes, held = PageStep(ms, req, a.now())
	return goes, held, nil
}
