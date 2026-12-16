package gateway

import (
	"strings"
	"testing"
)

// searchFormMark is a driver's mark of a GET search form on the run's site.
func searchFormMark() map[string]any {
	return map[string]any{"method": "get", "action": "https://shop.example/recherche"}
}

// boxSearch is a search through the site's own box: the words typed into
// its field, then Enter, naming the form's GET mark.
func boxSearch(value string) map[string]any {
	no := false
	return steps(
		map[string]any{"fill": "f1", "value": value, "label": "Search", "submits": no},
		map[string]any{"press": "f1", "key": "Enter", "label": "Search", "submits": true, "form": searchFormMark()},
	)
}

// Invariant: a fill submits nothing only when the agents runtime marks every typed value as the job's own words (its fill's ref marked request in the call's _meta dev.kiff/provenance), the fill says submits false, and its value is one printable line of at most 100 characters; then a box search on a GET form is a write
// Category: authority
// Attack: a taf types a value read from the person's mail into a site's search box, leaves the mark out, or sends a long or multi-line value, so the person's data leaves without their yes
// Refused: records, no mark, a mark on another field, unknown, a line break, more than 100 characters, a control or zero-width character, a missing or true submits, or a submit with no GET mark are all irreversible, so the Card asks
func TestABoxSearchIsAWriteOnlyWithTheJobsOwnWords(t *testing.T) {
	req := map[string]string{"f1": MarkRequest}
	for _, words := range []string{"hp 305xl", strings.Repeat("a", 100), "cartouche d'encre « HP » 305 XL"} {
		if c, _ := browserAct().CallClassMarked(boxSearch(words), req); c != ClassWrite {
			t.Fatalf("a box search for %q with the job's own words: %s, want write", words, c)
		}
	}
	no := false
	rec := map[string]string{"f1": MarkRecords}
	asks := map[string]struct {
		args  map[string]any
		marks map[string]string
	}{
		"a value from the person's records": {boxSearch("hp 305xl"), rec},
		"no mark from the runtime":          {boxSearch("hp 305xl"), nil},
		"the mark on another field":         {boxSearch("hp 305xl"), map[string]string{"f2": MarkRequest}},
		"an unknown mark":                   {boxSearch("hp 305xl"), map[string]string{"f1": "unknown"}},
		"a second fill from the records": {steps(
			map[string]any{"fill": "f1", "value": "hp", "label": "Search", "submits": no},
			map[string]any{"fill": "f2", "value": "305xl", "label": "Model", "submits": no},
		), map[string]string{"f1": MarkRequest, "f2": MarkRecords}},
		"a mark KIFF doesn't know": {boxSearch("hp 305xl"), map[string]string{"f1": "Request"}},
		"a line break":             {boxSearch("hp 305xl\nsecond line"), req},
		"a carriage return":        {boxSearch("hp 305xl\rx"), req},
		"101 characters":           {boxSearch(strings.Repeat("a", 101)), req},
		"a zero-width space":       {boxSearch("hp\u200b305xl"), req},
		"a tab":                    {boxSearch("hp\t305xl"), req},
		"a right-to-left mark":     {boxSearch("hp\u200f305xl"), req},
		"a POST form": {steps(
			map[string]any{"fill": "f1", "value": "hp 305xl", "label": "Search", "submits": no},
			map[string]any{"press": "f1", "key": "Enter", "label": "Search", "submits": true,
				"form": map[string]any{"method": "post", "action": "https://shop.example/recherche"}},
		), req},
		"a fill with no submits": {steps(
			map[string]any{"fill": "f1", "value": "hp 305xl", "label": "Search"},
		), req},
		"a fill into a personal field": {steps(
			map[string]any{"fill": "f1", "value": "hp 305xl", "label": "Search", "submits": true},
		), req},
		"a click with no mark after the fill": {steps(
			map[string]any{"fill": "f1", "value": "hp 305xl", "label": "Search", "submits": no},
			map[string]any{"click": "c2", "label": "Go", "submits": true},
		), req},
		"a fill typed key by key": {steps(
			map[string]any{"fill": "f1", "value": "hp 305xl", "keys": true, "label": "Search", "submits": no},
		), req},
		"a value that isn't text": {steps(
			map[string]any{"fill": "f1", "value": 305, "label": "Search", "submits": no},
		), req},
	}
	for name, a := range asks {
		if c, _ := browserAct().CallClassMarked(a.args, a.marks); c != ClassIrreversible {
			t.Errorf("%s: %s, want irreversible", name, c)
		}
	}
}

// Invariant: with no runtime mark, a fill keeps today's class: CallClass reads it as irreversible
// Category: authority
// Attack: a caller that never sets the mark gets a box search through as a write
// Refused: CallClass without the mark is irreversible for any fill
func TestAFillWithoutTheRuntimesMarkStaysIrreversible(t *testing.T) {
	if c, _ := browserAct().CallClass(boxSearch("hp 305xl")); c != ClassIrreversible {
		t.Fatalf("a box search with no mark: %s, want irreversible", c)
	}
}
