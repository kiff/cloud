package contract

import (
	"testing"
	"time"
)

// Invariant: what KIFF took a tool for on a day is read from what it kept, and nothing is guessed where it kept nothing
// Category: truth
// Attack: a day before the oldest class kept, a list out of order, an open one, a class nobody has, or one too long
// Refused: no class is said
func TestTheClassAToolHadOnADay(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }
	was := []ClassSpan{{Class: ClassIrreversible, Until: day(10)}, {Class: ClassDelete, From: day(10), Until: day(20)}}
	for at, want := range map[time.Time]string{day(1): ClassIrreversible, day(10): ClassDelete, day(19): ClassDelete, day(20): "", day(25): "", {}: ""} {
		if got := ClassOn(was, at); got != want {
			t.Errorf("on %s: %q, want %q", at.Format(time.DateOnly), got, want)
		}
	}
	if got := ClassOn([]ClassSpan{{Class: ClassDelete, From: day(10), Until: day(20)}}, day(9)); got != "" {
		t.Errorf("before the oldest kept: %q", got)
	}
	if len(ReadClassSpans(was)) != 2 {
		t.Error("a list that reads is none")
	}
	for name, bad := range map[string][]ClassSpan{
		"out of order":        {was[1], was[0]},
		"one inside another":  {{Class: ClassDelete, Until: day(10)}, {Class: ClassMoney, From: day(5), Until: day(20)}},
		"still open":          {{Class: ClassDelete}},
		"ended before it was": {{Class: ClassDelete, From: day(9), Until: day(8)}},
		"a class nobody has":  {{Class: "harmless", Until: day(8)}},
		"more than are kept":  make([]ClassSpan, ClassSpansMax+1),
	} {
		if got := ReadClassSpans(bad); got != nil {
			t.Errorf("%s: %v", name, got)
		}
	}
}
