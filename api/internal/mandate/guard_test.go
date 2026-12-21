package mandate_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// KIFF's safety ceiling (a guard): a Card's total whose origin is KIFF's,
// enforced like any total and said as KIFF's, never as the owner's limit.

var calls = mandate.Quantity{Kind: mandate.KindCount}

func guard() mandate.Aggregate {
	return mandate.Aggregate{Quantity: calls, Limit: mandate.GuardLimit, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}
}

// guardCard deploys, with the owner's limit of 2 a day beside KIFF's ceiling.
func guardCard() mandate.Mandate {
	m := countMandate(2, mandate.WindowCalendarDay)
	m.Aggregates = append(m.Aggregates, guard())
	return m
}

// Invariant: a guard is only KIFF's own figure: exactly GuardLimit calls a calendar day, for no item, once on a Card, never on money.
// Category: authority
// Attack: a draft marks its own count, a sum of money or a per-item total as KIFF's, so the owner never reads it as their limit
// Refused: every guard that isn't exactly KIFF's ceiling, a second guard, and an origin KIFF doesn't know
func TestAGuardIsOnlyKIFFsCeiling(t *testing.T) {
	deploy := []domain.ActionSpec{{Name: "DEPLOY_SERVICE", AllowedStates: []string{"HEALTHY"}}}
	if err := mandate.Validate(guardCard(), deploy); err != nil {
		t.Fatalf("KIFF's ceiling beside the owner's limit: %v", err)
	}
	alone := countMandate(2, mandate.WindowCalendarDay)
	alone.Aggregates = []mandate.Aggregate{guard()}
	if err := mandate.Validate(alone, deploy); err != nil {
		t.Fatalf("KIFF's ceiling alone: %v", err)
	}
	for name, edit := range map[string]func(*mandate.Aggregate){
		"another figure":  func(a *mandate.Aggregate) { a.Limit = 200 },
		"a higher figure": func(a *mandate.Aggregate) { a.Limit = mandate.GuardLimit + 1 },
		"another window":  func(a *mandate.Aggregate) { a.Window = mandate.WindowRollingDay },
		"a lifetime":      func(a *mandate.Aggregate) { a.Window = mandate.WindowLifetime },
		"money": func(a *mandate.Aggregate) {
			a.Quantity = mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}
		},
		"for each item":  func(a *mandate.Aggregate) { a.Quantity.Per = "service" },
		"effects":        func(a *mandate.Aggregate) { a.Measure = mandate.MeasureEffects },
		"extra room":     func(a *mandate.Aggregate) { a.ExtraRoom = []mandate.RoomGrant{{ID: "r1", Amount: 5}} },
		"unknown origin": func(a *mandate.Aggregate) { a.Origin = "kiff" },
	} {
		m := guardCard()
		edit(&m.Aggregates[1])
		if err := mandate.Validate(m, deploy); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: a guard that isn't KIFF's ceiling was kept: %v", name, err)
		}
	}
	twice := guardCard()
	twice.Aggregates = append(twice.Aggregates, guard())
	if err := mandate.Validate(twice, deploy); !errors.Is(err, mandate.ErrInvalidMandate) || !strings.Contains(err.Error(), "at most one") {
		t.Errorf("two guards: %v", err)
	}
	for in, want := range map[string]mandate.Origin{"": mandate.OriginOwner, "owner": mandate.OriginOwner, "guard": mandate.OriginGuard} {
		if got, err := mandate.ParseOrigin(in); err != nil || got != want {
			t.Errorf("ParseOrigin(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := mandate.ParseOrigin("Guard!"); !errors.Is(err, mandate.ErrInvalidMandate) {
		t.Errorf("an unknown origin read: %v", err)
	}
}

// Invariant: enforcement never reads a total's origin: a guard is reached at its figure exactly as an owner's total, and its hold says it's KIFF's ceiling.
// Category: authority
// Attack: mark the Card's only count a guard so it's no longer enforced, or have a hold at it read as the owner's limit
// Refused: the call past the guard is held as limit_reached, with the guard's origin on its breach and reason
func TestAGuardIsEnforcedLikeAnyTotal(t *testing.T) {
	m := countMandate(2, mandate.WindowCalendarDay)
	m.Aggregates = []mandate.Aggregate{guard()}
	r := req("agent://platform", "DEPLOY_SERVICE", "HEALTHY", nil)
	if d, _ := mandate.Evaluate([]mandate.Mandate{m}, r, used(mandate.GuardLimit-1), base); !d.Allowed() {
		t.Fatalf("the last call under the ceiling: %+v", d)
	}
	d, _ := mandate.Evaluate([]mandate.Mandate{m}, r, used(mandate.GuardLimit), base)
	if d.Allowed() || d.Outcome != mandate.OutcomeLimitReached {
		t.Fatalf("past the ceiling: %+v", d)
	}
	if !strings.Contains(d.Reason, "KIFF's safety ceiling of 10000") {
		t.Errorf("reason = %q", d.Reason)
	}
	bs, ok, err := mandate.Breaches([]mandate.Mandate{m}, r, used(mandate.GuardLimit), base)
	if err != nil || !ok || len(bs) != 1 || bs[0].Origin != mandate.OriginGuard || bs[0].Limit != mandate.GuardLimit {
		t.Fatalf("breaches = %+v %v %v", bs, ok, err)
	}
	// The owner's own limit beside it is still the owner's.
	bs, _, _ = mandate.Breaches([]mandate.Mandate{guardCard()}, r, used(2), base)
	if len(bs) != 1 || bs[0].Origin != mandate.OriginOwner || bs[0].Limit != 2 {
		t.Fatalf("the owner's breach = %+v", bs)
	}
}

// Invariant: whose a total is, is part of the Card: relabelling the owner's limit as KIFF's, or KIFF's as the owner's, is a change they read and sign.
// Category: authority
// Attack: a reissue turns the owner's 10,000 a day into a guard, so it's no longer said as their limit, without a new signature
// Refused: both directions list a change; the same Card, and a guard beside the owner's limit, list none
func TestChangingWhoseATotalIsIsAChange(t *testing.T) {
	owner := countMandate(mandate.GuardLimit, mandate.WindowCalendarDay)
	guarded := countMandate(mandate.GuardLimit, mandate.WindowCalendarDay)
	guarded.Aggregates = []mandate.Aggregate{guard()}
	ws := mandate.Widens(&owner, guarded)
	if len(ws) != 1 || ws[0].Words != "Makes the limit of 10000 on count each day KIFF's safety ceiling" {
		t.Fatalf("owner → guard: %+v", ws)
	}
	ws = mandate.Widens(&guarded, owner)
	if len(ws) != 1 || ws[0].Words != "Makes KIFF's safety ceiling of 10000 on count each day your own limit" {
		t.Fatalf("guard → owner: %+v", ws)
	}
	both := guardCard()
	if ws := mandate.Widens(&both, guardCard()); len(ws) != 0 {
		t.Fatalf("the same Card with a guard beside the owner's limit: %+v", ws)
	}
	// Any owner's total below its figure in the guard's place is still the
	// ceiling removed: a second 2 beside the owner's, a 9,999, a 200.
	removed := "Removes KIFF's safety ceiling of 10000 on count each day"
	tight := countMandate(200, mandate.WindowCalendarDay)
	if ws := mandate.Widens(&guarded, tight); len(ws) != 1 || ws[0].Words != removed {
		t.Fatalf("the owner's 200 for the guard: %+v", ws)
	}
	for _, limit := range []int64{2, mandate.GuardLimit - 1} {
		in := guardCard()
		in.Aggregates[1].Origin, in.Aggregates[1].Limit = mandate.OriginOwner, limit
		ws := mandate.Widens(&both, in)
		if !slices.ContainsFunc(ws, func(w mandate.Widening) bool { return w.Words == removed }) {
			t.Fatalf("the owner's %d in the guard's place beside their 2: %+v", limit, ws)
		}
	}
	// Beside the owner's count, the guard made the owner's, or dropped, is
	// listed: never read as the owner's 2 tightened.
	relabelled := guardCard()
	relabelled.Aggregates[1].Origin = mandate.OriginOwner
	if ws := mandate.Widens(&both, relabelled); len(ws) != 1 || ws[0].Words != "Makes KIFF's safety ceiling of 10000 on count each day your own limit" {
		t.Fatalf("the guard made the owner's beside their 2: %+v", ws)
	}
	dropped := guardCard()
	dropped.Aggregates = dropped.Aggregates[:1]
	if ws := mandate.Widens(&both, dropped); len(ws) != 1 || ws[0].Words != "Removes KIFF's safety ceiling of 10000 on count each day" {
		t.Fatalf("the guard dropped beside the owner's 2: %+v", ws)
	}
	raisedToo := guardCard()
	raisedToo.Aggregates[1].Origin, raisedToo.Aggregates[1].Limit = mandate.OriginOwner, 20_000
	if ws := mandate.Widens(&both, raisedToo); len(ws) != 2 || !strings.Contains(ws[0].Words, "from 10000 to 20000") || !strings.Contains(ws[1].Words, "your own limit") {
		t.Fatalf("the guard made the owner's 20,000 beside their 2: %+v", ws)
	}
	// The guard made the owner's at a higher figure says both.
	higher := countMandate(20_000, mandate.WindowCalendarDay)
	if ws := mandate.Widens(&guarded, higher); len(ws) != 2 || !strings.Contains(ws[0].Words, "from 10000 to 20000") || !strings.Contains(ws[1].Words, "your own limit") {
		t.Fatalf("the guard made the owner's 20,000: %+v", ws)
	}
	// Raising the owner's limit beside a guard is still read as a raise of theirs.
	raised := guardCard()
	raised.Aggregates[0].Limit = 5
	if ws := mandate.Widens(&both, raised); len(ws) != 1 || !strings.Contains(ws[0].Words, "from 2 to 5") {
		t.Fatalf("raising the owner's limit: %+v", ws)
	}
}

// Invariant: KIFF's ceiling is one fixed figure: it takes no extra room; raising it from a held call makes the new figure the owner's.
// Category: authority
// Attack: grow the guard with room nobody signs as a limit, or raise it and keep it said as KIFF's
// Refused: room on the guard; a raise from a hold leaves an owner's total, not a guard
func TestAGuardTakesNoRoomAndARaiseIsTheOwners(t *testing.T) {
	m := countMandate(2, mandate.WindowCalendarDay)
	m.Aggregates = []mandate.Aggregate{guard()}
	_, err := mandate.RoomFor(m, mandate.RoomRequest{ID: "r1", Quantity: calls.Key(), Window: mandate.WindowCalendarDay,
		Measure: mandate.MeasureAttempts, Amount: 100}, "owner@x", base)
	if !errors.Is(err, mandate.ErrInvalidMandate) || !strings.Contains(err.Error(), "safety ceiling") {
		t.Fatalf("room on the guard: %v", err)
	}
	// A call held at the guard (here at 2, as a rig issues it unchecked):
	// "allow this" raises it, and the raised total is the owner's.
	held := homeCard("cg", 1_000_000, 1_000_000)
	held.Aggregates = append(held.Aggregates, mandate.Aggregate{Quantity: calls, Limit: 2, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard})
	r := newRig(t, held)
	r.decide("p1", 100)
	r.decide("p2", 100)
	if d := r.decide("p3", 100); d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("not held at the guard: %+v", d)
	}
	cards, changes, _, why := mandate.Allow(r.cards(), r.held("p3"), false, r.clock)
	if why != "" || len(changes) != 1 || changes[0].Kind != mandate.AllowCount {
		t.Fatalf("allow: %q %+v", why, changes)
	}
	if a := cards[0].Aggregates[1]; a.Limit != 3 || a.Guard() {
		t.Fatalf("the raised total: %+v", a)
	}
	if !r.cards()[0].Aggregates[1].Guard() {
		t.Fatal("Allow changed the Card in force")
	}
}

