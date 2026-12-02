package words

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Every widening line mandate writes (add("…", "<format>", …), phrase{"<format>", …} and the openings'
// own) has its wording in each Card language, taking the same arguments: the owner never reads English
// before the fingerprint in a language KIFF speaks.
func TestEveryWideningLineIsWordedInEveryCardLanguage(t *testing.T) {
	var src strings.Builder
	for _, f := range []string{"../mandate/widens.go", "../mandate/purchase_rule.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src.Write(b)
	}
	re := regexp.MustCompile(`(?:add\("[a-z_]+", |phrase\{|format: )"((?:[^"\\]|\\.)+)"`)
	formats := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(src.String(), -1) {
		formats[strings.ReplaceAll(m[1], `\'`, `'`)] = true
	}
	// The purchase limits' names join their format at run time ("Raises %s's limit " + l.name).
	for _, n := range []string{"per purchase", "a day", "purchases an hour", "purchases a day"} {
		formats["Raises %s's limit "+n] = true
	}
	delete(formats, "Raises %s's limit ")
	// cloud#270's line for goods sent to a new address, worded before it lands.
	formats["Delivers %s's purchases to a new address"] = true
	if len(formats) < 25 {
		t.Fatalf("found %d widening lines in mandate, want them all (the pattern may have missed some): %v", len(formats), formats)
	}
	sample := map[string]any{"s": "refund", "d": 3}
	verbs := regexp.MustCompile(`%(?:\[\d\])?([sd])`)
	for _, l := range []Lang{DE, FR, ES, IT, PT, NL, PL} {
		for f := range formats {
			var args []any
			for _, v := range verbs.FindAllStringSubmatch(f, -1) {
				args = append(args, sample[v[1]])
			}
			got, ok := WideningIn(l, f, args)
			if !ok || got == "" {
				t.Errorf("%s: no wording for %q", l, f)
				continue
			}
			if strings.Contains(got, "refund") != strings.Contains(f, "%s") {
				t.Errorf("%s: %q drops its argument: %q", l, f, got)
			}
		}
		if got, ok := WideningIn(l, "Lets %s move money (only %s %s)", []any{"refund", "currency", "EUR"}); !ok || !strings.Contains(got, "EUR") {
			t.Errorf("%s: an opening limited to one value: %q", l, got)
		}
		for _, w := range []WindowCode{"rolling_1h", "calendar_day", "rolling_24h", "rolling_7d", "lifetime"} {
			if widenWindows[l][w] == "" {
				t.Errorf("%s: no words for the window %s", l, w)
			}
		}
	}
	// A date is the language's own; English keeps mandate's words (no wording here).
	at := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	if got, _ := WideningIn(DE, "Starts the Card earlier, on %s", []any{at}); !strings.Contains(got, "2. Jan") {
		t.Errorf("de date: %q", got)
	}
	if _, ok := WideningIn(EN, "Adds the action %s", []any{"refund"}); ok {
		t.Error("English is mandate's own words")
	}
	if got, ok := WideningIn("pt-BR", "Adds the action %s", []any{"refund"}); !ok || !strings.Contains(got, "refund") {
		t.Errorf("pt-BR reads Portuguese: %q", got)
	}
}
