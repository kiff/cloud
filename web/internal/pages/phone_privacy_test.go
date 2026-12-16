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

// Every tafs Privacy page shows the phone line's item, its sharing paragraph
// and its retention item once each, in its own language, and every language
// has all four words, so the switch can't turn on with a page left in English
// or saying less than the line keeps.
func TestEveryPrivacyPageHasThePhoneLine(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil || len(files) != 49 {
		t.Fatalf("got %d tafs Privacy files, want 49", len(files))
	}
	voice := regexp.MustCompile(`voiceWords\("([a-z-]+)"\)\.Sharing`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		m := voice.FindStringSubmatch(s)
		if m == nil {
			t.Fatalf("%s: no voice sharing paragraph to find its language by", f)
		}
		lang := m[1]
		for _, want := range []string{
			`<li><strong>{ phonePrivacyWords("` + lang + `").Label }</strong> { phonePrivacyWords("` + lang + `").Text }</li>`,
			`<p>{ phonePrivacyWords("` + lang + `").Sharing }</p>`,
			`<li>{ phonePrivacyWords("` + lang + `").Kept }</li>`,
		} {
			if n := strings.Count(s, want); n != 1 {
				t.Errorf("%s: %d of %s, want 1", f, n, want)
			}
		}
		if n := strings.Count(s, "phonePrivacyWords("); n != 4 {
			t.Errorf("%s: %d calls to phonePrivacyWords, want 4", f, n)
		}
		if n := strings.Count(s, "if PhoneLinesForCustomers {"); n != 3 {
			t.Errorf("%s: %d blocks behind PhoneLinesForCustomers, want 3", f, n)
		}
		if _, ok := phonePrivacyText[lang]; !ok {
			t.Errorf("%s: no phone line words for %q", f, lang)
		}
	}
	if len(phonePrivacyText) != 49 {
		t.Errorf("phone_privacy.json has %d languages, want 49", len(phonePrivacyText))
	}
}

// Every language holds English's figures and no others, in ASCII digits: the
// caller's last 4 digits, the 30 days (said where the number is kept and in
// how long) and Connect's 24 months. The three minutes and the one day are
// words, as English says them.
func TestPhonePrivacyFiguresMatchEnglish(t *testing.T) {
	digits := regexp.MustCompile(`\d+`)
	figures := func(it phonePrivacyItem) string {
		return strings.Join(digits.FindAllString(it.Label+" "+it.Text+" "+it.Sharing+" "+it.Kept, -1), " ")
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
	want := sorted(figures(phonePrivacyText["en"]))
	if want != "24 30 30 4 4" {
		t.Fatalf("English figures %q, want 24 30 30 4 4", want)
	}
	for lang, it := range phonePrivacyText {
		if got := sorted(figures(it)); got != want {
			t.Errorf("%s: figures %q, want %q", lang, got, want)
		}
	}
}

// The page says nothing of phone lines while they aren't charged to
// customers, and all three parts once they are.
func TestPhonePrivacyShowsOnlyWithTheSwitch(t *testing.T) {
	saved := PhoneLinesForCustomers
	defer func() { PhoneLinesForCustomers = saved }()
	page := func() string {
		var b bytes.Buffer
		if err := TafsPrivacy().Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(b.String(), "&#39;", "'")
	}
	en := phonePrivacyText["en"]
	PhoneLinesForCustomers = false
	if p := page(); strings.Contains(p, en.Text) || strings.Contains(p, en.Sharing) || strings.Contains(p, en.Kept) {
		t.Error("with phone lines off, /tafs/privacy should say nothing of them")
	}
	PhoneLinesForCustomers = true
	p := page()
	for _, w := range []string{en.Label, en.Text, en.Sharing, en.Kept} {
		if !strings.Contains(p, w) {
			t.Errorf("with phone lines on, /tafs/privacy should say %q", w[:40])
		}
	}
}

// Nothing on the page claims what the AI services opt-out and Microsoft's
// handling of the audio haven't been read to show yet.
func TestPhonePrivacyClaimsNoTraining(t *testing.T) {
	en := phonePrivacyText["en"]
	all := strings.ToLower(en.Text + " " + en.Sharing + " " + en.Kept)
	for _, w := range []string{"train", "improve"} {
		if strings.Contains(all, w) {
			t.Errorf("the English says %q: it waits on the opt-out's read-back", w)
		}
	}
}

// Every language names the call's path as it is built: a voicemail, taken by
// Amazon Connect and written down by Amazon Transcribe. No live call is
// answered, so no live voice service is named (Microsoft, Amazon Chime SDK
// Voice Connector, Nova Sonic), and Amazon Web Services is one of the two
// processors of a customer's calls.
func TestPhonePrivacyNamesTheVoicePath(t *testing.T) {
	for lang, p := range phonePrivacyText {
		for _, w := range []string{"Amazon Connect", "Amazon Transcribe"} {
			if !strings.Contains(p.Sharing, w) {
				t.Errorf("%s: the sharing paragraph should name %q", lang, w)
			}
		}
		for _, w := range []string{"Microsoft", "Chime", "Nova"} {
			if strings.Contains(p.Sharing+p.Text+p.Kept, w) {
				t.Errorf("%s: %q isn't on a voicemail's path", lang, w)
			}
		}
		// Twice: Amazon Web Services records the message, and it is one of the processors of a customer's calls.
		if strings.Count(p.Text, "Amazon Web Services") < 3 {
			t.Errorf("%s: what we collect should name Amazon Web Services for the number, the recording and as a processor", lang)
		}
	}
}

// The day's counters per caller are said: a keyed hash of the number, kept two days (chutchut's gate).
func TestPhonePrivacySaysTheCallerCounters(t *testing.T) {
	const want = "counts each caller's calls per day under a keyed hash of their number, never the number itself, and keeps that count for two days"
	if !strings.Contains(phonePrivacyText["en"].Kept, want) {
		t.Errorf("the English kept line should say %q", want)
	}
	for lang, p := range phonePrivacyText {
		if !strings.Contains(p.Kept, "KIFF") || len(p.Kept) <= len(phonePrivacyText[lang].Label) {
			t.Errorf("%s: no kept line", lang)
		}
	}
}
