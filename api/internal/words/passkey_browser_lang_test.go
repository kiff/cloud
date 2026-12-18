package words

import (
	"reflect"
	"regexp"
	"sort"
	"testing"
)

// passkeyNames gives a line's {name} values, such as {code} and {time}, sorted and each once.
var passkeyName = regexp.MustCompile(`\{[a-z_]+\}`)

func passkeyNames(s string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, m := range passkeyName.FindAllString(s, -1) {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

// Every language of the passkey page's lines has each line, never empty, and keeps every {name} the English line has:
// these lines are the page's refusals and its emails, so a blank or a lost value would reach the person as written.
func TestThePasskeyPageHasEveryLineInEveryLanguage(t *testing.T) {
	if len(PasskeyBrowsers) < 7 {
		t.Fatalf("%d languages", len(PasskeyBrowsers))
	}
	en := reflect.ValueOf(passkeyBrowserEN)
	for lang, p := range PasskeyBrowsers {
		v := reflect.ValueOf(p)
		for i := 0; i < v.NumField(); i++ {
			name := v.Type().Field(i).Name
			if v.Field(i).Kind() != reflect.String {
				continue
			}
			want, got := en.Field(i).String(), v.Field(i).String()
			if want == "" {
				continue
			}
			if got == "" {
				t.Errorf("%s %s: empty", lang, name)
				continue
			}
			w, g := passkeyNames(want), passkeyNames(got)
			if !reflect.DeepEqual(w, g) {
				t.Errorf("%s %s: %v, want %v", lang, name, g, w)
			}
		}
	}
}
