package handlers

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: what a tool was before is taken from a call the gateway signed and from nowhere else, and never reaches the call's own
// parameters
// Category: authority
// Attack: an agent, an app or another domain's caller says that its tool was harmless when the Card was signed; or a list that can't be
// read counts as one
// Refused: nothing is taken, so such a call stays closed
func TestWhatAToolWasIsTheGatewaysWordAlone(t *testing.T) {
	good := []any{map[string]any{"class": "irreversible", "until": "2026-05-10T00:00:00Z"}}
	signed := withGatewaySigned(context.Background())
	for name, c := range map[string]struct {
		ctx    context.Context
		domain string
		was    any
		want   int
	}{
		"signed":                    {signed, gatewayDomain, good, 1},
		"not signed":                {context.Background(), gatewayDomain, good, 0},
		"another domain":            {signed, "billing", good, 0},
		"not a list":                {signed, gatewayDomain, "irreversible", 0},
		"a class nobody has":        {signed, gatewayDomain, []any{map[string]any{"class": "harmless", "until": "2026-05-10T00:00:00Z"}}, 0},
		"a time that isn't one":     {signed, gatewayDomain, []any{map[string]any{"class": "irreversible", "until": "soon"}}, 0},
		"one good and one that not": {signed, gatewayDomain, append([]any{map[string]any{"class": "irreversible"}}, good...), 0},
	} {
		got, out := takeClass(c.ctx, domain.Spec{Domain: c.domain}, kiffproposal.ActionProposal{Parameters: map[string]any{GatewayClassWasParam: c.was, "id": "x"}})
		if len(got.was) != c.want {
			t.Errorf("%s: %v", name, got.was)
		}
		if _, left := out.Parameters[GatewayClassWasParam]; left || out.Parameters["id"] != "x" {
			t.Errorf("%s: the call's own parameters: %v", name, out.Parameters)
		}
	}
}

// Invariant: since when KIFF can tell a plain call is the gateway's word alone, and reaches the decision
// Category: authority
// Attack: an agent, an app or another domain's caller says a date long ago; or one that can't be read counts as none, so an older Card lets the call go
// Refused: nothing is taken of anybody else, and an unread date is one that no Card was signed after
func TestSinceWhenACallIsPlainIsTheGatewaysWordAlone(t *testing.T) {
	told := time.Date(2026, 12, 29, 19, 0, 0, 0, time.UTC)
	signed := withGatewaySigned(context.Background())
	for name, c := range map[string]struct {
		ctx    context.Context
		domain string
		since  any
		want   func(time.Time) bool
	}{
		"signed":         {signed, gatewayDomain, told.Format(time.RFC3339Nano), told.Equal},
		"not signed":     {context.Background(), gatewayDomain, told.Format(time.RFC3339Nano), time.Time.IsZero},
		"another domain": {signed, "billing", told.Format(time.RFC3339Nano), time.Time.IsZero},
		"unread":         {signed, gatewayDomain, "long ago", time.Now().AddDate(1000, 0, 0).Before},
		"not a text":     {signed, gatewayDomain, 7, time.Now().AddDate(1000, 0, 0).Before},
	} {
		got, out := takeClass(c.ctx, domain.Spec{Domain: c.domain}, kiffproposal.ActionProposal{Parameters: map[string]any{GatewayPlainSinceParam: c.since, GatewayClassParam: "write", "id": "x"}})
		req := mandate.Request{Domain: gatewayDomain, Action: "add_event"}
		(&ProposalsHandler{}).classInto(withClass(c.ctx, got), "t1", &req)
		if !c.want(req.PlainSince) {
			t.Errorf("%s: %v", name, req.PlainSince)
		}
		if _, left := out.Parameters[GatewayPlainSinceParam]; left || out.Parameters["id"] != "x" {
			t.Errorf("%s: the call's own parameters: %v", name, out.Parameters)
		}
	}
}

// Invariant: a signed Card's page says of such a tool what KIFF does with its calls, and whoever is asked reads what it does
// Category: truth
// Attack: the page says "can't" of a call that asks, or "asks" of one that's closed: on a draft, on a Card signed since, or on a payment
// whose figure only its call says; or the question says only that each call asks
// Refused: the page and the decision agree in each, and the question names the kind KIFF has learned
func TestTheCardsPageSaysWhatAToolKnownBetterSinceDoes(t *testing.T) {
	learned := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	was := []contract.ClassSpan{{Class: mandate.ClassIrreversible, Until: learned}}
	g := mandate.Grant{Action: "remove_row", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}
	del := tooloutcome.ToolClass{Class: mandate.ClassDelete, Floor: mandate.ClassDelete, Known: true, HandsOutRead: true, Was: was}
	pays := tooloutcome.ToolClass{Class: mandate.ClassMoney, Floor: mandate.ClassMoney, Known: true, HandsOutRead: true, Was: was}
	figured := pays
	figured.Amount, figured.AmountUnit = "amount", "EUR"
	for name, c := range map[string]struct {
		signed time.Time
		tc     tooloutcome.ToolClass
		want   string
	}{
		"a delete, signed before":           {learned.Add(-time.Hour), del, gateAsks},
		"a delete, signed since":            {learned.Add(time.Hour), del, gateClosed},
		"a draft":                           {time.Time{}, del, gateClosed},
		"a payment with its figure":         {learned.Add(-time.Hour), figured, gateAsks},
		"a payment nobody can say a sum of": {learned.Add(-time.Hour), pays, gateUnknown},
	} {
		m := mandate.Mandate{Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner, SignedAt: c.signed, Grants: []mandate.Grant{g},
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}}}
		if got := gateOf(m, g, c.tc); got.gate != c.want {
			t.Errorf("%s: %q, want %q", name, got.gate, c.want)
		}
	}
	en := wordsIn(langEN)
	for class, want := range map[string]string{mandate.ClassDelete: "This deletes something.", mandate.ClassMoney: "This moves money.", mandate.ClassIrreversible: "This can't be undone."} {
		e := mandate.Exception{Request: mandate.Request{Class: class, OwnerAsk: words.OwnerAskEachCall, LearnedSince: true}, Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
		if got := heldReason(e, []map[string]any{askBreach(words.OwnerAskEachCall)}, heldMoney{}, false, en); !strings.HasPrefix(got, want) {
			t.Errorf("%s: %q", class, got)
		}
		e.Request.LearnedSince = false
		if got := heldReason(e, []map[string]any{askBreach(words.OwnerAskEachCall)}, heldMoney{}, false, en); strings.HasPrefix(got, want) && strings.Contains(got, "learned") {
			t.Errorf("%s, known when it was signed: %q", class, got)
		}
	}
}
