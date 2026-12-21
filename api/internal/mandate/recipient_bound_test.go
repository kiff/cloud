package mandate_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a send the gateway checked the recipient of runs on a Card's opening only to an address that wrote in
// within the Card's own window, as their own mail provider vouched; on a Card set to refuse, any other is refused
// (recipient_unbound), and on a Card that holds it asks as before.
// Category: authority
// Attack: a person opens "send them yourself, up to 20 a day" for answers to people who wrote in, and the taf sends to
// anyone else, or to someone who wrote in only before the Card's window, or the Card's count is KIFF's guard, not theirs
// Refused: unbound, the refuse Card refuses with recipient_unbound and the holding Card's opening doesn't answer the ask
func TestASendRunsOpenedOnlyToSomeoneWhoWroteIn(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	card := func(onExceed string, counts ...mandate.Aggregate) mandate.Mandate {
		return mandate.Mandate{ID: "c12", TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: onExceed,
			ValidFrom: now.Add(-48 * time.Hour), ValidUntil: now.Add(48 * time.Hour),
			Grants:     []mandate.Grant{{Action: "sendMessage", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}},
			Aggregates: counts}
	}
	twentyADay := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"sendMessage"}}, Limit: 20, Window: mandate.WindowCalendarDay}
	send := func(wrote time.Time) mandate.Request {
		return mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "sendMessage", K4: true, Class: mandate.ClassIrreversible,
			RecipientChecked: true, RecipientWroteAt: wrote}
	}
	none := mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil })
	refuse, holds := card(mandate.OnExceedRefuse, twentyADay), card(mandate.OnExceedOwner, twentyADay)

	// Wrote in today: the opening answers the send, on either Card.
	today := send(now.Add(-2 * time.Hour))
	if d, err := mandate.Evaluate([]mandate.Mandate{refuse}, today, none, now); err != nil || !d.Allowed() {
		t.Fatalf("someone who wrote in today, refuse Card: %+v %v", d, err)
	}
	if !mandate.CountedOpening([]mandate.Mandate{refuse}, today, now) || !mandate.CountedOpening([]mandate.Mandate{holds}, today, now) {
		t.Fatal("someone who wrote in today: the opening doesn't answer the send")
	}

	for name, r := range map[string]mandate.Request{
		"never wrote in":                 send(time.Time{}),
		"wrote in before the Card's day": send(now.Add(-20 * time.Hour)),
		"a time from the future":         send(now.Add(time.Hour)),
	} {
		d, err := mandate.Evaluate([]mandate.Mandate{refuse}, r, none, now)
		if err != nil || d.Outcome != mandate.OutcomeRecipientUnbound || d.MandateID != "c12" {
			t.Errorf("%s, refuse Card: %+v %v, want recipient_unbound", name, d, err)
		}
		if d, _ := mandate.Evaluate([]mandate.Mandate{holds}, r, none, now); d.Outcome == mandate.OutcomeRecipientUnbound {
			t.Errorf("%s, holding Card: refused, want the ask as before", name)
		}
		if mandate.CountedOpening([]mandate.Mandate{holds}, r, now) || mandate.CountedOpening([]mandate.Mandate{refuse}, r, now) {
			t.Errorf("%s: the opening answers the send", name)
		}
	}

	// A Card whose only count is KIFF's guard has no window of the person's: unbound.
	guarded := card(mandate.OnExceedRefuse, mandate.KIFFGuard())
	if d, _ := mandate.Evaluate([]mandate.Mandate{guarded}, today, none, now); d.Outcome != mandate.OutcomeRecipientUnbound {
		t.Errorf("KIFF's guard alone: %+v, want recipient_unbound", d)
	}
	// A rolling week the person typed: last Tuesday's message binds.
	week := card(mandate.OnExceedRefuse, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"sendMessage"}}, Limit: 20, Window: mandate.WindowRollingWeek})
	if d, _ := mandate.Evaluate([]mandate.Mandate{week}, send(now.Add(-6*24*time.Hour)), none, now); !d.Allowed() {
		t.Errorf("wrote in within the person's week: %+v", d)
	}
	// A call the gateway didn't check the recipient of keeps today's rule: the opening answers it.
	unchecked := today
	unchecked.RecipientChecked, unchecked.RecipientWroteAt = false, time.Time{}
	if !mandate.CountedOpening([]mandate.Mandate{refuse}, unchecked, now) {
		t.Error("a call with no recipient check: the opening no longer answers it")
	}
}