// Invariant: "allow this" raises only the total the hold names: the owner's count, held, is raised and KIFF's safety ceiling beside it stays KIFF's 10,000; the guard, held, is raised and becomes the owner's while the owner's count stays.
// Category: authority
// Attack: an owner allows one call past their own count, and the revision they sign also lowers KIFF's ceiling to their figure and relabels it as theirs, so no ceiling of KIFF's is left and nothing said so
// Refused: a raise that touches any total but the one the hold names (its quantity, window, origin and measure)
func TestAllowRaisesOnlyTheHeldTotal(t *testing.T) {
	owners := mandate.Aggregate{Quantity: calls, Limit: 2, Window: mandate.WindowCalendarDay}
	held := homeCard("co", 1_000_000, 1_000_000)
	held.Aggregates = append(held.Aggregates, owners, guard())
	r := newRig(t, held)
	r.decide("p1", 100)
	r.decide("p2", 100)
	if d := r.decide("p3", 100); d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("not held at the owner's count: %+v", d)
	}
	cards, changes, _, why := mandate.Allow(r.cards(), r.held("p3"), false, r.clock)
	if why != "" || len(changes) != 1 || changes[0].Kind != mandate.AllowCount || *changes[0].After != 3 {
		t.Fatalf("allow at the owner's: %q %+v", why, changes)
	}
	if a := cards[0].Aggregates[1]; a.Limit != 3 || a.Guard() {
		t.Fatalf("the owner's count: %+v", a)
	}
	if g := cards[0].Aggregates[2]; g.Limit != mandate.GuardLimit || !g.Guard() {
		t.Fatalf("KIFF's ceiling was changed by the owner's raise: %+v", g)
	}
	before := r.cards()[0]
	if ws := mandate.Widens(&before, cards[0]); len(ws) != 1 || strings.Contains(ws[0].Words, "safety ceiling") {
		t.Fatalf("the owner reads more than their own raise: %+v", ws)
	}

	// Held at the guard (here at 2, as a rig issues it unchecked) beside the
	// owner's 5: only the guard is raised, and it's the owner's now.
	atGuard := homeCard("cg", 1_000_000, 1_000_000)
	atGuard.Aggregates = append(atGuard.Aggregates,
		mandate.Aggregate{Quantity: calls, Limit: 5, Window: mandate.WindowCalendarDay},
		mandate.Aggregate{Quantity: calls, Limit: 2, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard})
	r = newRig(t, atGuard)
	r.decide("p1", 100)
	r.decide("p2", 100)
	if d := r.decide("p3", 100); d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("not held at the guard: %+v", d)
	}
	cards, changes, _, why = mandate.Allow(r.cards(), r.held("p3"), false, r.clock)
	if why != "" || len(changes) != 1 {
		t.Fatalf("allow at the guard: %q %+v", why, changes)
	}
	if a := cards[0].Aggregates[1]; a.Limit != 5 || a.Guard() {
		t.Fatalf("the owner's count was changed by the guard's raise: %+v", a)
	}
	if g := cards[0].Aggregates[2]; g.Limit != 3 || g.Guard() {
		t.Fatalf("the raised guard: %+v", g)
	}
}

