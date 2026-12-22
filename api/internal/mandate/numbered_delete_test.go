package mandate_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a delete a Card opened asks each time, until the person gives it a number of their own
// Category: authority
// Attack: "it may delete old drafts", with no number, and a taf empties the folder; or KIFF's own ceiling, a sum of
// money, or a number for another tool is read as theirs
// Refused: each asks; with ten a day on any Card read for it, it runs within it and asks past it; a Card beside that
// never opened deletes keeps it closed
func TestADeleteAsksUntilItHasANumber(t *testing.T) {
	now := time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)
	count := func(n int64, actions ...string) mandate.Aggregate {
		return mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: actions}, Limit: n, Window: mandate.WindowCalendarDay}
	}
	card := func(id, opens string, aggs ...mandate.Aggregate) mandate.Mandate {
		g := mandate.Grant{Action: "delete_draft"}
		if opens != "" {
			g.Opens = []mandate.Opening{{Class: opens}}
		}
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Grants: []mandate.Grant{g}, Aggregates: aggs}
	}
	const asks, runs, closed = mandate.OutcomeOwnerRequired, mandate.OutcomeWithinLimit, mandate.OutcomeCategoryClosed
	for name, c := range map[string]struct {
		cards []mandate.Mandate
		used  int64
		want  mandate.Outcome
	}{
		"no total":                     {[]mandate.Mandate{card("c", "delete")}, 0, asks},
		"KIFF's ceiling only":          {[]mandate.Mandate{card("c", "delete", mandate.KIFFGuard())}, 0, asks},
		"a number for another tool":    {[]mandate.Mandate{card("c", "delete", count(10, "add_lead"))}, 0, asks},
		"ten a day":                    {[]mandate.Mandate{card("c", "delete", count(10))}, 9, runs},
		"ten a day, the eleventh":      {[]mandate.Mandate{card("c", "delete", count(10))}, 10, asks},
		"ten a day on the Card beside": {[]mandate.Mandate{card("c", "delete"), card("d", "delete", count(10))}, 0, runs},
		"never opened":                 {[]mandate.Mandate{card("c", "", count(10))}, 0, closed},
		"never opened on one beside":   {[]mandate.Mandate{card("c", "delete", count(10)), card("d", "", count(10))}, 0, closed},
	} {
		d, err := mandate.Trial(c.cards, mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "delete_draft", K4: true, Class: mandate.ClassDelete,
			OwnerAsk: "each_call", OwnerAskWhy: "each call waits", OwnerAskUnlessCounted: true},
			mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return c.used, nil }), now)
		if err != nil || d.Outcome != c.want && !(c.used == 10 && !d.Allowed()) {
			t.Errorf("%s: %s %v, want %s", name, d.Outcome, err, c.want)
		}
	}
}
