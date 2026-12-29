package words

import "testing"

// Every language that writes Activity's lines says a call its connection stopped in a line of its own: never empty, never the
// English one, and never the line of a refusal, which says that nothing was sent.
func TestEveryLanguageSaysThatTheConnectionStoppedACall(t *testing.T) {
	seen := map[string]string{}
	check := func(l string, w Activity) {
		line := w.ConnectionStopped
		if line == "" || line == w.ConnectionRefused("") || line == w.AppRefusedCounts("") {
			t.Errorf("%s: %q", l, line)
		}
		if other, ok := seen[line]; ok {
			t.Errorf("%s says %s's line: %q", l, other, line)
		}
		seen[line] = l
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
	if len(seen) < 43 {
		t.Errorf("%d languages", len(seen))
	}
}
