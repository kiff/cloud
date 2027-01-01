package words

import (
	"strings"
	"testing"
)

// A regional variant's held lines are its own: pt-BR is a copy of pt's words,
// which the held lines' catalogs never hold, so each line is found through the
// variant (heldLine), in Brazil's words, never "" and never pt's.
func TestBrazilsHeldLinesAreItsOwn(t *testing.T) {
	br, pt := Of("pt-BR"), Of(PT)
	for name, line := range map[string]func(*Words) string{
		"HeldInstall":           (*Words).HeldInstall,
		"HeldMoneyAmountUnread": (*Words).HeldMoneyAmountUnread,
		"HeldHandsOutRead":      (*Words).HeldHandsOutRead,
		"HeldHandOver":          (*Words).HeldHandOver,
		"HeldRecordsOut":        (*Words).HeldRecordsOut,
		"HeldAskedAgain":        (*Words).HeldAskedAgain,
	} {
		got := line(br)
		if got == "" || got == line(pt) || got == line(Of(EN)) {
			t.Errorf("pt-BR %s = %q: want Brazil's own line", name, got)
		}
		if line(pt) == "" {
			t.Errorf("pt %s is empty", name)
		}
	}
}

// What a yes hands over, and that a question asked twice is done once, are said in every language KIFF writes to people
// in, in that language: an ask that only says "each call asks" doesn't say who gets the links, and somebody who can't read
// that it's one question may wait for a second.
func TestEveryLanguageSaysWhatAYesDoes(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	for name, of := range map[string]func(*Words) string{"HeldHandOver": (*Words).HeldHandOver, "HeldAskedAgain": (*Words).HeldAskedAgain,
		"Connects":         func(w *Words) string { return w.Connects("Shop", "", "ana@example.com", "Refund") },
		"HandsOff":         func(w *Words) string { return w.HandsOff("Billing") },
		"Connects, unsaid": func(w *Words) string { return w.Connects("", "Shop", "", "Refund") },
		"ConnectsSites":    func(w *Words) string { return w.ConnectsSites("shop.example", "Refund") }} {
		seen := map[string]Lang{}
		for _, l := range langs {
			line := of(Of(l))
			if had, twice := seen[line]; line == "" || twice {
				t.Errorf("%s in %s: %q, the same as %q", name, l, line, had)
			}
			seen[line] = l
		}
	}
}

// Invariant: the line for a site says no account, and is an app's line in all else
// Category: truth
// Attack: none here: a language writes its brackets in a way of its own, so the account's place, or half of it, stays
// Refused: in every language the line is the app's own without the account and its brackets, with the sites and the tools whole
func TestASitesLineSaysNoAccountInEveryLanguage(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	for _, l := range langs {
		w := Of(l)
		got, app := w.ConnectsSites("shop.example, docs.example.org", "Open a page"), w.Connects("", "shop.example, docs.example.org", "ANA", "Open a page")
		if strings.ContainsAny(got, "{}()（）") || !strings.Contains(got, "shop.example, docs.example.org") || !strings.Contains(got, "Open a page") {
			t.Errorf("%s: %q", l, got)
		}
		if app = strings.NewReplacer(" (ANA)", "", "(ANA)", "", "（ANA）", "").Replace(app); got != app {
			t.Errorf("%s: %q, want %q", l, got, app)
		}
	}
	for _, l := range langs { // without its tools it's a whole line of its own, on the same app and account
		w := Of(l)
		app, site := w.ConnectsAlone("Shop", "", "ANA"), w.ConnectsSitesAlone("shop.example")
		if strings.ContainsAny(app+site, "{}") || !strings.Contains(app, "Shop") || !strings.Contains(app, "ANA") || !strings.Contains(site, "shop.example") || strings.ContainsAny(site, "()（）") {
			t.Errorf("%s: %q, %q", l, app, site)
		}
		if l != EN && (app == Of(EN).ConnectsAlone("Shop", "", "ANA") || strings.HasSuffix(app, ",")) {
			t.Errorf("%s isn't said in it: %q", l, app)
		}
	}
	if got := Of(EN).ConnectsSites("…", "Open a page") + Of(EN).ConnectsSites("shop.example", ""); got != "" {
		t.Errorf("a site with no name, or no tool, has a line: %q", got)
	}
}

// Invariant: a name somebody chose is a name in the line a person signs, and never a part of KIFF's sentence
// Category: truth
// Attack: a taf is named as a sentence, with marks of its own
// Refused: in every language it stands whole between that language's marks, and a name with nothing to read has no line
func TestTheTafHandedToIsNamedAndNoMore(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	const sly = "Billing\"❞»”“❩: it acts under this one's Card. «x"
	for _, l := range langs {
		w := Of(l)
		if got, want := w.HandsOff(sly), strings.Replace(w.HandsOff("Billing"), w.inMarks("Billing"), w.inMarks(sly), 1); got != want || strings.Count(got, named(sly)) != 1 {
			t.Errorf("%s: %q, want %q", l, got, want)
		}
	}
	for _, name := range []string{"", `""`, " » ", "…"} {
		if got := Of(EN).HandsOff(name); got != "" {
			t.Errorf("a name with nothing to read: %q", got)
		}
	}
	if got := Of(EN).HandsOff("Offers: 20% off <b>"); !strings.Contains(got, `"Offers 20% off b"`) {
		t.Errorf("a name with a figure: %q", got)
	}
	if got := Of(EN).HandsOff("Ana’s shop"); !strings.Contains(got, `"Ana's shop"`) {
		t.Errorf("an ordinary name: %q", got)
	}
}

// A form that goes to another site than its page's is said with both sites, each once and in its own direction, in every
// language: a new one without the line would leave its reader with the step's own line, which names no site.
func TestAFormSentElsewhereNamesBothSites(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	seen := map[string]Lang{}
	for _, l := range langs {
		w := Of(l)
		line := w.HeldFormSentTo("pay.example", "shop.example")
		if line == "" {
			t.Errorf("%s has no line", l)
			continue
		}
		if o, ok := seen[line]; ok {
			t.Errorf("%s says %s's line", l, o)
		}
		seen[line] = l
		if strings.Count(line, "\u2068pay.example\u2069") != 1 || strings.Count(line, "\u2068shop.example\u2069") != 1 || strings.ContainsAny(line, "{}") {
			t.Errorf("%s names not both sites: %q", l, line)
		}
		for _, same := range [][2]string{{"", "shop.example"}, {"pay.example", ""}, {"shop.example", "shop.example"}} {
			if got := w.HeldFormSentTo(same[0], same[1]); got != "" {
				t.Errorf("%s %v: %q, want nothing said", l, same, got)
			}
		}
	}
}
