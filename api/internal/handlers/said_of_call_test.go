package handlers

import (
	"context"
	"reflect"
	"strings"
	"testing"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: an owner's whole word on a tool decides a call only where nothing but the tool's name held it, whatever the gateway sends
// Category: authority
// Attack: the gateway sends the digest beside a call that review speaks for, one of money, or one whose class a rule gave, on a Card that
// signs the owner's word for that very digest: the call would go as a write, below its floor
// Refused: each is decided as it is with no digest; only a call that's irreversible because nobody knows it goes by the word
func TestTheOwnersWordDecidesOnlyWhereANameAloneHeldIt(t *testing.T) {
	of := "sha256:" + strings.Repeat("a1", 32)
	card := personReadCard("c1", mandate.ClassWrite, "person", 0)
	card.Grants[0].SaidOf, card.Grants[0].Opens = of, nil
	card.Aggregates = []mandate.Aggregate{mandate.KIFFGuard()}
	// The call as the gateway signs it, taken by KIFF as it comes and decided under the Card.
	call := func(sent map[string]any, digest bool) mandate.Request {
		params := map[string]any{"note": "hi"}
		for k, v := range sent {
			params[k] = v
		}
		if digest {
			params[GatewaySaidOfParam] = of
		}
		c, _ := takeClass(withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}, kiffproposal.ActionProposal{ActionName: personReadTool, Parameters: params})
		if want := map[bool]string{true: of}[digest]; c.saidOf != want {
			t.Fatalf("%v: the digest came as %q, want %q", sent, c.saidOf, want)
		}
		return decided([]mandate.Mandate{card}, c)
	}
	for name, by := range map[string]string{"a verb no rule knows": mandate.ClassByUnknown, "a write nobody proves": mandate.ClassByUnproved} {
		sent := map[string]any{GatewayClassParam: mandate.ClassIrreversible, GatewayClassByParam: by}
		if r := call(sent, true); r.Class != mandate.ClassWrite || r.OwnerAsk != "" {
			t.Errorf("%s, said by its owner: class %s, ask %q", name, r.Class, r.OwnerAsk)
		}
		if r := call(sent, false); r.OwnerAsk == "" {
			t.Errorf("%s, with no digest: class %s, and nobody is asked", name, r.Class)
		}
	}
	for name, sent := range map[string]map[string]any{
		"reviewed, by a verb":      {GatewayClassParam: mandate.ClassIrreversible, GatewayClassReviewedParam: true, GatewayClassByParam: mandate.ClassByUnknown},
		"reviewed, as unproved":    {GatewayClassParam: mandate.ClassIrreversible, GatewayClassReviewedParam: true, GatewayClassByParam: mandate.ClassByUnproved},
		"money":                    {GatewayClassParam: mandate.ClassMoney, GatewayClassByParam: mandate.ClassByUnknown},
		"money, as unproved":       {GatewayClassParam: mandate.ClassMoney, GatewayClassByParam: mandate.ClassByUnproved},
		"its class by a rule":      {GatewayClassParam: mandate.ClassIrreversible},
		"its class by another way": {GatewayClassParam: mandate.ClassIrreversible, GatewayClassByParam: "verb"},
	} {
		with, without := call(sent, true), call(sent, false)
		if with.SaidOf != "" || with.Class != sent[GatewayClassParam] || with.OwnerAsk == "" || !reflect.DeepEqual(with, without) {
			t.Errorf("%s: with the digest class %s, ask %q; without it class %s, ask %q", name, with.Class, with.OwnerAsk, without.Class, without.OwnerAsk)
		}
	}
}
