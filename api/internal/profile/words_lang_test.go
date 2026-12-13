package profile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// validProfiles is every valid vector in testdata, by file name.
func validProfiles(t *testing.T) map[string]Profile {
	t.Helper()
	files, _ := filepath.Glob("testdata/valid/*.json")
	out := map[string]Profile{}
	for _, f := range files {
		if strings.HasSuffix(f, ".expected.json") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		p, err := Parse(raw)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out[filepath.Base(f)] = p
	}
	return out
}

func languages() []string {
	ls := make([]string, 0, len(phrases))
	for l := range phrases {
		ls = append(ls, l)
	}
	sort.Strings(ls)
	return ls
}

// English is named by no language or by "en", and either way its words are
// byte for byte the words before languages: no lang field, the same digest.
func TestEnglishWordsAreTheSameNamedOrNot(t *testing.T) {
	for name, p := range validProfiles(t) {
		for _, v := range WordsVersions {
			none, ok1 := RenderVersion(p, v, "")
			en, ok2 := RenderVersion(p, v, "en")
			if !ok1 || !ok2 || !reflect.DeepEqual(none, en) || none.Lang != "" || !reflect.DeepEqual(none, render(p, v)) {
				t.Fatalf("%s %s: English differs by how it's named: %+v %+v", name, v, none, en)
			}
			b, _ := json.Marshal(none)
			if strings.Contains(string(b), `"lang"`) {
				t.Fatalf("%s %s: English words carry a lang field: %s", name, v, b)
			}
		}
	}
}

// A language KIFF has no words in is refused, never rendered in English.
func TestAnUnknownLanguageIsRefused(t *testing.T) {
	p := validProfiles(t)["gmail-drafts.json"]
	for _, lang := range []string{"xx", "EN", "fr-FR", "english", " fr"} {
		if w, ok := RenderVersion(p, WordsVersion, lang); ok {
			t.Errorf("%q rendered: %+v", lang, w)
		}
		if _, ok := WordsLang(lang); ok {
			t.Errorf("WordsLang(%q) is known", lang)
		}
	}
}

// Another language's words name it inside themselves, so their digest is
// never an English digest, and each language's digest is its own.
func TestTheLanguageIsInsideTheWords(t *testing.T) {
	p := validProfiles(t)["stripe-refunds.json"]
	seen := map[string]string{}
	for _, lang := range languages() {
		w, ok := RenderVersion(p, WordsVersion2, lang)
		if !ok {
			t.Fatalf("%s: not rendered", lang)
		}
		want := lang
		if lang == English {
			want = ""
		}
		if w.Lang != want {
			t.Fatalf("%s: words name %q", lang, w.Lang)
		}
		d, err := WordsDigest(w)
		if err != nil {
			t.Fatal(err)
		}
		if other, dup := seen[d]; dup {
			t.Fatalf("%s and %s have one digest", lang, other)
		}
		seen[d] = lang
	}
}

// A translation keeps every distinction the English makes: for every
// profile, version and language, the lines are the same in number, operation
// and kind, and two lines that differ in English differ in the language too.
// Otherwise a signed line could say less than what it allows.
func TestEveryLanguageKeepsEnglishsDistinctions(t *testing.T) {
	for name, p := range validProfiles(t) {
		for _, v := range WordsVersions {
			en := render(p, v)
			for _, lang := range languages() {
				w, _ := RenderVersion(p, v, lang)
				if len(w.Lines) != len(en.Lines) {
					t.Fatalf("%s %s %s: %d lines, English has %d", name, v, lang, len(w.Lines), len(en.Lines))
				}
				for i := range en.Lines {
					if w.Lines[i].Op != en.Lines[i].Op || w.Lines[i].Kind != en.Lines[i].Kind {
						t.Fatalf("%s %s %s: line %d is %s/%s, English's %s/%s", name, v, lang, i, w.Lines[i].Op, w.Lines[i].Kind, en.Lines[i].Op, en.Lines[i].Kind)
					}
					for j := i + 1; j < len(en.Lines); j++ {
						if en.Lines[i].Text != en.Lines[j].Text && w.Lines[i].Text == w.Lines[j].Text {
							t.Errorf("%s %s %s: lines %d and %d say the same, %q, where English says\n  %q\n  %q", name, v, lang, i, j, w.Lines[i].Text, en.Lines[i].Text, en.Lines[j].Text)
						}
					}
				}
			}
		}
	}
}

