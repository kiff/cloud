package pages

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every tafs Terms page calls phoneTermsWords once, in its own language,
// right after the browser's minutes, and every language has its sentence, so
// the switch can't turn on with a language left in English.
func TestEveryLanguageHasItsPhoneLine(t *testing.T) {
	files, err := filepath.Glob("*tafs_terms.templ")
	if err != nil || len(files) != 49 {
		t.Fatalf("got %d tafs Terms files, want 49", len(files))
	}
	re := regexp.MustCompile(`\{ browserTermsWords\("([a-z-]+)"\) \}\{ phoneTermsWords\("([a-z-]+)"\) \}`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(b), "phoneTermsWords("); n != 1 {
			t.Errorf("%s: %d calls to phoneTermsWords, want 1", f, n)
		}
		m := re.FindStringSubmatch(string(b))
		if m == nil {
			t.Errorf("%s: phoneTermsWords should follow browserTermsWords", f)
			continue
		}
		if m[1] != m[2] {
			t.Errorf("%s: browser minutes in %q, phone line in %q", f, m[1], m[2])
		}
		if phoneLinesText[m[2]] == "" {
			t.Errorf("%s: no phone line sentence for %q", f, m[2])
		}
	}
	if len(phoneLinesText) != 49 {
		t.Errorf("phone_lines.json has %d languages, want 49", len(phoneLinesText))
	}
}

// Every language's sentence holds English's figures and no others, in ASCII
// digits: a voice message's longest length (3). The monthly renewal, the
// minutes' rate and the unpaid month's grace come back with the code that
// charges them, and their figures with them.
func TestPhoneLineFiguresMatchEnglish(t *testing.T) {
	digits := regexp.MustCompile(`\d+`)
	figures := func(s string) string {
		f := digits.FindAllString(s, -1)
		return strings.Join(f, " ")
	}
	sorted := func(s string) string {
		f := strings.Fields(s)
		for i := range f {
			for j := i + 1; j < len(f); j++ {
				if f[j] < f[i] {
					f[i], f[j] = f[j], f[i]
				}
			}
		}
		return strings.Join(f, " ")
	}
	want := sorted(figures(phoneLinesText["en"]))
	if want != "3" {
		t.Fatalf("English figures %q, want 3", want)
	}
	for lang, s := range phoneLinesText {
		if got := sorted(figures(s)); got != want {
			t.Errorf("%s: figures %q, want %q", lang, got, want)
		}
	}
}

// The sentence shows only while customers' phone lines are charged.
func TestPhoneLineShowsOnlyWhenCharged(t *testing.T) {
	saved, savedBrowser, savedVoice := PhoneLinesForCustomers, BrowserMinutesForCustomers, VoiceForCustomers
	defer func() {
		PhoneLinesForCustomers, BrowserMinutesForCustomers, VoiceForCustomers = saved, savedBrowser, savedVoice
	}()
	VoiceForCustomers = false
	BrowserMinutesForCustomers = true
	terms := func() string {
		var b bytes.Buffer
		if err := TafsTerms().Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(b.String(), "&#39;", "'")
	}
	browser, phone := browserMinutesText["en"], phoneLinesText["en"]
	PhoneLinesForCustomers = false
	if p := terms(); strings.Contains(p, phone) || !strings.Contains(p, browser+" Coach, and setting tafs up") {
		t.Error("with phone lines not charged, the Terms' credits sentences should read as before")
	}
	PhoneLinesForCustomers = true
	if !strings.Contains(terms(), browser+" "+phone+" Coach, and setting tafs up") {
		t.Error("the phone line sentence should follow the browser minutes sentence once lines are charged")
	}
}

// Phone lines ship off: the sentence goes live with tafs cloud's line
// billing, on the owner's yes to the line in credits, not before.
func TestPhoneLinesAreOffAsShipped(t *testing.T) {
	if PhoneLinesForCustomers {
		t.Fatal("phone_lines.json ships with customers true: it turns true only with the line's billing and the owner's yes")
	}
}