func TestAnOriginIsExactlyOwnerOrGuard(t *testing.T) {
	for _, s := range []string{" guard", "guard ", "Guard", " owner", "kiff"} {
		if _, err := mandate.ParseOrigin(s); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("ParseOrigin(%q) = %v, want refused: what's stored must be what's shown", s, err)
		}
	}
	for s, want := range map[string]mandate.Origin{"": mandate.OriginOwner, "owner": mandate.OriginOwner, "guard": mandate.OriginGuard, "data": mandate.OriginData} {
		if got, err := mandate.ParseOrigin(s); err != nil || got != want {
			t.Errorf("ParseOrigin(%q) = %q, %v", s, got, err)
		}
	}
}

// Invariant: a total marked as KIFF's fill from a tool's data is exactly one call per object, for ever.
// Category: authority
// Attack: a draft marks a figure of its own, a day's count or money as KIFF's data fill, so the owner never reads it
// as their limit
// Refused: every data total that isn't exactly one call per object, for ever
func TestKIFFsTotalFromDataIsExactlyOnePerObjectForEver(t *testing.T) {
	refund := []domain.ActionSpec{{Name: "DEPLOY_SERVICE", AllowedStates: []string{"HEALTHY"},
		Parameters: []domain.ParameterSpec{{Name: "charge", Type: "string"}}}}
	data := func() mandate.Mandate {
		m := countMandate(2, mandate.WindowCalendarDay)
		m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "charge"},
			Limit: 1, Window: mandate.WindowLifetime, Origin: mandate.OriginData})
		return m
	}
	if err := mandate.Validate(data(), refund); err != nil {
		t.Fatalf("one per charge, for ever: %v", err)
	}
	if !data().Aggregates[1].KIFFs() || !guard().KIFFs() || data().Aggregates[0].KIFFs() {
		t.Fatal("KIFFs: KIFF's two origins are KIFF's, the owner's isn't")
	}
	for name, edit := range map[string]func(*mandate.Aggregate){
		"another figure": func(a *mandate.Aggregate) { a.Limit = 2 },
		"a day":          func(a *mandate.Aggregate) { a.Window = mandate.WindowCalendarDay },
		"for no item":    func(a *mandate.Aggregate) { a.Quantity.Per = "" },
		"money": func(a *mandate.Aggregate) {
			a.Quantity = mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents", Per: "charge"}
		},
		"effects":    func(a *mandate.Aggregate) { a.Measure = mandate.MeasureEffects },
		"extra room": func(a *mandate.Aggregate) { a.ExtraRoom = []mandate.RoomGrant{{ID: "r1", Amount: 5}} },
	} {
		m := data()
		edit(&m.Aggregates[1])
		if err := mandate.Validate(m, refund); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: a data total that isn't one per object, for ever, was kept: %v", name, err)
		}
	}
}
