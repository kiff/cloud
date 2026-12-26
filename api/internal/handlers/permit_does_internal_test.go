package handlers

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/contract"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// What a call does is told apart from how strictly KIFF decides it.
func TestWhatACallDoesIsNotHowStrictlyItsDecided(t *testing.T) {
	for name, c := range map[string]struct {
		class callClass
		want  string
	}{
		"a read":                                              {callClass{class: "read", floor: "read"}, contract.DoesLook},
		"a tool no rule knows, marked read-only":              {callClass{class: "irreversible", by: mandate.ClassByUnknown, floor: "read"}, contract.DoesLook},
		"a read that hands out a link":                        {callClass{class: "irreversible", reviewed: true, floor: "irreversible", eachCallWhy: eachCallWhyHandsOutRead}, contract.DoesLook},
		"one held for its answer's shape alone":               {callClass{class: "irreversible", floor: "irreversible", eachCallWhy: eachCallWhyHandsOutRead}, contract.DoesLook},
		"a read connected to hand its links over":             {callClass{class: "irreversible", floor: "irreversible", eachCallWhy: eachCallWhyHandOver}, contract.DoesHandOver},
		"a tool no rule knows, not marked":                    {callClass{class: "irreversible", by: mandate.ClassByUnknown, floor: "irreversible"}, ""},
		"get_message on a server nobody reviewed, not marked": {callClass{class: "irreversible", by: mandate.ClassByUnproved, floor: "write"}, ""},
		"one that hands out a link, not marked a read":        {callClass{class: "irreversible", reviewed: true, floor: "irreversible", eachCallWhy: eachCallWhyHandsOut}, ""},
		"an invoice made there":                               {callClass{class: "irreversible", floor: "write"}, contract.DoesChange},
		"a reviewed send, whatever floor arrived":             {callClass{class: "irreversible", reviewed: true, floor: "read"}, contract.DoesChange},
		"money, whatever floor arrived":                       {callClass{class: "money", floor: "read"}, contract.DoesChange},
		"a change that reaches nobody by what it sends":       {callClass{class: "write", floor: "write", eachCallWhy: eachCallWhyPlain}, contract.DoesPlain},
		"plain, on a class that isn't a write":                {callClass{class: "irreversible", floor: "write", eachCallWhy: eachCallWhyPlain}, contract.DoesChange},
		"a write":                                             {callClass{class: "write", floor: "write"}, contract.DoesChange},
		"a call the gateway didn't class":                     {callClass{}, ""},
	} {
		if got := c.class.does(); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Only a call the gateway signed says what it does: a taf calling KIFF itself can't have its look signed as a change.
func TestOnlyTheGatewaySaysWhatACallDoes(t *testing.T) {
	spec := domain.Spec{Domain: gatewayDomain}
	over := kiffproposal.ActionProposal{Parameters: map[string]any{GatewayClassParam: "irreversible", GatewayEachCallWhyParam: "hand_over"}}
	if class, rest := takeClass(t.Context(), spec, over); class.does() != "" || len(rest.Parameters) != 0 {
		t.Errorf("a taf's own word that its call hands over: %q %v", class.does(), rest.Parameters)
	}
	if class, rest := takeClass(withGatewaySigned(t.Context()), spec, over); class.does() != contract.DoesHandOver || len(rest.Parameters) != 0 {
		t.Errorf("the gateway's: %q %v", class.does(), rest.Parameters)
	}
	prop := kiffproposal.ActionProposal{Parameters: map[string]any{GatewayClassParam: "write"}}
	for name, c := range map[string]struct {
		ctx  context.Context
		want string
	}{"the gateway's": {withGatewaySigned(t.Context()), contract.DoesChange}, "its own": {t.Context(), ""}} {
		if class, _ := takeClass(c.ctx, spec, prop); class.does() != c.want {
			t.Errorf("%s word: %q, want %q", name, class.does(), c.want)
		}
	}
}
