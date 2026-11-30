package mandate

import (
	"strings"
	"testing"
)

// The reason a call off a Card's recipients was held quotes the value in ASCII:
// a look-alike letter or an invisible character reads as its escape, never as
// the address the owner meant.
func TestAResourceReasonQuotesItsValueInASCII(t *testing.T) {
	got := resourceReason("to", "op\u0435rator@desk.example", true)
	if got != `to "op\u0435rator@desk.example" is not one this card applies to` || strings.ContainsRune(got, '\u0435') {
		t.Errorf("%q", got)
	}
	if got := resourceReason("to", "a\u200b@x.example", true); !strings.Contains(got, `\u200b`) {
		t.Errorf("a zero-width space: %q", got)
	}
}
