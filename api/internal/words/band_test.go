package words

import (
	"strings"
	"testing"
)

// Invariant: each language says the whole band in its own words, and a limit's rest with both figures, once each
// Category: truth
// Attack: a language that lacks a line leaves an empty sentence there; one that lost {left} says how much was set and not what's left
// Refused: the same lines in every language, none empty, each figure once, and no two windows that read alike
func TestTheBandIsWholeInEachLanguage(t *testing.T) {
	if len(band) != len(begins) {
		t.Fatalf("%d languages, and KIFF has lines in %d", len(band), len(begins))
	}
	for lang, lines := range band {
		if len(lines) != len(band[EN]) {
			t.Errorf("%s has %d lines of %d", lang, len(lines), len(band[EN]))
		}
		w := Of(lang)
		if none, but, reads := w.AsksNone(false), w.AsksNone(true), w.OnlyReads(); none == "" || but == "" || reads == "" || none == but || none == reads || but == reads {
			t.Errorf("%s: %q, %q, %q", lang, none, but, reads)
		}
		seen := map[string]string{}
		for window := range leftOver {
			said := w.LeftOf("31", "93", window)
			if strings.Count(said, "31") != 1 || strings.Count(said, "93") != 1 || strings.ContainsAny(said, "{}") || seen[said] != "" {
				t.Errorf("%s over %s: %q (as over %q)", lang, window, said, seen[said])
			}
			seen[said] = window
		}
	}
	for lang := range band {
		w, seen := Of(lang), map[string]bool{}
		for _, why := range []string{"not_read", "not_worded", "not_gateway"} {
			if said := w.BandUnread(why); said == "" || seen[said] || said == w.AsksNone(false) {
				t.Errorf("%s, %s: %q", lang, why, said)
			}
			seen[w.BandUnread(why)] = true
		}
	}
	if said := Of(EN).BandUnread("a_reason_of_tomorrow"); said != "" {
		t.Errorf("a reason KIFF has no words for reads %q", said)
	}
	if said := Of(EN).LeftOf("31", "93", "a_window_of_tomorrow"); said != "" {
		t.Errorf("a window KIFF has no words for reads %q", said)
	}
}
