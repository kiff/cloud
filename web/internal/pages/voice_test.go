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

// Voice stays off /tafs/privacy and the tafs Terms while it's offered to test
// accounts only. Turning voice.json true is the page-first step before the
// relay serves any other account.
func TestVoiceIsOffForCustomersAsShipped(t *testing.T) {
	if mustVoice(voiceJSON) {
		t.Error("voice.json says customers: true; keep it false until voice is offered beyond test accounts")
	}
}

func TestVoiceFlagRefusesAnythingElse(t *testing.T) {
	for _, bad := range []string{`{}`, `{"customers": "yes"}`, `true`, ``} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%q was accepted", bad)
				}
			}()
			mustVoice([]byte(bad))
		}()
	}
}

// Every language of /tafs/privacy and the tafs Terms names its own voice
// words, once per place, never the English fallback, and the privacy item and
// its §7 line sit behind the switch.
func TestEveryLanguageHasItsVoiceWords(t *testing.T) {
	check := func(glob, call string, want int) {
		files, err := filepath.Glob(glob)
		if err != nil || len(files) != 49 {
			t.Fatalf("%s: got %d files, want 49", glob, len(files))
		}
		re := regexp.MustCompile(call + `\("([a-z-]+)"\)`)
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			ms := re.FindAllStringSubmatch(string(b), -1)
			if len(ms) != want {
				t.Errorf("%s: %d calls to %s, want %d", f, len(ms), call, want)
			}
			for _, m := range ms {
				if _, ok := voiceText[m[1]]; !ok {
					t.Errorf("%s: no voice words for %q", f, m[1])
				}
				if m[1] != ms[0][1] {
					t.Errorf("%s: mixes languages %q and %q", f, ms[0][1], m[1])
				}
			}
			if call == "voiceWords" && strings.Count(string(b), "if VoiceForCustomers {") != 2 {
				t.Errorf("%s: the voice item and its §7 line should each be behind VoiceForCustomers", f)
			}
		}
	}
	check("*tafs_privacy.templ", "voiceWords", 3)
	check("*tafs_terms.templ", "voiceTermsWords", 1)
	if len(voiceText) != 49 {
		t.Errorf("voice_words.json has %d languages, want 49", len(voiceText))
	}
}

// Each item names the same parties and the same limits as consent A v3:
// tafs cloud's relay, Microsoft Azure, OpenAI's model run by Microsoft, the
// 30 days of service logs.
func TestEveryVoiceItemNamesThePartiesAndTheLogs(t *testing.T) {
	for lang, w := range voiceText {
		for _, want := range []string{"tafs cloud", "Microsoft Azure", "OpenAI", "30"} {
			if !strings.Contains(w.Text, want) {
				t.Errorf("%s: the voice item lacks %q", lang, want)
			}
		}
		if !strings.Contains(w.Sharing, "Microsoft Azure") || !strings.Contains(w.Sharing, "tafs cloud") {
			t.Errorf("%s: the §7 line should name Microsoft Azure and tafs cloud's relay", lang)
		}
	}
	en := voiceText["en"].Text
	for _, want := range []string{
		"goes through tafs cloud's relay to Microsoft Azure in the European Union",
		"it may keep that part for people in Europe to review",
		"tafs keeps no recording",
		"Service logs keep each call's minutes, never what was said, for 30 days.",
	} {
		if !strings.Contains(en, want) {
			t.Errorf("the English item lacks %q", want)
		}
	}
}

func TestVoiceShowsOnlyWhenOffered(t *testing.T) {
	saved := VoiceForCustomers
	defer func() { VoiceForCustomers = saved }()
	page := func(privacy bool) string {
		var b bytes.Buffer
		var err error
		if privacy {
			err = TafsPrivacy().Render(context.Background(), &b)
		} else {
			err = TafsTerms().Render(context.Background(), &b)
		}
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(b.String(), "&#39;", "'")
	}
	w := voiceText["en"]
	label := "<strong>" + w.Label + "</strong>"
	VoiceForCustomers = false
	if p := page(true); strings.Contains(p, label) || strings.Contains(p, w.Sharing) {
		t.Error("/tafs/privacy describes voice while it isn't offered to customers")
	}
	if strings.Contains(page(false), w.Terms) {
		t.Error("the tafs Terms speak of voice calls while voice isn't offered to customers")
	}
	if !strings.Contains(page(false), "Each run of a taf uses credits for the AI it used. Coach, and setting tafs up") {
		t.Error("with voice off, the Terms' credits sentences should read as before")
	}
	VoiceForCustomers = true
	p := page(true)
	if !strings.Contains(p, label+" "+w.Text+"</li>") {
		t.Error("/tafs/privacy doesn't describe voice once it's offered")
	}
	if !strings.Contains(p, "<p>"+w.Sharing+"</p>") {
		t.Error("/tafs/privacy's §7 doesn't name Microsoft Azure for voice once it's offered")
	}
	if !strings.Contains(page(false), "Each run of a taf uses credits for the AI it used. A voice call uses credits for its minutes. Coach, and setting tafs up") {
		t.Error("the Terms' voice sentence should follow the credits sentence once voice is offered")
	}
}

// /subprocessors and the DPA's Annex 3 carry the Microsoft Azure (speech) row
// in every language they're in, right after the Azure AI Foundry row, with the
// deployment in Sweden. These rows don't wait for the switch: the 30 days
// before the first business account uses voice run from the day they're live.
func TestAzureSpeechRowsInEveryLanguage(t *testing.T) {
	sweden := regexp.MustCompile(`Sweden|Schweden|Suecia|Suède|Svezia|Zweden|Szwecji|Suécia`)
	subs, _ := filepath.Glob("*subprocessors.templ")
	if len(subs) != 8 {
		t.Fatalf("got %d /subprocessors files, want 8", len(subs))
	}
	for _, f := range subs {
		b, _ := os.ReadFile(f)
		s := string(b)
		i, j := strings.Index(s, `<tr id="foundry">`), strings.Index(s, `<tr id="azure-speech">`)
		if j < 0 || i < 0 || j < i {
			t.Errorf("%s: no Azure speech row after the Foundry row", f)
			continue
		}
		row := s[j : j+strings.Index(s[j:], "</tr>")]
		if !sweden.MatchString(row) || !strings.Contains(row, "OpenAI") || !strings.Contains(row, "tafs voice") {
			t.Errorf("%s: the Azure speech row should name OpenAI's model, tafs voice's relay and Sweden", f)
		}
	}
	dpas, _ := filepath.Glob("*dpa.templ")
	if len(dpas) != 8 {
		t.Fatalf("got %d DPA files, want 8", len(dpas))
	}
	for _, f := range dpas {
		b, _ := os.ReadFile(f)
		s := string(b)
		i, j := strings.Index(s, "(Azure AI Foundry)</td>"), strings.Index(s, "(Azure AI Speech)</td>")
		if j < 0 || i < 0 || j < i {
			t.Errorf("%s: no Azure AI Speech row after the Foundry row in Annex 3", f)
			continue
		}
		row := s[j : j+strings.Index(s[j:], "</tr>")]
		if !sweden.MatchString(row) {
			t.Errorf("%s: the Annex 3 row should place the deployment in Sweden", f)
		}
	}
	en, _ := os.ReadFile("subprocessors.templ")
	if !strings.Contains(string(en), "<td>European Union: an EU Data Zone deployment in Sweden; Microsoft may process it in any EU Member State</td>") {
		t.Error("the English row's place isn't design §4's, as signed")
	}
}
