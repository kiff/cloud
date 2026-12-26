package words

import (
	"strings"
	"testing"
)

// Each language of this email has every line, in its own words, with what was bought in the two that say it and nowhere else.
func TestTheBoughtEmailIsWholeInEachLanguage(t *testing.T) {
	if len(BoughtEmails) != 7 {
		t.Errorf("%d languages beside English", len(BoughtEmails))
	}
	for lang, e := range BoughtEmails {
		got, in := BoughtEmailFor(Lang(lang))
		if got != e || in != Lang(lang) {
			t.Errorf("%s reads %s", lang, in)
		}
		for name, line := range map[string][3]string{"Subject": {e.Subject, boughtEmailEN.Subject, "{amount} {shop}"}, "Body": {e.Body, boughtEmailEN.Body, "{agent} {amount} {shop}"},
			"Test": {e.Test, boughtEmailEN.Test}, "Stop": {e.Stop, boughtEmailEN.Stop}, "StopButton": {e.StopButton, boughtEmailEN.StopButton}, "Start": {e.Start, boughtEmailEN.Start}} {
			if strings.TrimSpace(line[0]) == "" || line[0] == line[1] {
				t.Errorf("%s: %s is %q", lang, name, line[0])
			}
			says := strings.Fields(line[2])
			if strings.Count(line[0], "{") != len(says) {
				t.Errorf("%s: %s holds other than %v: %q", lang, name, says, line[0])
			}
			for _, v := range says {
				if strings.Count(line[0], v) != 1 {
					t.Errorf("%s: %s lacks %s: %q", lang, name, v, line[0])
				}
			}
		}
	}
	if _, in := BoughtEmailFor("bg"); in != EN {
		t.Errorf("one it has no words in reads %s", in)
	}
}
