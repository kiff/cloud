package handlers

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// A browser's step on a page (a fill, a click), held as an irreversible call
// no review classed with no amount read, says why it waits as what it is:
// KIFF can't tell what the step will do there, or whether it can be undone.
// Never the money line: a page fill isn't a payment. Chosen by the call's
// tool alone, its grant's own name included, in every language KIFF writes a
// hold's reason in. Any other tool, or a step with an amount read in a
// currency, keeps its own reason.
func TestAHeldPageStepSaysKIFFCantTellWhatItWillDo(t *testing.T) {
	ask := []map[string]any{askBreach(words.OwnerAskUnknownMoney)}
	en := wordsIn(langEN)
	for _, lang := range []string{"en", "de", "fr", "es", "it", "pt", "nl", "pl", "ar", "he", "ur", "ko", "ja", "zh", "hu", "el", "sl", "ka", "tk"} {
		w := wordsIn(lang)
		line := w.HeldUnknownPageStep
		if line == "" || !strings.Contains(line, "KIFF") || line == w.HeldUnknownMoney || line == w.EachCallAsks || (lang != "en" && line == en.HeldUnknownPageStep) {
			t.Errorf("%s: the line is %q", lang, line)
			continue
		}
		for _, tool := range []string{"browse_act", "browse_act_ab12", "browse_act_ab12_cd34"} {
			e := mandate.Exception{Request: mandate.Request{Action: tool}, Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
			if got := heldReason(e, ask, heldMoney{}, false, w); got != line {
				t.Errorf("%s %s: %q, want the page step's %q", lang, tool, got, line)
			}
			// With the request's own code and no breach code, the same.
			e.Request.OwnerAsk = words.OwnerAskUnknownMoney
			own := askBreach("")
			delete(own, "owner_ask")
			if got := heldReason(e, []map[string]any{own}, heldMoney{}, false, w); got != line {
				t.Errorf("%s %s, the request's code: %q", lang, tool, got)
			}
			// An amount read in a currency: as any call that asks each time.
			if got := heldReason(e, ask, heldMoney{minor: 500, unit: "EUR", scale: 2}, true, w); got != w.EachCallAsks {
				t.Errorf("%s %s with an amount: %q", lang, tool, got)
			}
		}
		// Another tool, a browser's checkout included, keeps the money line.
		for _, tool := range []string{"send_invoice", "browse_checkout", "my_browse_act_tool"} {
			e := mandate.Exception{Request: mandate.Request{Action: tool}, Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
			if got := heldReason(e, ask, heldMoney{}, false, w); got != w.HeldUnknownMoney {
				t.Errorf("%s %s: %q, want the money line", lang, tool, got)
			}
		}
	}
}
