package words

import "testing"

// Every language that writes Activity's lines says a page its site refused in a line of its own: never empty, never another
// language's, and never the line of a connection's refusal, which says that nothing was sent. One says that the
// call still counts toward the day's limits, and the other that it doesn't.
func TestEveryLanguageSaysThatTheSiteRefusedAPage(t *testing.T) {
	seen := map[string]string{}
	check := func(l string, w Activity) {
		if w.SiteRefused == w.SiteRefusedNotCounted {
			t.Errorf("%s: a call that counts and one that doesn't read alike: %q", l, w.SiteRefused)
		}
		// The two begin alike, with what the site got, and end apart, with the day's limits.
		if a, b := []rune(w.SiteRefused), []rune(w.SiteRefusedNotCounted); len(a) < 30 || len(b) < 30 || string(a[:30]) != string(b[:30]) {
			t.Errorf("%s: %q and %q don't begin alike", l, w.SiteRefused, w.SiteRefusedNotCounted)
		}
		for _, line := range []string{w.SiteRefused, w.SiteRefusedNotCounted} {
			if line == w.ConnectionRefused("") || line == w.ConnectionRefusedNothingDone("") || line == w.ConnectionStopped {
				t.Errorf("%s: %q", l, line)
			}
			if at, ok := seen[line]; ok {
				t.Errorf("%s says %s's line: %q", l, at, line)
			}
			seen[line] = l
		}
	}
	for _, l := range All {
		check(string(l), Of(l).Activity)
	}
	for _, m := range []map[string]EmailLines{emailCardLinesMore, emailCardLinesEU, emailCardLinesRest} {
		for code := range m {
			w, ok := emailWordsFor(Lang(code))
			if !ok {
				t.Errorf("%s: no words", code)
				continue
			}
			check(code, w.Activity)
		}
	}
	if len(seen) != 2*48 {
		t.Errorf("%d lines, want two for each of 48 languages", len(seen))
	}
}
