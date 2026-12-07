package words

import (
	"strings"
	"testing"
)

// Every language written for the restore emails has every line, says
// "account" and never "workspace" or "KIFF Cloud", keeps KIFF's name in the
// subjects, and keeps {until} in the body, so the date is never lost.
func TestEveryRestoreEmailLanguageHasEveryLine(t *testing.T) {
	check := func(code string, e RestoreEmail) {
		lines := map[string]string{
			"LinkSubject": e.LinkSubject, "LinkBody": e.LinkBody, "LinkOnce": e.LinkOnce, "LinkButton": e.LinkButton,
			"LinkNotYou": e.LinkNotYou, "RestoredSubject": e.RestoredSubject, "RestoredBody": e.RestoredBody,
			"RestoredNotYou": e.RestoredNotYou,
		}
		for name, line := range lines {
			if strings.TrimSpace(line) == "" {
				t.Errorf("%s: %s is empty", code, name)
			}
			if strings.Contains(line, "orkspace") || strings.Contains(line, "KIFF Cloud") {
				t.Errorf("%s: %s says workspace or KIFF Cloud: %q", code, name, line)
			}
		}
		if strings.Count(e.LinkBody, "{until}") != 1 {
			t.Errorf("%s: LinkBody must say {until} once: %q", code, e.LinkBody)
		}
		for _, name := range []string{"LinkSubject", "RestoredSubject"} {
			if !strings.Contains(lines[name], "KIFF") {
				t.Errorf("%s: %s lost the name KIFF", code, name)
			}
		}
	}
	check("en", restoreEmailEN)
	for code, e := range RestoreEmails {
		check(code, e)
	}
	// What stopped at once, as the delete card, /account/deleted and the restore page say it.
	if got := restoreEmailEN.RestoreLinkBody("2 January 2027"); !strings.Contains(got, "its connections are signed out") {
		t.Errorf("the link email should say the connections are signed out: %q", got)
	}
	if got := restoreEmailEN.RestoreLinkBody("2 January 2027"); !strings.Contains(got, "until 2 January 2027,") || strings.Contains(got, "{") {
		t.Fatalf("the date isn't in the body: %q", got)
	}
}
