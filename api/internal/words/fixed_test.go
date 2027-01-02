package words

import (
	"strings"
	"testing"
)

// Every language that has the held lines says, in its own words, who set the values a connection fixed, and that some can't be
// shown: never empty, never English outside English, and the two lines apart.
func TestFixedInEveryLanguage(t *testing.T) {
	en := Of(EN)
	for _, l := range heldLanguages() {
		w := Of(l)
		heading, unsaid := w.FixedByConnection(), w.FixedUnsaid()
		if heading == "" || unsaid == "" {
			t.Errorf("%s: a line is missing (%q, %q)", l, heading, unsaid)
			continue
		}
		if heading == unsaid {
			t.Errorf("%s: the heading and the unsaid line are the same", l)
		}
		if l != EN && (heading == en.FixedByConnection() || unsaid == en.FixedUnsaid()) {
			t.Errorf("%s: a line falls back to English", l)
		}
	}
}

// fixed.json holds no language that KIFF doesn't write in, so no line stands where nobody reads it.
func TestFixedHoldsOnlyKnownLanguages(t *testing.T) {
	known := map[Lang]bool{}
	for _, l := range heldLanguages() {
		known[l] = true
	}
	for l := range fixedWords {
		if !known[l] {
			t.Errorf("fixed.json has %s, which KIFF doesn't write in", l)
		}
	}
}

// Every such language says when a record that a held call names was made, and by which step where its values can't be shown, with the
// time and the step in them; and that what it was made with couldn't be read. Never in English outside English.
func TestMadeBeforeInEveryLanguage(t *testing.T) {
	en := Of(EN)
	for _, l := range heldLanguages() {
		w := Of(l)
		with, unsaid := w.MadeWith("AT"), w.MadeUnsaid("AT", "STEP")
		if strings.Count(with, "AT") != 1 || strings.Count(unsaid, "AT") != 1 || strings.Count(unsaid, "STEP") != 1 || strings.ContainsAny(with+unsaid, "{}") {
			t.Errorf("%s: %q, %q", l, with, unsaid)
		}
		if unread := w.MadeUnread(); unread == "" || strings.ContainsAny(unread, "{}") || l != EN && unread == en.MadeUnread() {
			t.Errorf("%s: unread %q", l, unread)
		}
		if l != EN && (with == en.MadeWith("AT") || unsaid == en.MadeUnsaid("AT", "STEP")) {
			t.Errorf("%s: a line falls back to English", l)
		}
	}
}

// Every such language says by which name a thing was found in the app, and when: the name once, between quotes and in its own direction,
// with nothing in it read as a place of ours; and that its name couldn't be told. Both name who read or couldn't.
func TestTheNameOfAThingInEveryLanguage(t *testing.T) {
	en := Of(EN)
	for _, l := range heldLanguages() {
		w := Of(l)
		said, unread := w.Named("AT", "{date} NAME"), w.NameUnread()
		_, before, ok := strings.Cut(said, "\u2068{date} NAME\u2069")
		if !ok || strings.Count(said, "AT") != 1 || strings.ContainsAny(before, "{}") || !strings.Contains(said, "taf") {
			t.Errorf("%s: %q", l, said)
		}
		if r := []rune(said); len(r) == 0 || !strings.ContainsRune("“«„\"‘「»", r[0]) || r[1] != '\u2068' && r[2] != '\u2068' {
			t.Errorf("%s: the name doesn't open the line, between quotes: %q", l, said)
		}
		if !strings.Contains(unread, "KIFF") || strings.ContainsAny(unread, "{}") {
			t.Errorf("%s: unread %q", l, unread)
		}
		if l != EN && (said == en.Named("AT", "{date} NAME") || unread == en.NameUnread()) {
			t.Errorf("%s: a line falls back to English", l)
		}
	}
}
