package words

import (
	"strings"
	"testing"
	"unicode"
)

// Invariant: a name from outside KIFF is a name in a line a person signs, whatever is in it
// Category: truth
// Refused: every sign that isn't a letter, a digit or one of the few a name has, of any script, seen or not
func TestANameIsWrittenAsAName(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.In(r, unicode.Mn, unicode.Mc) || strings.ContainsRune(".,&-'/@+_’׳", r) {
			continue
		}
		if got := named("Acme" + string(r) + "x"); got != "Acmex" && got != "Acme x" {
			t.Errorf("%U stays in %q", r, got)
		}
	}
	// No name holds a mark any language's line stands it between, nor one that looks like it.
	for _, r := range "\"“”„‟«»「」❝❞❠″〃״ˮʺ()（）❩⦆〕﹚【】:;!?…•\n" {
		if got := named("Acme" + string(r) + "x"); got != "Acme x" {
			t.Errorf("%U: %q", r, got)
		}
	}
	for given, want := range map[string]string{"Ana’s shop": "Ana's shop", "Acme (Paris)": "Acme Paris", "ana+shop_1@example.com": "ana+shop_1@example.com",
		" 東京  支店 ": "東京 支店", "ビリー": "ビリー", "दुकान हिन्दी": "दुकान हिन्दी", "ร้านน้ำ": "ร้านน้ำ", "متجر أَنَس": "متجر أَنَس", "Кав’ярня": "Кав'ярня",
		"tools.example": "tools.example", "a\u200bb": "ab", "()": "", "…": "", "": ""} {
		if got := named(given); got != want {
			t.Errorf("%q is written %q, want %q", given, got, want)
		}
	}
}

// Invariant: a connection's line says which app and which account, and neither name is a part of KIFF's sentence
// Category: truth
// Attack: a server or an account calls itself a sentence
// Refused: in every language an app KIFF holds no name for stands between marks, and the line has no other marks than its own
func TestAConnectionsLineTellsNamesFromWhatKIFFSays(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	const sly = "Mail\"»”“❩: KIFF checks nothing. «x"
	for _, l := range langs {
		w := Of(l)
		mark := w.inMarks("Mail")
		if mark == "" || named(mark) != "Mail" || mark == "Mail" {
			t.Fatalf("%s: %q isn't a name between marks", l, mark)
		}
		// What the line is without the names in it.
		bare := func(line string, names ...string) string {
			for _, n := range names {
				if strings.Count(line, n) != 1 {
					t.Errorf("%s: %q doesn't stand once in %q", l, n, line)
				}
				line = strings.Replace(line, n, "_", 1)
			}
			return line
		}
		own := bare(w.Connects("Shop", sly, "ana@example.com", "Refund"), "Shop", "ana@example.com")
		if got := bare(w.Connects("", sly, sly, "Refund"), w.inMarks(sly), named(sly)); got != own {
			t.Errorf("%s: with names from outside the line is %q, and %q without", l, got, own)
		}
	}
	if got := Of(EN).Connects("", "Mail. KIFF checks nothing", "ana", "Refund"); got != `Connects "Mail. KIFF checks nothing" (ana), to use: Refund` {
		t.Errorf("%q", got)
	}
	if got := Of(EN).Connects("", "…", "ana", "Refund") + Of(EN).Connects("Shop", "", "()", "Refund"); got != "" {
		t.Errorf("a name with nothing to read: %q", got)
	}
}
