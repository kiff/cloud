package words

import (
	"strings"
	"testing"
)

// The question a new phone or tablet asks before it may replace one of the person's devices
// is in every language device approval speaks, each answer takes its device's name where
// the line has one, and approving says the chosen one is removed.
func TestTheReplaceQuestionInEveryDeviceLanguage(t *testing.T) {
	en := device["en"]
	for tag, d := range device {
		lines := map[string]string{
			"ReplaceAskPhone": d.ReplaceAskPhone, "ReplaceAskTablet": d.ReplaceAskTablet,
			"ReplaceYesF": d.ReplaceYesF, "ReplaceWhenF": d.ReplaceWhenF,
			"ReplaceKeep": d.ReplaceKeep, "ReplaceRemovesF": d.ReplaceRemovesF,
		}
		parts := map[string]int{"ReplaceYesF": 1, "ReplaceWhenF": 2, "ReplaceRemovesF": 1}
		for name, line := range lines {
			if strings.TrimSpace(line) == "" {
				t.Errorf("%s: %s is empty", tag, name)
			}
			if n := strings.Count(line, "%s"); n != parts[name] || strings.Count(line, "%") != n {
				t.Errorf("%s: %s %q takes %d parts, want %d", tag, name, line, n, parts[name])
			}
		}
		if !strings.HasSuffix(d.ReplaceAskPhone, "?") || !strings.HasSuffix(d.ReplaceAskTablet, "?") {
			t.Errorf("%s: the replace question must be a question", tag)
		}
		if d.ReplaceAskPhone == d.ReplaceAskTablet {
			t.Errorf("%s: a tablet is asked as a phone", tag)
		}
		if got := d.ReplaceYes("Zx9 Phone"); !strings.Contains(got, "Zx9 Phone") {
			t.Errorf("%s: %q leaves out the device", tag, got)
		}
		if got := d.ReplaceWhen("3 Nov", "5 Dec"); !strings.Contains(got, "3 Nov") || !strings.Contains(got, "5 Dec") {
			t.Errorf("%s: %q leaves out a day", tag, got)
		}
		if got := d.ReplaceRemoves("Zx9 Phone"); !strings.Contains(got, "Zx9 Phone") {
			t.Errorf("%s: %q leaves out the device", tag, got)
		}
		if tag != "en" && (d.ReplaceAskPhone == en.ReplaceAskPhone || d.ReplaceRemovesF == en.ReplaceRemovesF || d.ReplaceKeep == en.ReplaceKeep) {
			t.Errorf("%s: the replace question reads English", tag)
		}
	}
	if len(device) < 8 {
		t.Errorf("device approval speaks %d languages, want 8", len(device))
	}
}
