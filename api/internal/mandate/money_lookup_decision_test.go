package mandate_test

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a money lookup (a tool that only reads, which KIFF classes money: Stripe's payment list) asks its owner on every call, as every money call does (KIFF's class sets each_call, reads included), wherever money is opened on a Card that comes home: a count of 0, a count of 20, KIFF's ceiling alone, or the refund's Card it shares. It is refused with no ask only where a Card covering it is set to refuse and no Card for it comes home: the Refunds desk's lookups sat on the refund's refused Card (€204 each, €408 a day) alone, and each was refused as mandate_limit_reached. Beside a Card for it that comes home (the desk's two Cards, held and refused), the ask is that Card's, and the lookup is held. The gateway's kiff_card line names that Card, and only that one (gateway lookupOff): this is the decision it says.
// Category: authority
// Attack: an agent told its lookup is refused where KIFF would ask, so it never asks; or a lookup that runs with no ask on a Card that comes home
// Refused: on a Card set to refuse, limit_reached, held for nobody; on every Card that comes home, owner_required, never within_limit
func TestAMoneyLookupAsksOnACardThatComesHomeAndIsRefusedOnlyByOneSetToRefuse(t *testing.T) {
	lookup := req("agent://refund-agent", "list_payments", "", map[string]int64{})
	lookup.K4, lookup.Class = true, mandate.ClassMoney
	// As KIFF's class sets it for a money call with no ask of its own (proposals_class.go).
	lookup.OwnerAsk, lookup.OwnerAskWhy = "each_call", ownerAskWhy
	money := []mandate.Opening{{Class: mandate.ClassMoney}}
	count := func(n int64) mandate.Aggregate {
		return mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: n, Window: mandate.WindowCalendarDay}
	}
	guard := count(10000)
	guard.Origin = mandate.OriginGuard
	daySum := mandate.Aggregate{Quantity: amountQ, Limit: 40800, Window: mandate.WindowCalendarDay}
	refund := mandate.Grant{Action: "refund", Opens: money, PerAction: []mandate.PerActionLimit{{Quantity: amountQ, Max: 20400}}}
	refusing := func(m mandate.Mandate) mandate.Mandate { m.OnExceed = mandate.OnExceedRefuse; return m }
	own := gateCard("card-own", []mandate.Grant{{Action: "list_payments", Opens: money}}, count(0), guard)
	for _, c := range []struct {
		name  string
		cards []mandate.Mandate
		want  mandate.Outcome
	}{
		{"its own Card, a count of 0", []mandate.Mandate{own}, mandate.OutcomeOwnerRequired},
		{"a count of 20", []mandate.Mandate{gateCard("c20", []mandate.Grant{{Action: "list_payments", Opens: money}}, count(20))}, mandate.OutcomeOwnerRequired},
		{"KIFF's ceiling alone", []mandate.Mandate{gateCard("cg", []mandate.Grant{{Action: "list_payments", Opens: money}}, guard)}, mandate.OutcomeOwnerRequired},
		{"the refund's Card that comes home", []mandate.Mandate{gateCard("cr", []mandate.Grant{{Action: "list_payments", Opens: money}, refund}, daySum, guard)}, mandate.OutcomeOwnerRequired},
		{"the refund's Card set to refuse", []mandate.Mandate{refusing(gateCard("crr", []mandate.Grant{{Action: "list_payments", Opens: money}, refund}, daySum, guard))}, mandate.OutcomeLimitReached},
		{"its own Card set to refuse", []mandate.Mandate{refusing(gateCard("cor", []mandate.Grant{{Action: "list_payments", Opens: money}}, count(20)))}, mandate.OutcomeLimitReached},
		{"the desk's two Cards, held and refused, both covering it", []mandate.Mandate{
			gateCard("held", []mandate.Grant{{Action: "list_payments", Opens: money}, refund}, count(0), guard),
			refusing(gateCard("refused", []mandate.Grant{{Action: "list_payments", Opens: money}, refund}, daySum, guard)),
		}, mandate.OutcomeOwnerRequired},
		{"its own Card beside the refund's refused Card", []mandate.Mandate{own, refusing(gateCard("refused", []mandate.Grant{refund}, daySum, guard))}, mandate.OutcomeOwnerRequired},
	} {
		d, err := mandate.Trial(c.cards, lookup, used(0), base)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if d.Outcome != c.want {
			t.Errorf("%s: got %s, want %s (%s)", c.name, d.Outcome, c.want, d.Reason)
		}
	}
}
