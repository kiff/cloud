package words

import (
	"sort"
	"strings"
	"testing"
)

// notInTheApp are the EmailMore languages the apps don't ship (kiff/tafs app/strings): only the emails speak them, so
// the approval window, which only the apps show, isn't written in them yet.
var notInTheApp = map[string]bool{"dv": true, "dz": true, "si": true, "ta": true, "tg": true}

// TestTheWindowIsInEveryAppLanguage: every language the apps ship beyond the eight has the approval window's four
// lines, whole and with no problem, so a phone in it never reads them in English; and a count reads its own form.
func TestTheWindowIsInEveryAppLanguage(t *testing.T) {
	var langs []string
	for l := range EmailMore {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	en := Of(EN)
	for _, l := range langs {
		if notInTheApp[l] {
			if EmailGroupComplete(Lang(l), groupWindow) {
				t.Errorf("%s isn't an app language: drop it from notInTheApp now it has the window", l)
			}
			continue
		}
		if !EmailGroupComplete(Lang(l), groupWindow) {
			t.Errorf("%s: the window's lines aren't whole", l)
			continue
		}
		for _, p := range EmailLinesProblems(EmailMore[l]) {
			if strings.HasPrefix(p, "Window") {
				t.Errorf("%s: %s", l, p)
			}
		}
		w := Of(Lang(l))
		for name, got := range map[string]string{
			"WindowNextApproval": w.WindowNextApproval, "WindowAgainUnderMinute": w.WindowAgainUnderMinute,
			"WindowNoneNextMinute": w.WindowNoneNextMinute, "WindowNoneMinutes(5)": w.WindowNoneMinutes(5),
		} {
			if got == "" || strings.Contains(got, "fingerprint") || strings.Contains(got, "{") {
				t.Errorf("%s: %s reads %q", l, name, got)
			}
		}
		forms, isForms := parseForms(EmailMore[l]["WindowNoneMinutes"])
		for _, n := range []int{2, 3, 5, 11, 21, 102} {
			if form, ok := forms["two"]; isForms && ok && pluralCategory(l, int64(n), false) == "two" && !strings.Contains(form, "{0}") {
				continue // a dual may say two in its noun, as Arabic's الدقيقتين does; every other form shows the count
			}
			if got := w.WindowNoneMinutes(n); !strings.Contains(got, w.Count(int64(n))) {
				t.Errorf("%s: WindowNoneMinutes(%d) has no count: %q", l, n, got)
			}
		}
	}
	if en.WindowNoneMinutes(5) != "No fingerprint or face for the next 5 minutes" {
		t.Error("English is unchanged")
	}
}

// TestTheWindowTakesTheLanguagesForm: a language that writes "minute" by count writes each count its own way.
func TestTheWindowTakesTheLanguagesForm(t *testing.T) {
	for _, c := range []struct {
		lang string
		n    int
		want string
	}{
		{"cs", 3, "Příští 3 minuty bez otisku prstu nebo obličeje"},
		{"cs", 5, "Příštích 5 minut bez otisku prstu nebo obličeje"},
		{"hr", 21, "Bez otiska prsta ili lica sljedeću 21 minutu"},
		{"sl", 2, "Naslednji 2 minuti brez prstnega odtisa ali obraza"},
		{"ro", 20, "Fără amprentă sau față în următoarele 20 de minute"},
		{"ar", 5, "دون بصمة إصبع أو وجه خلال 5 دقائق"},
		{"ar", 2, "دون بصمة إصبع أو وجه خلال الدقيقتين القادمتين"},
	} {
		if got := Of(Lang(c.lang)).WindowNoneMinutes(c.n); got != c.want {
			t.Errorf("%s %d: %q, want %q", c.lang, c.n, got, c.want)
		}
	}
}

// TestLinesFromHeader: a phone in a language KIFF has lines in reads them, the eight or the more; English otherwise.
func TestLinesFromHeader(t *testing.T) {
	for header, want := range map[string]Lang{
		"": EN, "ar": "ar", "he-IL, en;q=0.9": "he", "ur_PK": "ur", "pt-BR": "pt-BR", "de-AT": DE,
		"tlh, ja;q=0.5": "ja", "tlh": EN, "en, ar;q=0.9": EN, "ar;q=0.4, fr;q=0.6": FR,
	} {
		if got := LinesFromHeader(header); got != want {
			t.Errorf("%q: %s, want %s", header, got, want)
		}
	}
}