// French and German words for two profiles, pinned: a change to their text
// is a change to words an owner signs. testdata/valid/lang/<lang>/<name>.
func TestLanguageGoldens(t *testing.T) {
	for _, c := range []struct{ lang, name string }{
		{"fr", "stripe-refunds"}, {"de", "stripe-refunds"},
		{"fr", "browser-checkout"}, {"de", "browser-checkout"},
		{"ar", "browser-checkout"},
	} {
		raw, err := os.ReadFile("testdata/valid/" + c.name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		p, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range WordsVersions {
			w, ok := RenderVersion(p, v, c.lang)
			if !ok {
				t.Fatalf("%s %s: not rendered", c.lang, c.name)
			}
			got := expected{Words: w}
			if got.ProfileSHA256, err = Digest(raw); err != nil {
				t.Fatal(err)
			}
			if got.WordsSHA256, err = WordsDigest(w); err != nil {
				t.Fatal(err)
			}
			out, _ := json.MarshalIndent(got, "", "  ")
			out = append(out, '\n')
			dir := filepath.Join("testdata/valid/lang", c.lang)
			if v == WordsVersion2 {
				dir = filepath.Join(dir, "v2")
			}
			golden := filepath.Join(dir, c.name+".expected.json")
			if *update {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(golden, out, 0o644); err != nil {
					t.Fatal(err)
				}
				continue
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%s: %v (run with -update to write it)", golden, err)
			}
			if string(want) != string(out) {
				t.Fatalf("%s changed:\n%s", golden, out)
			}
		}
	}
}

// TestTheBrowsersOwnWordsAreTheOwners: the browser's tools are KIFF's own,
// so their titles and its "page" are in the owner's language, never the
// profile's English; in a language written right to left every profile
// value sits between U+2068 and U+2069, so a Latin one can't turn the line
// left to right; and English carries no such marks.
func TestTheBrowsersOwnWordsAreTheOwners(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/browser-checkout.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range languages() {
		w, ok := RenderVersion(p, WordsVersion2, lang)
		if !ok {
			t.Fatalf("%s: not rendered", lang)
		}
		for _, l := range w.Lines {
			if lang != "" && lang != English && (strings.Contains(l.Text, "Open a page") || strings.Contains(l.Text, "Pay a checkout") || (phrases[lang].NounPage != "page" && strings.Contains(l.Text, "(page)"))) {
				t.Errorf("%s: the browser's English: %q", lang, l.Text)
			}
			marked := strings.ContainsAny(l.Text, "\u2068\u2069")
			if rightToLeft(lang) && l.Op != "" && !strings.HasPrefix(l.Text, "\u2068") {
				t.Errorf("%s: a tool's line doesn't start isolated: %q", lang, l.Text)
			}
			if !rightToLeft(lang) && marked {
				t.Errorf("%s: isolation marks in a left-to-right language: %q", lang, l.Text)
			}
		}
	}
}

// browserTools are the browser's twelve tools, as planque's browser.go lists them, each with a title of KIFF's own.
var browserTools = []string{"browse_open", "browse_read", "browse_checkout", "browse_act", "browse_pay", "browse_hand", "browse_hand_result", "browse_find", "browse_view", "browse_look", "browse_product", "browse_product_data"}

// sameTitle are browser tools titled as another on purpose: browse_product_data reads the same product facts as
// browse_product, without a browser, so the person approves the same thing.
var sameTitle = map[string]string{"browse_product_data": "browse_product"}

// TestEveryBrowserToolReadsItsOwnTitle: a browser profile with all twelve tools, each titled with a planted word, reads
// each tool's own title in every language: none is empty, none is another tool's (but sameTitle's pair, which is
// exactly its twin's), and none is the profile's planted one.
func TestEveryBrowserToolReadsItsOwnTitle(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/browser-checkout.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	open := p.Operations[0] // browse_open, a read
	p.Operations = nil
	for _, tool := range browserTools {
		o := open
		o.Tool, o.Title = tool, "Planted title"
		p.Operations = append(p.Operations, o)
	}
	for _, lang := range languages() {
		w, ok := RenderVersion(p, WordsVersion2, lang)
		if !ok {
			t.Fatalf("%s: not rendered", lang)
		}
		ph, seen := phrases[lang], map[string]string{}
		for _, tool := range browserTools {
			title := ph.browserTitle(tool)
			if title == "" {
				t.Errorf("%s: %s has no title", lang, tool)
				continue
			}
			if twin, ok := sameTitle[tool]; ok {
				if title != ph.browserTitle(twin) {
					t.Errorf("%s: %s is titled %q, not as %s", lang, tool, title, twin)
				}
			} else if other, dup := seen[title]; dup {
				t.Errorf("%s: %s and %s are both titled %q", lang, other, tool, title)
			}
			seen[title] = tool
			found := false
			for _, l := range w.Lines {
				if l.Op != tool {
					continue
				}
				found = true
				if !strings.Contains(l.Text, isolated(lang, title)) || strings.Contains(l.Text, "Planted title") {
					t.Errorf("%s: %s reads %q, want its title %q", lang, tool, l.Text, title)
				}
			}
			if !found {
				t.Errorf("%s: no line for %s", lang, tool)
			}
		}
	}
}

// TestRightToLeftComesFromTheLanguagesOwnWords: a language's direction is its phrase set's, by Unicode bidi class:
// the four right-to-left sets read right to left, every other set left to right, and a language with no set is
// left to right (its words are English's).
func TestRightToLeftComesFromTheLanguagesOwnWords(t *testing.T) {
	want := map[string]bool{"ar": true, "he": true, "ur": true, "dv": true}
	for _, lang := range languages() {
		if rightToLeft(lang) != want[lang] {
			t.Errorf("%s: right to left %v, want %v", lang, rightToLeft(lang), want[lang])
		}
	}
	if rightToLeft("xx") {
		t.Error("a language with no phrase set is left to right")
	}
}

// TestABrowserToolNamedByItsGrantReadsItsOwnTitle: planque names a grant's tool in KIFF with a key after it
// (browse_open_4vxj, and a number when the name was taken), and the Card's words name that tool. Each such name
// still reads the browser tool's own title in every language; a name that only starts like one, or another
// vendor's, keeps the profile's title.
func TestABrowserToolNamedByItsGrantReadsItsOwnTitle(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/browser-checkout.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{ // the grant's name → the browser tool it stands for, "" for none
		"browse_open_4vxj": "browse_open", "browse_read_a1b2": "browse_read", "browse_open_4vxj2": "browse_open",
		"browse_open_4vxj_4vxj3": "browse_open", "browse_hand_k9zz": "browse_hand", "browse_hand_result_k9zz": "browse_hand_result",
		"browse_openx": "", "browse_open_pag": "", "browse_open_": "", "browse_open_4VXJ": "", "browse_hand_results_k9zz": "", "browse_find_q1w2": "browse_find", "browse_look_q1w2": "browse_look",
	}
	open := p.Operations[0]
	p.Operations = nil
	for name := range cases {
		o := open
		o.Tool, o.Title = name, "Planted title"
		p.Operations = append(p.Operations, o)
	}
	for _, lang := range languages() {
		w, ok := RenderVersion(p, WordsVersion2, lang)
		if !ok {
			t.Fatalf("%s: not rendered", lang)
		}
		ph := phrases[lang]
		for _, l := range w.Lines {
			stands, ok := cases[l.Op]
			if !ok {
				continue
			}
			if stands == "" {
				if !strings.Contains(l.Text, "Planted title") {
					t.Errorf("%s: %s isn't a browser tool, yet reads %q", lang, l.Op, l.Text)
				}
				continue
			}
			if want := isolated(lang, ph.browserTitle(stands)); !strings.Contains(l.Text, want) || strings.Contains(l.Text, "Planted title") {
				t.Errorf("%s: %s reads %q, want %s's title %q", lang, l.Op, l.Text, stands, want)
			}
		}
	}
}
