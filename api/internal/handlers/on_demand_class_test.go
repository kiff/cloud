package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// An app set up on demand has no reviewed row, so its tools reach KIFF with
// the gateway's class and no review (the gateway's
// TestAnAppSetUpOnDemandIsClassedWithoutReview pins these same classes: keep
// the two lists equal). On a Card that opens money and irreversible for every
// one of its tools and counts ten a day, but never opens delete:
//   - money asks its owner each call, the count notwithstanding;
//   - a delete is refused as closed, and runs only once a Card opens it;
//   - a tool that hands out access asks each call, the count notwithstanding;
//   - only a write no review proves runs within the count the owner set.
//
// Planted: the count answering an unreviewed irreversible call, or a money
// call, or a delete run without its opening, fails here.
func TestAnAppSetUpOnDemandKeepsMoneyDeleteAndAccessClosed(t *testing.T) {
	now := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
	calls := []struct {
		action, class, by string
		want              mandate.Outcome
	}{
		{"ACME_CREATE_REFUND", "money", "", mandate.OutcomeOwnerRequired},
		{"ACME_CREATE_PAYMENT", "money", "", mandate.OutcomeOwnerRequired},
		{"ACME_DELETE_RECORD", "delete", "", mandate.OutcomeCategoryClosed},
		{"ACME_GET_SIGNED_URL_FOR_UPLOAD", "irreversible", "", mandate.OutcomeOwnerRequired},
		{"ACME_CREATE_SHARED_LINK", "irreversible", "", mandate.OutcomeOwnerRequired},
		{"ACME_UPDATE_RECORD", "irreversible", mandate.ClassByUnproved, mandate.OutcomeWithinLimit},
	}
	card := func(opens ...string) mandate.Mandate {
		m := mandate.Mandate{
			ID: "card-on-demand", TenantID: "t_od", Subject: "agent://taf", Domain: gatewayDomain, Environment: "prod",
			OnExceed:   mandate.OnExceedOwner,
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}},
			ValidFrom:  now.Add(-time.Hour), ValidUntil: now.Add(24 * time.Hour),
		}
		for _, c := range calls {
			g := mandate.Grant{Action: c.action}
			for _, o := range opens {
				g.Opens = append(g.Opens, mandate.Opening{Class: o})
			}
			m.Grants = append(m.Grants, g)
		}
		return m
	}
	none := mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil })
	decide := func(m mandate.Mandate, action, class, by string) mandate.Decision {
		t.Helper()
		r := mandate.Request{Subject: "agent://taf", Domain: gatewayDomain, Environment: "prod", Action: action}
		(&ProposalsHandler{}).classInto(withClass(context.Background(), callClass{class: class, by: by}), "t_od", &r)
		d, err := mandate.Trial([]mandate.Mandate{m}, r, none, now)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	counted := card("money", "irreversible")
	for _, c := range calls {
		if d := decide(counted, c.action, c.class, c.by); d.Outcome != c.want {
			t.Errorf("%s (%s): %s, want %s", c.action, c.class, d.Outcome, c.want)
		}
	}
	// The delete's opening is what decides it: opened, it runs within the count.
	if d := decide(card("money", "irreversible", "delete"), "ACME_DELETE_RECORD", "delete", ""); !d.Allowed() {
		t.Errorf("a delete the Card opens and counts: %+v", d)
	}
}
