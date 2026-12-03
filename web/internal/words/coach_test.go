package words

import (
	"reflect"
	"strings"
	"testing"
)

// Every language /upgrade speaks has every Coach settings line, with the
// placeholders English's has, and the stores' line names both stores
// (inflected where the language inflects them: "App Storu").
func TestEveryCoachLanguageHasEveryLine(t *testing.T) {
	if len(coach) != len(UpgradeLanguages) {
		t.Fatalf("Coach lines in %d languages, /upgrade in %d", len(coach), len(UpgradeLanguages))
	}
	holders := map[string][]string{"DefaultF": {"{mode}"}, "SignInUsedByF": {"{app}", "{tafs}"}}
	for _, tag := range UpgradeLanguages {
		c, ok := coach[tag]
		if !ok {
			t.Errorf("%s: no Coach lines", tag)
			continue
		}
		v := reflect.ValueOf(c)
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if f.Name == "Stamps" {
				for j, s := range c.Stamps {
					if strings.TrimSpace(s) == "" {
						t.Errorf("%s: Stamps[%d] is empty", tag, j)
					}
				}
				continue
			}
			s := v.Field(i).String()
			if strings.TrimSpace(s) == "" {
				t.Errorf("%s: %s is empty", tag, f.Name)
			}
			for _, h := range holders[f.Name] {
				if !strings.Contains(s, h) {
					t.Errorf("%s: %s %q has no %s", tag, f.Name, s, h)
				}
			}
		}
		if !strings.Contains(c.Stamps[4], "App Stor") || !strings.Contains(c.Stamps[4], "Google Play") {
			t.Errorf("%s: the stores' line %q doesn't name both stores", tag, c.Stamps[4])
		}
	}
}

// A tag with no lines reads English's.
func TestCoachInFallsBackToEnglish(t *testing.T) {
	if CoachIn("xx").Title != coach["en"].Title {
		t.Fatal("CoachIn doesn't fall back to English")
	}
	if got := CoachIn("en").SignInUsedBy("Gmail", "Invoices, Refunds"); got != "Gmail · used by Invoices, Refunds" {
		t.Errorf("SignInUsedBy = %q", got)
	}
}

// The Coach page says the glossary's words for an admin, a version and a
// connection in the languages the glossary has a column for, or a plural
// written out here.
func TestCoachSaysTheGlossarysTerms(t *testing.T) {
	g := glossary(t)
	plural := map[string]string{"amministratore": "amministratori"}
	for _, tc := range []struct {
		term string
		line func(Coach) string
	}{
		{"admin (a role on the account)", func(c Coach) string { return c.ModeAdminBody + " " + c.StepLogBody }},
		{"version", func(c Coach) string { return c.Stamps[2] + " " + c.Stamps[6] }},
		{"connection", func(c Coach) string { return c.Stamps[2] + " " + c.RemoveNote }},
	} {
		words, ok := g[tc.term]
		if !ok {
			t.Fatalf("the glossary has no %q row", tc.term)
		}
		for i, lang := range Languages {
			if i == 0 {
				continue
			}
			line := strings.ToLower(tc.line(CoachIn(UpgradeTag(lang))))
			want := strings.ToLower(words[i])
			if !strings.Contains(line, want) && (plural[want] == "" || !strings.Contains(line, plural[want])) {
				t.Errorf("%s: %q doesn't say the glossary's %q for %q", lang, line, want, tc.term)
			}
		}
	}
}
