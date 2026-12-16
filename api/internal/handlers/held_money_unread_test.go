package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// A money call held with no amount KIFF read (the R1 refund's approval
// showed only the taf's words) says KIFF couldn't read how much it moves.
// With an amount in a currency, it asks as any money call does; a call that
// isn't money keeps its own reason; and a language without the line says
// EachCallAsks, never English.
func TestAHeldMoneyCallWithNoAmountReadSaysSo(t *testing.T) {
	e := mandate.Exception{Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
	e.Request.Class = mandate.ClassMoney
	en := wordsIn(langEN)
	ask := []map[string]any{askBreach(words.OwnerAskEachCall)}
	if got := heldReason(e, ask, heldMoney{}, false, en); got != en.HeldMoneyAmountUnread() || got == "" {
		t.Errorf("no amount read: %q, want %q", got, en.HeldMoneyAmountUnread())
	}
	for _, unit := range []string{"", "seats", "XXX"} {
		if got := heldReason(e, ask, heldMoney{minor: 4500, unit: unit}, true, en); got != en.HeldMoneyAmountUnread() {
			t.Errorf("an amount in %q isn't money read: %q", unit, got)
		}
	}
	if got := heldReason(e, ask, heldMoney{minor: 2000, unit: "EUR", scale: 2}, true, en); got != en.EachCallAsks {
		t.Errorf("an amount in EUR: %q, want each_call's", got)
	}
	other := e
	other.Request.Class = mandate.ClassIrreversible
	if got := heldReason(other, ask, heldMoney{}, false, en); got != en.EachCallAsks {
		t.Errorf("a reviewed irreversible call: %q, want each_call's", got)
	}
	de := wordsIn("de")
	if de.HeldMoneyAmountUnread() != "" {
		if got := heldReason(e, ask, heldMoney{}, false, de); got != de.HeldMoneyAmountUnread() {
			t.Errorf("de: %q", got)
		}
	} else if got := heldReason(e, ask, heldMoney{}, false, de); got != de.EachCallAsks {
		t.Errorf("de without its line: %q, want each_call's, never English", got)
	}
}
