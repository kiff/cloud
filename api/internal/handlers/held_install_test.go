package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Coach's held version_install says what the approval is for: a new version
// goes live only once the owner approves it, never only "Each call asks you
// first", which reads as the taf asking on each of its own calls. In each of
// KIFF's Card languages its own line, and in a language without it the count
// line, never English. Any other each-call hold keeps the count line.
func TestCoachsHeldInstallSaysANewVersionWaitsForYou(t *testing.T) {
	install := mandate.Exception{Action: "version_install", Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
	each := []map[string]any{askBreach("")}
	en := wordsIn(langEN)
	for _, lang := range []string{"en", "de", "fr", "es", "it", "pt", "pt-BR", "nl", "pl"} {
		w := wordsIn(lang)
		line := w.HeldInstall()
		if line == "" || line == w.EachCallAsks || (lang != "en" && line == en.HeldInstall()) || (lang == "pt-BR" && line == wordsIn("pt").HeldInstall()) {
			t.Errorf("%s: the line is %q", lang, line)
			continue
		}
		if got := heldReason(install, each, heldMoney{}, false, w); got != line {
			t.Errorf("%s: an install held at every call: %q", lang, got)
		}
		other := mandate.Exception{Action: "refund", Breaches: install.Breaches}
		if got := heldReason(other, each, heldMoney{}, false, w); got == line {
			t.Errorf("%s: another tool's hold took the install's line", lang)
		}
	}
	for _, lang := range []string{"ar", "ko", "ja"} {
		w := wordsIn(lang)
		if w.HeldInstall() != "" {
			continue // a language that has it is checked above once it's added there
		}
		if got := heldReason(install, each, heldMoney{}, false, w); got != w.EachCallAsks {
			t.Errorf("%s: without its line, the count line, never English: %q", lang, got)
		}
	}
}
