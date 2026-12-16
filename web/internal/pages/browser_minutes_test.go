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

// Every tafs Terms page calls browserTermsWords once, in its own language,
// right after voice's sentence, and every language has its sentence, so the
// switch can't turn on with a language left in English.
func TestEveryLanguageHasItsBrowserMinutes(t *testing.T) {
	files, err := filepath.Glob("*tafs_terms.templ")
	if err != nil || len(files) != 49 {
		t.Fatalf("got %d tafs Terms files, want 49", len(files))
	}
	re := regexp.MustCompile(`\{ voiceTermsWords\("([a-z-]+)"\) \}\{ browserTermsWords\("([a-z-]+)"\) \}`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(b), "browserTermsWords("); n != 1 {
			t.Errorf("%s: %d calls to browserTermsWords, want 1", f, n)
		}
		m := re.FindStringSubmatch(string(b))
		if m == nil {
			t.Errorf("%s: browserTermsWords should follow voiceTermsWords", f)
			continue
		}
		if m[1] != m[2] {
			t.Errorf("%s: voice in %q, browser minutes in %q", f, m[1], m[2])
		}
		if browserMinutesText[m[2]] == "" {
			t.Errorf("%s: no browser minutes sentence for %q", f, m[2])
		}
	}
	if len(browserMinutesText) != 49 {
		t.Errorf("browser_minutes.json has %d languages, want 49", len(browserMinutesText))
	}
}

// The sentence shows only while customers' browser minutes are charged.
func TestBrowserMinutesShowOnlyWhenCharged(t *testing.T) {
	saved, savedVoice := BrowserMinutesForCustomers, VoiceForCustomers
	defer func() { BrowserMinutesForCustomers, VoiceForCustomers = saved, savedVoice }()
	VoiceForCustomers = false
	terms := func() string {
		var b bytes.Buffer
		if err := TafsTerms().Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(b.String(), "&#39;", "'")
	}
	en := browserMinutesText["en"]
	BrowserMinutesForCustomers = false
	if p := terms(); strings.Contains(p, en) || !strings.Contains(p, "Each run of a taf uses credits for the AI it used. Coach, and setting tafs up") {
		t.Error("with the browser's minutes not charged, the Terms' credits sentences should read as before")
	}
	BrowserMinutesForCustomers = true
	if !strings.Contains(terms(), "Each run of a taf uses credits for the AI it used. "+en+" Coach, and setting tafs up") {
		t.Error("the browser minutes sentence should follow the credits sentence once they're charged")
	}
}

// The Terms say what a hosted-browser minute costs before the hosted browser is offered to customers (page first).
func TestBrowserMinutesAreOnForCustomersAsShipped(t *testing.T) {
	if !BrowserMinutesForCustomers {
		t.Fatal("browser_minutes.json ships with customers false: the Terms must say what a browser minute costs before PLANQUE_BROWSER_HOLDS is on for customers")
	}
}

// Every tafs Terms page says, right after its Coach sentence and in its own
// language, that Coach's and setup's browser minutes aren't within Coach's
// fair use (the owner's yes, 15 Dec: browser time counts on every run).
func TestEveryLanguageHasItsBrowserCoachLine(t *testing.T) {
	files, err := filepath.Glob("*tafs_terms.templ")
	if err != nil || len(files) != 49 {
		t.Fatalf("got %d tafs Terms files, want 49", len(files))
	}
	re := regexp.MustCompile(`\{ phoneTermsWords\("([a-z-]+)"\) \}[^{]*?(?:[.।۔։។།。]|ของ Coach)\{ browserCoachWords\("([a-z-]+)"\) \}`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(b), "browserCoachWords("); n != 1 {
			t.Errorf("%s: %d calls to browserCoachWords, want 1", f, n)
		}
		m := re.FindStringSubmatch(string(b))
		if m == nil {
			t.Errorf("%s: browserCoachWords should close the Coach sentence after phoneTermsWords", f)
			continue
		}
		if m[1] != m[2] {
			t.Errorf("%s: phone in %q, the Coach line in %q", f, m[1], m[2])
		}
	}
	for lang := range browserMinutesText {
		if browserCoachText[lang] == "" {
			t.Errorf("no Coach line for %q", lang)
		}
	}
	if len(browserCoachText) != 49 {
		t.Errorf("browser_minutes.json has %d Coach lines, want 49", len(browserCoachText))
	}
}

