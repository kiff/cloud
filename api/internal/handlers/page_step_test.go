package handlers

import (
	"context"
	"errors"
	"testing"
	"time"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/contract"
)

// stepsBy reads the kinds and the page steps of its Cards, as the store's authorizer does.
type stepsBy struct {
	buysBy
}

func (b stepsBy) PageStep(_ context.Context, _ string, req mandate.Request) (goes, held bool, err error) {
	goes, held = mandate.PageStep(b.cards, req, b.at)
	return goes, held || b.err != nil, b.err
}

// Invariant: on a Card that opens a search, a search and a scroll go and every other step on a page asks its person; a Card signed
// before has no such term, and does what it did
// Category: authority, what leaves
// Attack: a click that sends nothing goes unread under "searches by itself, anything else asks you"; a Card that said it asks lets a
// search by; a caller outside KIFF's gateway says that its step is a search
func TestOnlyASearchGoesOnACardThatOpensOne(t *testing.T) {
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	card := func(limit int64, opens ...mandate.Opening) mandate.Mandate {
		total := mandate.KIFFGuard()
		if limit == 0 {
			total = mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Window: mandate.WindowCalendarDay}
		}
		return mandate.Mandate{ID: "c1", Subject: "shop", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner, ValidFrom: now.Add(-time.Hour), Aggregates: []mandate.Aggregate{total},
			Grants: []mandate.Grant{{Action: "browse_act_k3x9", Opens: append([]mandate.Opening{{Class: mandate.ClassIrreversible}}, opens...)}}}
	}
	searches := card(1, mandate.Opening{Class: mandate.ClassIrreversible, Argument: contract.ClassArgStep, Value: contract.StepSearch})
	before, asksEach := card(1), card(0)
	const goes, asks = mandate.OutcomeWithinLimit, mandate.OutcomeOwnerRequired
	for name, c := range map[string]struct {
		cards []mandate.Mandate
		step  string
		plain bool // it comes as a write; else as planque's tools do, of a class KIFF doesn't know
		err   error
		want  mandate.Outcome
	}{
		"a search":                                {[]mandate.Mandate{searches}, contract.StepSearch, true, nil, goes},
		"a scroll":                                {[]mandate.Mandate{searches}, contract.StepScroll, true, nil, goes},
		"a search, as planque's tool sends it":    {[]mandate.Mandate{searches}, contract.StepSearch, false, nil, goes},
		"a scroll, as planque's tool sends it":    {[]mandate.Mandate{searches}, contract.StepScroll, false, nil, goes},
		"such a search, on a Card from before":    {[]mandate.Mandate{before}, contract.StepSearch, false, nil, asks},
		"such a search, beside one from before":   {[]mandate.Mandate{searches, before}, contract.StepSearch, false, nil, asks},
		"such a search, beside a Card that asks":  {[]mandate.Mandate{searches, asksEach}, contract.StepSearch, false, nil, asks},
		"a click that sends nothing":              {[]mandate.Mandate{searches}, "", true, nil, asks},
		"a step by a name of the taf's":           {[]mandate.Mandate{searches}, "look", true, nil, asks},
		"one that sends":                          {[]mandate.Mandate{searches}, "", false, nil, asks},
		"a search, beside a Card that asks":       {[]mandate.Mandate{searches, asksEach}, contract.StepSearch, true, nil, asks},
		"a search, on a Card that said it asks":   {[]mandate.Mandate{asksEach}, contract.StepSearch, true, nil, asks},
		"a click, on a Card from before":          {[]mandate.Mandate{before}, "", true, nil, goes},
		"a search, where the Cards can't be read": {[]mandate.Mandate{searches}, contract.StepSearch, true, errors.New("no database"), asks},
	} {
		params := map[string]any{GatewayClassParam: "irreversible", GatewayClassByParam: "unknown", GatewayReachesUnboundParam: true}
		if c.plain {
			params = map[string]any{GatewayClassParam: "write"}
		}
		if c.step != "" {
			params[GatewayClassArgsParam] = map[string]any{contract.ClassArgStep: c.step}
		}
		class, _ := takeClass(withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}, kiffproposal.ActionProposal{ID: "p1", ActionName: "browse_act_k3x9", Parameters: params})
		h := &ProposalsHandler{mandates: stepsBy{buysBy{cards: c.cards, at: now, err: c.err}}}
		req := mandate.Request{Subject: "shop", Domain: gatewayDomain, Action: "browse_act_k3x9"}
		h.classInto(withClass(context.Background(), class), "t1", &req)
		req = mandate.CardsAnswer(c.cards, req, now)
		got := goes
		if req.OwnerAsk != "" {
			got = asks
		} else if d, err := mandate.Evaluate(c.cards, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now); err != nil || d.Outcome != mandate.OutcomeWithinLimit {
			got = asks
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s (%+v)", name, got, c.want, req)
		}
	}
	// The same said by a caller that isn't KIFF's gateway is taken for nothing.
	class, _ := takeClass(context.Background(), domain.Spec{Domain: gatewayDomain}, kiffproposal.ActionProposal{Parameters: map[string]any{GatewayClassParam: "write", GatewayClassArgsParam: map[string]any{contract.ClassArgStep: contract.StepSearch}}})
	if len(class.args) != 0 {
		t.Errorf("a step said by somebody else: %v", class.args)
	}
}
