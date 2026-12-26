package mandate_test

import (
	"context"
	"fmt"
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
	// Two of the person's counts: the narrowest window binds, never the widest.
	both := card(mandate.OnExceedRefuse, twentyADay, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"sendMessage"}}, Limit: 100, Window: mandate.WindowRollingWeek})
	if d, _ := mandate.Evaluate([]mandate.Mandate{both}, send(now.Add(-3*24*time.Hour)), none, now); d.Outcome != mandate.OutcomeRecipientUnbound {
		t.Errorf("wrote in within the week but not the day: %+v, want recipient_unbound", d)
	}
	// A call the gateway didn't check the recipient of keeps today's rule: the opening answers it.
	unchecked := today
	unchecked.RecipientChecked, unchecked.RecipientWroteAt = false, time.Time{}
	if !mandate.CountedOpening([]mandate.Mandate{refuse}, unchecked, now) {
		t.Error("a call with no recipient check: the opening no longer answers it")
	}
}

// Invariant: a held send keeps its recipient check: a retry that carries none is decided on the hold's own reading,
// never on less, so a poll never lets an unbound send run.
// Category: authority
// Attack: a send to a stranger is held on a Card that comes home; the agent polls tasks/get, whose retry carries no
// recipient check, and the opening answers it as if it were bound
// Refused: the retry is held again under the same hold, nothing drawn; once approved, it runs once
func TestAHeldSendKeepsItsRecipientCheckOnRetry(t *testing.T) {
	m := mandate.Mandate{ID: "c12", TenantID: tenantID, Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
		ValidFrom: base.Add(-48 * time.Hour), ValidUntil: base.Add(48 * time.Hour),
		Grants:     []mandate.Grant{{Action: "sendMessage", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"sendMessage"}}, Limit: 20, Window: mandate.WindowCalendarDay}}}
	r := newRig(t, m)
	ctx := context.Background()
	send := func(checked bool) mandate.Request {
		return mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "sendMessage", K4: true, Class: mandate.ClassIrreversible,
			OwnerAsk: "class_asks_owner", OwnerAskWhy: "an irreversible call waits for the owner", OwnerAskUnlessCounted: true,
			RecipientChecked: checked}
	}
	held, err := r.a.Authorize(ctx, tenantID, "p1", send(true))
	if err != nil || held.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("a send to a stranger on a Card that holds: %+v %v", held, err)
	}
	again, err := r.a.Authorize(ctx, tenantID, "p1", send(false))
	if err != nil || again.Outcome != mandate.OutcomeOwnerRequired || again.ExceptionID != held.ExceptionID {
		t.Fatalf("a retry without the recipient check: %+v %v", again, err)
	}
	if _, err := r.store.ApproveOnce(ctx, tenantID, held.ExceptionID, "owner@x", r.clock); err != nil {
		t.Fatal(err)
	}
	if got, err := r.a.Authorize(ctx, tenantID, "p1", send(false)); err != nil || got.Outcome != mandate.OutcomeWithinLimit {
		t.Fatalf("the approved send: %+v %v", got, err)
	}
	// A send someone wrote in for runs on the opening alone, unheld.
	bound := send(true)
	bound.RecipientWroteAt = base.Add(-time.Minute)
	if got, err := r.a.Authorize(ctx, tenantID, "p2", bound); err != nil || got.Outcome != mandate.OutcomeWithinLimit {
		t.Fatalf("a send to someone who wrote in: %+v %v", got, err)
	}
}