// The Coach line shows only while customers' browser minutes are charged, and
// right after the Coach sentence.
func TestBrowserCoachLineShowsOnlyWhenCharged(t *testing.T) {
	saved := BrowserMinutesForCustomers
	defer func() { BrowserMinutesForCustomers = saved }()
	terms := func() string {
		var b bytes.Buffer
		if err := TafsTerms().Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(b.String(), "&#39;", "'")
	}
	coach := browserCoachText["en"]
	BrowserMinutesForCustomers = false
	if p := terms(); strings.Contains(p, coach) || !strings.Contains(p, "within Coach's fair use. These are the prices") {
		t.Error("with the browser's minutes not charged, the Coach sentence should read as before")
	}
	BrowserMinutesForCustomers = true
	if !strings.Contains(terms(), "within Coach's fair use. "+coach+" These are the prices") {
		t.Error("the Coach line should follow the Coach sentence once the browser's minutes are charged")
	}
}

// Each language says the same figures as English (1 credit a minute, at most
// 10 minutes for a session not closed properly), and none still says part of a
// minute counts as a whole one: the charge is rounded once per run.
func TestBrowserMinutesFiguresAndPerRun(t *testing.T) {
	digits := regexp.MustCompile(`[0-9]+`)
	figures := func(s string) string { return strings.Join(digits.FindAllString(s, -1), " ") }
	want := figures(browserMinutesText["en"])
	if want != "1 10" {
		t.Fatalf("English figures %q, want \"1 10\"", want)
	}
	for lang, s := range browserMinutesText {
		if got := figures(s); got != want {
			t.Errorf("%s: figures %q, want %q", lang, got, want)
		}
		if c := figures(browserCoachText[lang]); c != "" {
			t.Errorf("%s: the Coach line has figures %q, want none", lang, c)
		}
	}
	en := browserMinutesText["en"]
	for _, w := range []string{"counted by the second", "rounded up once, at the end of the run", "fails on our side uses no credits for its browser time", "A session outside a run, such as a sign-in, is rounded up on its own."} {
		if !strings.Contains(en, w) {
			t.Errorf("English should say %q", w)
		}
	}
	if strings.Contains(en, "whole minute") {
		t.Error("English still rounds each part of a minute up")
	}
}

// /tafs/pricing says in each of its languages what the Terms say: a credit
// also pays for a run's browser minutes, at 1 a minute, and Coach's and
// trials' browser minutes still count (the owner's yes, 15 Dec).
func TestPricingSaysBrowserMinutesCount(t *testing.T) {
	if len(tafsPricingByLang) != 8 {
		t.Fatalf("got %d pricing languages, want 8", len(tafsPricingByLang))
	}
	for lang, w := range tafsPricingByLang {
		if strings.Count(w.AUseF, "{jobs}") != 1 || !strings.Contains(w.AUseF, "(1 ") || !strings.Contains(w.AUseF, "KIFF") {
			t.Errorf("%s: the credits answer should name the browser KIFF runs, at 1 credit a minute, and keep {jobs} once: %q", lang, w.AUseF)
		}
	}
	en := tafsPricingByLang["en"].AUseF
	for _, s := range []string{"browser KIFF runs for it", "their browser minutes still count", "A run that fails on our side is free."} {
		if !strings.Contains(en, s) {
			t.Errorf("English should say %q", s)
		}
	}
}
