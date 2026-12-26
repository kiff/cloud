package contract

import (
	"slices"
	"testing"
)

func TestWhatARecordIsAboutIsWrittenOneWay(t *testing.T) {
	for v, words := range map[string][]string{"pay": {"pay"}, "ids bank": {"bank", "ids"}, "pay ids bank health": {"health", "pay", "bank", "ids"},
		"": {}, " ": {"pay", "pay"}, "  ": {"pay", "Bank"}, "   ": {""}} {
		if got := AboutValue(words); got != "" && got != v || got == "" && len(v) > 0 && v[0] != ' ' {
			t.Errorf("%q: %q, want %q", words, got, v)
		}
	}
	for _, v := range []string{"", "bank ids", "pay pay", "pay ", "salary", "pay,ids"} {
		if AboutWords(v) != nil {
			t.Errorf("%q was read", v)
		}
	}
	if !slices.Equal(AboutWords("pay health"), []string{"pay", "health"}) {
		t.Error("what's written isn't read")
	}
}
