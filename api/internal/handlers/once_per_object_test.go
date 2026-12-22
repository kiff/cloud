package handlers

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a count of one call per object only refuses. It never stands in for the person's own total: a refund capped
// per call with a once-per-charge count beside it, and no total of the person's, asks, on every account
// Category: authority
// Attack: a payout counted once per destination account (a fresh one each time) served or decided as running on its
// own, so money moves with no ask and no day total
// Refused: KIFF serves no object for a money bound, so the served gate asks (the decision: mandate's
// TestARefundCappedAndOncePerChargeAsks)
func TestACountPerObjectNeverRunsMoneyOnItsOwn(t *testing.T) {
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	refund := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", Resource: "charge", LookupArg: "id",
		Declares: map[string]bool{"charge": true}}
	card := func(id, onExceed string, g mandate.Grant, aggs ...mandate.Aggregate) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", OnExceed: onExceed,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Grants: []mandate.Grant{g}, Aggregates: aggs}
	}
	opens := []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}
	capped := card("card-cap", mandate.OnExceedOwner, mandate.Grant{Action: "create_refund", Opens: opens,
		PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 500}}})
	once := card("card-once", mandate.OnExceedRefuse, mandate.Grant{Action: "create_refund", Opens: opens},
		mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "charge"}, Limit: 1, Window: mandate.WindowLifetime, Origin: mandate.OriginData})
	if v := gateOfBeside(capped, capped.Grants[0], refund, []mandate.Mandate{capped, once}, now); v.gate != gateAsks {
		t.Errorf("capped, once per charge beside, no total: gate %s, want asks", v.gate)
	}
}
