package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A line that answers live runs on Amazon Web Services' own AI in us-east-1,
// so no page puts phone lines on Microsoft's speech row.
func TestNoPhoneLineOnMicrosoftsRow(t *testing.T) {
	pages, err := filepath.Glob("*.templ")
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range pages {
		b, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "phoneAzure") {
			t.Errorf("%s still draws phone words on Microsoft's row", page)
		}
	}
}

// With phone lines on and live answering off, AWS's row, the DPA's phone row
// and the privacy page say voicemail alone. With live answering on, each adds
// its live part, in every language, and the region sentence names the AI
// services and the 7 days.
func TestLiveWordsFollowTheSwitch(t *testing.T) {
	saved, live := PhoneLinesForCustomers, PhoneLiveCalls
	defer func() { PhoneLinesForCustomers, PhoneLiveCalls = saved, live }()
	ai := []string{"Amazon Lex", "Amazon Q in Connect", "Amazon Bedrock"}

	PhoneLinesForCustomers, PhoneLiveCalls = true, false
	for _, lang := range phoneAWSLangs {
		for _, w := range ai {
			if strings.Contains(phoneAWSWords(lang).Purpose, w) || strings.Contains(awsUSWords(lang), w) {
				t.Errorf("%s: AWS's row names %s while live answering is off", lang, w)
			}
		}
		if phoneDPAWords(lang) != phoneDPAText[lang] {
			t.Errorf("%s: the DPA's phone row has live words while live answering is off", lang)
		}
	}
	for lang, p := range phonePrivacyText {
		got := phonePrivacyWords(lang)
		if got.Text != p.Text || got.Sharing != p.Sharing || got.Kept != p.Kept {
			t.Errorf("%s: the privacy page has live words while live answering is off", lang)
		}
	}

	PhoneLinesForCustomers, PhoneLiveCalls = true, true
	for _, lang := range phoneAWSLangs {
		it, us := phoneAWSWords(lang), awsUSWords(lang)
		for _, w := range ai {
			if !strings.Contains(it.Purpose, w) || !strings.Contains(us, w) {
				t.Errorf("%s: AWS's row should name %s while live answering is on", lang, w)
			}
		}
		for _, w := range []string{"us-east-1", "7", "CloudFront", "Amazon Connect", "Amazon Transcribe"} {
			if !strings.Contains(us, w) {
				t.Errorf("%s: the region sentence should say %q while live answering is on: %q", lang, w, us)
			}
		}
		if !strings.Contains(it.Data, "7") {
			t.Errorf("%s: AWS's data should say the 7 days: %q", lang, it.Data)
		}
		d := phoneDPAWords(lang)
		if !strings.HasSuffix(d.Where, phoneDPAText[lang].Live.Where) || !strings.Contains(phoneDPAText[lang].Live.Where, "us-east-1") {
			t.Errorf("%s: the DPA's where should end with the live call in us-east-1: %q", lang, d.Where)
		}
		if !strings.Contains(phoneDPAText[lang].Live.Kept, "7") {
			t.Errorf("%s: the DPA's kept should say the 7 days: %q", lang, d.Kept)
		}
	}
	for lang, p := range phonePrivacyText {
		got := phonePrivacyWords(lang)
		if got.Text != p.Text+p.Live.Text || got.Sharing != p.Sharing+p.Live.Sharing || got.Kept != p.Kept+p.Live.Kept {
			t.Errorf("%s: the privacy page should add each live part while live answering is on", lang)
		}
		for _, w := range ai {
			if !strings.Contains(p.Live.Sharing, w) {
				t.Errorf("%s: the live sharing sentence should name %s", lang, w)
			}
		}
		if !strings.Contains(p.Live.Text, "Amazon Web Services") || !strings.Contains(p.Live.Kept, "Amazon Web Services") || !strings.Contains(p.Live.Kept, "7") {
			t.Errorf("%s: the live sentences should name Amazon Web Services and its 7 days", lang)
		}
		for _, w := range []string{"Microsoft", "Chime", "Nova", "train", "improve"} {
			if strings.Contains(p.Live.Text+p.Live.Sharing+p.Live.Kept, w) {
				t.Errorf("%s: the live sentences say %q", lang, w)
			}
		}
	}
}
