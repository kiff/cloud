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

// Each item names the same parties and the same limits as consent A 3.1:
// tafs cloud's relay, Microsoft Azure, OpenAI's model run by Microsoft, the
// short store for misuse checks, the call written in the chat for 30 days,
// and the 30 days of service logs.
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
		"It may store it for a short time to check for misuse, and if its automatic checks flag something, people in Europe may review that part.",
		"tafs keeps no recording, but the whole call is written in the taf's chat as text while you talk",
		"They're part of the chat, like messages you type, and stay there for 30 days.",
		"Service logs keep each call's minutes, never what was said, for 30 days.",
	} {
		if !strings.Contains(en, want) {
			t.Errorf("the English item lacks %q", want)
		}
	}
	for _, gone := range []string{"doesn't keep it", "only what you send to the taf"} {
		if strings.Contains(en, gone) {
			t.Errorf("the English item still says %q, which consent A 3.1 no longer does", gone)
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

// The speech rows say what consent A 3.1 says about Microsoft: it may store
// what's said for a short time to check for misuse, and people in Europe may
// review a part its checks flag. Never that it keeps none of it.
func TestSpeechRowsSayMicrosoftMayStoreForMisuseChecks(t *testing.T) {
	store := map[string]string{
		"":    "Microsoft may store it for a short time to check for misuse, and if its automatic checks flag something, people in Europe may review that part",
		"de_": "Microsoft kann es kurzzeitig speichern, um auf Missbrauch zu prüfen, und wenn seine automatischen Prüfungen etwas markieren, können Menschen in Europa diesen Teil prüfen",
		"es_": "Microsoft puede almacenarlo durante un tiempo breve para detectar usos indebidos y, si sus controles automáticos marcan algo, personas en Europa pueden revisar esa parte",
		"fr_": "Microsoft peut le stocker pendant une courte durée pour détecter les abus et, si ses contrôles automatiques signalent quelque chose, des personnes en Europe peuvent examiner cette partie",
		"it_": "Microsoft può archiviarlo per breve tempo per controllare eventuali abusi e, se i suoi controlli automatici segnalano qualcosa, persone in Europa possono esaminare quella parte",
		"nl_": "Microsoft kan het korte tijd opslaan om op misbruik te controleren, en als zijn automatische controles iets markeren, kunnen mensen in Europa dat deel beoordelen",
		"pl_": "Microsoft może to przez krótki czas przechowywać, aby sprawdzać nadużycia, a jeśli jego automatyczne kontrole coś oznaczą, ludzie w Europie mogą przejrzeć tę część",
		"pt_": "Microsoft pode armazená-lo durante um curto período para verificar utilizações indevidas e, se as suas verificações automáticas assinalarem algo, pessoas na Europa podem rever essa parte",
	}
	keepsNone := regexp.MustCompile(`Microsoft (keeps none of it|behält nichts davon|no guarda nada|n'en garde rien|non ne conserva nulla|bewaart er niets van|nic z tego nie zachowuje|não guarda nada)`)
	rowOf := func(s, start string) string {
		j := strings.Index(s, start)
		if j < 0 {
			return ""
		}
		return s[j : j+strings.Index(s[j:], "</tr>")]
	}
	check := func(name, row, want string) {
		if row == "" {
			t.Errorf("%s: no speech row", name)
			return
		}
		if !strings.Contains(strings.ReplaceAll(row, "&#39;", "'"), want) {
			t.Errorf("%s: the speech row doesn't say Microsoft may store it for misuse checks", name)
		}
		if keepsNone.MatchString(row) {
			t.Errorf("%s: the speech row still says Microsoft keeps none of it", name)
		}
	}
	for prefix, want := range store {
		sub, _ := os.ReadFile(prefix + "subprocessors.templ")
		dpa, _ := os.ReadFile(prefix + "dpa.templ")
		check(prefix+"subprocessors.templ", rowOf(string(sub), `<tr id="azure-speech">`), want)
		check(prefix+"dpa.templ", rowOf(string(dpa), "(Azure AI Speech)</td>"), want)
	}
	// The check catches the row as it was before 3.1.
	if !keepsNone.MatchString("Microsoft keeps none of it, except a part its automatic checks flag as possible misuse") {
		t.Error("the old words would pass")
	}
}
