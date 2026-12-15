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
