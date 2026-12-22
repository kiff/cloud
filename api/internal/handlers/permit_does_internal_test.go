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
		"a read that hands out a link":                        {callClass{class: "irreversible", reviewed: true, floor: "irreversible", eachCallWhy: eachCallWhyHandsOutRead}, contract.DoesHandOver},
		"a tool no rule knows, not marked":                    {callClass{class: "irreversible", by: mandate.ClassByUnknown, floor: "irreversible"}, ""},
		"get_message on a server nobody reviewed, not marked": {callClass{class: "irreversible", by: mandate.ClassByUnproved, floor: "write"}, ""},
		"one that hands out a link, not marked a read":        {callClass{class: "irreversible", reviewed: true, floor: "irreversible", eachCallWhy: eachCallWhyHandsOut}, contract.DoesHandOver},
		"an invoice made there":                               {callClass{class: "irreversible", floor: "write"}, contract.DoesChange},
		"a reviewed send, whatever floor arrived":             {callClass{class: "irreversible", reviewed: true, floor: "read"}, contract.DoesChange},
		"money, whatever floor arrived":                       {callClass{class: "money", floor: "read"}, contract.DoesChange},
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
