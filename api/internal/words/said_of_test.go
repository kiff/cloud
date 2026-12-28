package words

import (
	"strings"
	"testing"
)

// Invariant: every language that says a Card's lines asks who sees what a tool does, and says what's kept of the answer
// Category: truth of what's signed
// Attack: a language with none of it, one that drops the tool's name, or one whose answers can't be told apart
func TestWhoSeesAToolIsSaidInEveryLanguage(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL}
	for tag := range EmailMore {
		if EmailGroupComplete(Lang(tag), "cardlines") {
			langs = append(langs, Lang(tag))
		}
	}
	if len(langs) < 45 {
		t.Fatalf("only %d languages", len(langs))
	}
	for _, l := range langs {
		w := Of(l)
		q := w.WhoSees("Log it")
		for _, said := range []string{q.Ask, w.SaidNobodySees("Log it"), w.ChangedSinceSaid("Log it"), w.LooksByItsApp("Log it"), w.ChangedSinceApproved("Log it")} {
			if strings.Count(said, "Log it") != 1 || strings.Contains(said, "{0}") {
				t.Errorf("%s: %q", l, said)
			}
		}
		if w.SumAsks() == "" || strings.Contains(w.SumAsks(), "{") {
			t.Errorf("%s: of a sum it says %q", l, w.SumAsks())
		}
		if q.Nobody == "" || q.Yes == "" || q.Unknown == "" || q.Nobody == q.Yes || q.Yes == q.Unknown || q.Nobody == q.Unknown {
			t.Errorf("%s: its answers are %+v", l, q)
		}
	}
}