// Invariant: a count answers an irreversible call in its owner's place only when nothing about who it reaches is
// unbound: a tool that can reach someone with nothing binding who always asks; a bound send runs within the count and
// is refused past it; an irreversible tool that reaches no one keeps the owner's counted opening.
// Category: authority
// Attack: 12's Card opens sends on the person's count, and the taf uses a send tool connected with no recipient
// lookup, so it writes to anyone unasked
// Refused: that send asks (owner_required on a Card that holds; never answered by the count), however much room is left
func TestACountNeverAnswersASendThatReachesAnyone(t *testing.T) {
	m := mandate.Mandate{ID: "c12", TenantID: tenantID, Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
		ValidFrom: base.Add(-48 * time.Hour), ValidUntil: base.Add(48 * time.Hour),
		Grants: []mandate.Grant{{Action: "sendMessage", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}},
			{Action: "close_dispute", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"sendMessage", "close_dispute"}}, Limit: 20, Window: mandate.WindowCalendarDay}}}
	r := newRig(t, m)
	ctx := context.Background()
	call := func(action string) mandate.Request {
		return mandate.Request{Subject: "agent://a", Domain: "gateway", Action: action, K4: true, Class: mandate.ClassIrreversible,
			OwnerAsk: "class_asks_owner", OwnerAskWhy: "an irreversible call waits for the owner", OwnerAskUnlessCounted: true}
	}
	decide := func(id string, req mandate.Request) mandate.Decision {
		t.Helper()
		d, err := r.a.Authorize(ctx, tenantID, id, req)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	unbound := call("sendMessage")
	unbound.ReachesUnbound = true
	if d := decide("p-unbound", unbound); d.Outcome != mandate.OutcomeOwnerRequired {
		t.Errorf("a send with no lookup, room left: %+v, want it to ask", d)
	}
	if d := decide("p-dispute", call("close_dispute")); d.Outcome != mandate.OutcomeWithinLimit {
		t.Errorf("an irreversible tool reaching no one: %+v, want the owner's counted opening to answer it", d)
	}
	bound := call("sendMessage")
	bound.RecipientChecked, bound.RecipientWroteAt = true, base.Add(-time.Minute)
	for i := 2; i <= 20; i++ {
		if d := decide(fmt.Sprintf("p-bound-%d", i), bound); d.Outcome != mandate.OutcomeWithinLimit {
			t.Fatalf("bound send %d: %+v, want it to run", i, d)
		}
	}
	if d := decide("p-bound-21", bound); d.Allowed() {
		t.Errorf("the 21st call on the count: %+v, want it outside the Card", d)
	}
}

// Invariant: a Card binds who a send reaches by its own terms when its grant scopes the call's one address argument
// to the addresses it lists: a door's answer to its listed recipient runs on the count, and any other address is
// outside the Card. With no such scope, a send that can reach anyone asks.
// Category: authority
// Attack: option 3 holding every door answer, or a door Card with no listed recipients letting its count answer a
// send to anyone
// Refused: the listed address runs; another is resource_not_on_card; an unscoped Card's send asks
func TestACardThatListsTheRecipientBindsWhoASendReaches(t *testing.T) {
	door := func(id string, scoped bool) mandate.Mandate {
		g := mandate.Grant{Action: "door_answer_d1", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}
		if scoped {
			g.Resources = &mandate.ResourceScope{Parameter: "to", Values: []string{"operator@desk.example"}}
		}
		return mandate.Mandate{ID: id, TenantID: tenantID, Subject: "agent://desk", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
			ValidFrom: base.Add(-48 * time.Hour), ValidUntil: base.Add(48 * time.Hour), Grants: []mandate.Grant{g},
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"door_answer_d1"}}, Limit: 5, Window: mandate.WindowCalendarDay}}}
	}
	answer := func(to, by string) mandate.Request {
		return mandate.Request{Subject: "agent://desk", Domain: "gateway", Action: "door_answer_d1", K4: true, Class: mandate.ClassIrreversible,
			OwnerAsk: "class_asks_owner", OwnerAskWhy: "an irreversible call waits for the owner", OwnerAskUnlessCounted: true,
			ReachesUnbound: true, ReachesBy: by, Resources: map[string]string{"to": to}}
	}
	ctx := context.Background()
	scoped := newRig(t, door("door-scoped", true))
	if d, err := scoped.a.Authorize(ctx, tenantID, "p1", answer("operator@desk.example", "to")); err != nil || d.Outcome != mandate.OutcomeWithinLimit {
		t.Errorf("the listed recipient: %+v %v, want it to run", d, err)
	}
	if d, err := scoped.a.Authorize(ctx, tenantID, "p2", answer("eve@shop.example", "to")); err != nil || d.Allowed() {
		t.Errorf("another address: %+v %v, want it outside the Card", d, err)
	}
	if d, err := scoped.a.Authorize(ctx, tenantID, "p3", answer("operator@desk.example", "")); err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Errorf("a call that sets another address beside it (no ReachesBy): %+v %v, want it to ask", d, err)
	}
	// A scope on another argument doesn't bind who: the answer still asks.
	other := door("door-other", true)
	other.Grants[0].Resources = &mandate.ResourceScope{Parameter: "answer_id", Values: []string{"ack"}}
	otherRig := newRig(t, other)
	byAnswer := answer("eve@shop.example", "to")
	byAnswer.Resources["answer_id"] = "ack"
	if d, err := otherRig.a.Authorize(ctx, tenantID, "p5", byAnswer); err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Errorf("a Card that scopes another argument: %+v %v, want it to ask", d, err)
	}
	open := newRig(t, door("door-open", false))
	if d, err := open.a.Authorize(ctx, tenantID, "p4", answer("eve@shop.example", "to")); err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Errorf("a Card that lists no recipient: %+v %v, want it to ask", d, err)
	}
}
