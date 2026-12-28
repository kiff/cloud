package mandate

import (
	"context"
	"slices"
	"testing"
	"time"
)

// Invariant: a person's count is of what was done: a call proved to have done nothing leaves it, and never leaves KIFF's own stop beside it
// Category: authority
// Attack: a taf that knocks on a closed door goes on for ever, since each refusal gives its room back; or a proof of one call frees another's room, or a call from before
// Refused: KIFF's stop keeps every try, and with no proof the count does too; a Card from before counts tries as it did
func TestACallThatDidNothingLeavesThePersonsCountAndNotKIFFsStop(t *testing.T) {
	testCountOfWhatWasDone(t, NewMemoryStore(), "t1")
}

func testCountOfWhatWasDone(t *testing.T, s Store, tenant string) {
	t.Helper()
	at := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	done := countOf(2, WindowCalendarDay)
	done.Measure = MeasureEffects
	tries := countOf(2, WindowCalendarDay)
	for holder, own := range map[string]Aggregate{"new": done, "before": tries} {
		m := Mandate{ID: "card-" + holder, TenantID: tenant, Subject: holder, Domain: "gateway", OnExceed: OnExceedRefuse, Grants: tools("mail"),
			Aggregates: []Aggregate{own, KIFFGuard()}, ValidFrom: at.Add(-time.Hour)}
		if err := s.Issue(t.Context(), m, "owner"); err != nil {
			t.Fatal(err)
		}
		n := 0
		call := func(id string) bool {
			t.Helper()
			n++
			now := at.Add(time.Duration(n) * time.Minute)
			d, err := NewAuthorizer(s, nil, func() time.Time { return now }).Authorize(t.Context(), tenant, holder+"-"+id, Request{Subject: holder, Domain: "gateway", Action: "mail"})
			if err != nil {
				t.Fatal(err)
			}
			return d.Allowed()
		}
		nothing := func(id string) {
			t.Helper()
			if _, err := s.(EffectReleaseStore).ReleaseEffects(context.Background(), NoEffectEvidence{TenantID: tenant, ProposalID: holder + "-" + id, Subject: holder, Action: "mail",
				At: at.Add(time.Duration(n)*time.Minute + time.Second), Source: "gateway:connection_refusal", EvidenceID: holder + "-" + id, Reason: "refused before sending"}); err != nil {
				t.Fatal(err)
			}
		}
		used := func() (theirs, stop int64) {
			t.Helper()
			now := at.Add(time.Duration(n)*time.Minute + 2*time.Second)
			for i, a := range m.Aggregates {
				b, err := ReadLimitBalance(context.Background(), s, tenant, m, a, now, "")
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					theirs = b.Net
				} else {
					stop = b.Net
				}
			}
			return theirs, stop
		}
		if !call("a") || !call("b") || call("c") {
			t.Fatalf("%s: two a day", holder)
		}
		nothing("b")
		if theirs, stop := used(); holder == "new" && theirs != 1 || holder == "before" && theirs != 2 || stop != 2 {
			t.Errorf("%s: after one did nothing, their count has %d and KIFF's stop %d", holder, theirs, stop)
		}
		if went := call("d"); went != (holder == "new") {
			t.Errorf("%s: the next call went: %v", holder, went)
		}
		if call("e") {
			t.Errorf("%s: one given back freed two", holder)
		}
	}
}

// Invariant: KIFF's own stop stands on each Card whose count is of what was done, and on none whose count is of every try
// Category: authority
// Attack: a Card that counts what was done comes with no stop, by a rule or a signature of its own, so nothing ends a taf that knocks
// Refused: KIFF wants its stop there, whatever else the Card holds; one with a count of every call's tries needs none
func TestACountOfWhatWasDoneHasKIFFsStop(t *testing.T) {
	now := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	done := func(a Aggregate) Aggregate { a.Measure = MeasureEffects; return a }
	day := WindowCalendarDay
	some := countOf(3, day)
	some.Quantity.Actions = []string{"mail"}
	for name, c := range map[string]struct {
		totals []Aggregate
		want   bool
	}{
		"three done a day":                       {[]Aggregate{done(countOf(3, day))}, true},
		"three done a day for each person":       {[]Aggregate{done(forEach(countOf(3, day)))}, true},
		"three done, and a sum":                  {[]Aggregate{done(countOf(3, day)), sumOf(100, day)}, true},
		"three tries a day":                      {[]Aggregate{countOf(3, day)}, false},
		"three done, and ten tries":              {[]Aggregate{done(countOf(3, day)), countOf(10, day)}, false},
		"three done, and ten tries of one tool":  {[]Aggregate{done(countOf(3, day)), some}, true},
		"three done, and ten tries for each one": {[]Aggregate{done(countOf(3, day)), forEach(countOf(10, day))}, true},
		"a sum alone":                            {[]Aggregate{sumOf(100, day)}, false},
	} {
		if got := NeedsGuard(heldCard("a", OnExceedOwner, c.totals, tools("mail", "post")...), nil, nil, now); got != c.want {
			t.Errorf("%s: KIFF's stop %v, want %v", name, got, c.want)
		}
	}
}

// Invariant: a person's count may move from every try to what was done with nothing said, and KIFF's own stop never does
// Category: authority
// Attack: a change turns KIFF's stop into a count of what was done, so refused calls no longer count towards it, and nothing says so
// Refused: only an owner's count of calls keeps its place that way; where the stop goes for one of those, the change says it went
func TestKIFFsOwnStopNeverBecomesACountOfWhatWasDone(t *testing.T) {
	day := WindowCalendarDay
	done := func(a Aggregate) Aggregate { a.Measure = MeasureEffects; return a }
	for name, c := range map[string]struct {
		was, is Aggregate
		keeps   bool
	}{
		"theirs, tries to done":       {countOf(3, day), done(countOf(3, day)), true},
		"theirs, done to tries":       {done(countOf(3, day)), countOf(3, day), false},
		"the stop, tries to done":     {KIFFGuard(), done(KIFFGuard()), false},
		"the stop to theirs, of done": {KIFFGuard(), done(countOf(GuardLimit, day)), false},
		"theirs to the stop, of done": {countOf(GuardLimit, day), done(KIFFGuard()), false},
		"the stop as it was":          {KIFFGuard(), KIFFGuard(), true},
	} {
		if got := keepsMeasure(c.was, c.is); got != c.keeps {
			t.Errorf("%s: kept %v, want %v", name, got, c.keeps)
		}
	}
	was := heldCard("a", OnExceedOwner, []Aggregate{KIFFGuard()}, tools("mail")...)
	is := heldCard("a", OnExceedOwner, []Aggregate{done(countOf(GuardLimit, day))}, tools("mail")...)
	gone := func(words string) bool { return words == CeilingGone }
	if ws := Widens(&was, is); !slices.ContainsFunc(ws, func(w Widening) bool { return gone(w.Words) }) {
		t.Errorf("the stop went for a count of what was done, and the Card says %v", ws)
	}
	ws, sure := WidensTogether("rae", []Mandate{was}, []Mandate{is}, time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC))
	if !sure || !slices.ContainsFunc(ws, func(w TogetherWidening) bool { return gone(w.Words) }) {
		t.Errorf("the stop went for a count of what was done, and of all its holder may do KIFF says %v (sure %v)", ws, sure)
	}
}
