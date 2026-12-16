package pages

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Voice is offered beyond test accounts, so /tafs/privacy carries its item and
// the tafs Terms its sentence. The pages go live before the relay serves any
// account that isn't a test account; turning this back to false comes after
// the relay stops serving them.
func TestVoiceIsOnForCustomersAsShipped(t *testing.T) {
	if !mustVoice(voiceJSON) {
		t.Error("voice.json says customers: false; voice is offered beyond test accounts, so its page words must show")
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
	saved, savedBrowser := VoiceForCustomers, BrowserMinutesForCustomers
	defer func() { VoiceForCustomers, BrowserMinutesForCustomers = saved, savedBrowser }()
	// The browser-minute sentence follows voice's; held off here so the credits sentences read as this test pins them.
	BrowserMinutesForCustomers = false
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
	if !strings.Contains(page(false), "Each run of a taf uses credits for the AI it used. A voice call uses the minutes your plan includes, then credits for each further minute. Coach, and setting tafs up") {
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

// Each language's quote is pinned by the SHA-256 of its words: consent A
// 3.1's body as the apps ask for it (tafs's voice-consent.ts), and for dv,
// dz, si, ta and tg their own translation of it. A changed word in any quote
// fails here until this list changes with it, in the same review.
func TestEveryVoiceQuoteIsPinned(t *testing.T) {
	pinned := map[string]string{
		"ar":    "14b5799c6f953ea24fbce122b80e908698e53d0dd9aaa96691a73227b7dcb823",
		"az":    "df671c7f42796bb4e2cdf5a2ee7f5a9534d0a8878b7acce9af32780f7cb666dc",
		"bg":    "fe947c5112fd74e101c294133d4d9a08c4be5deb5096d9d00c09b0b3e12370fe",
		"bn":    "2f2a15ce903fbb6a1e9b79bb41427e8cea771a7c3416659e6f0f930ff7f3cf8b",
		"ca":    "a9f7383ee4fd1cb9236f7073337adc6505a263fbbb4ec7b08212c47792d9884d",
		"cs":    "51baa12937c44a074590c5b8b823249b6b3428c3a19444487d1dfb1af8ea0eaf",
		"de":    "1a69ceb7b0b864f2836564f94e82d653a81fe3f031152ce79dc8ad6db17e96e6",
		"dv":    "22d1800ffb315a58f67f1d81447dd96475cc6aa5084bfad3940abf20733d2243",
		"dz":    "1313372062a42f6649732fb26d7ff9eb6ac9739f71bc787658b41a77b602ec94",
		"el":    "70d160bb3a91a9a80b8a712e24a37f0939c789005453438cce555b93e851c94e",
		"en":    "2ca03f6b3e8a80138171781dc180a41abaccfd05096dea1c27a262254ea3ae1d",
		"es":    "77f0acd57577f2fb1b49e88014c3a0bdf13b59f8c452d56ea03c18f9255dc014",
		"et":    "2fc06fc171e765b7bdb8f54683960d1df4a37ae66f3ff9ba6435add756caed07",
		"fr":    "5638220e25f34528e1ca96e51504c224dd3dd8add48249d45125e85465496ebf",
		"he":    "a07f2f0389d8828f5b526eef19db7a2d848788a90ab99f61163bbc68320c5421",
		"hi":    "d3a8e2173a24ee4fe26c9d6e6fdaab95ea46232f78c2aeb4a36f140bb81e9e5c",
		"hr":    "a94c025579c2f4047876cb8c80f7b9c1e051fe42b2a3e9e3866940fe6bb1c955",
		"hu":    "7b36d55ab1d9278a24d56a881d16f71a5cfbf0ee87a58a481312cfa571145696",
		"hy":    "3ebc29ec92851c749ab9e71b263dc3c882f3f532b289fe858ad9f6ce38af33f5",
		"id":    "4d298bf2026255e27d7bd3a6211d45f596c2496b72acbeaf02583f965a85edd4",
		"it":    "863a6a0784b85c1ed3497bd5983f81926e1609efcf156576dc728036b2e3aabd",
		"ja":    "be6ab07284f820f51d76b3df272de0a303d6e953cd15997e3a244d0049e99e36",
		"ka":    "825a0c049b3e1546f5cc406efb997cf75adb2d293d5ab9cd831315ba12ec22b6",
		"km":    "e6c95957a49ee562da59b59ae181b7c30e646395783fb1e15a98de2c35b7c7cf",
		"ko":    "22bf4237c7711714fb06e1e9bd8ed88cd47e2d7b66b33d98615a5e6ece1b57bd",
		"lo":    "eb3c289c6bd07bc98d971cee9e27ec6b4acd5110159e143219361ddbecf2ed32",
		"lt":    "7321ba3cb9b44fadecf40a0e43cabdd457c15b0744c2cc616a7f810fcb3b9441",
		"lv":    "202cdcfa2df8140843c74b797e5058a0c6c626dd70a0a2aa22c88dc37445a7c2",
		"mk":    "11e481fb11973e6895db85085bfdf460149a718725c71856282a3834cec86f7b",
		"mn":    "c9b5979e8d1a6df161271fb9681693f979c4ddd93c364926c7dfc350f3bdf5ad",
		"ne":    "62a13f0742bad6083b159826eee64142ef3fe31bfe5bb6a08ce39849806c60ee",
		"nl":    "41f99d15af99c29a096d89bc272e3973925fa004640383c472f01c7c7e2b6e8d",
		"pl":    "f246a639e8205a7088538b4bf93a5f5715183d9cfee884b77d023e63b2602292",
		"pt":    "40f259e856266cbab43df25631b6c81780a2c9db82ae3ec801eb5ca0af71a3ae",
		"pt-br": "fe0b2e877cc4327dd80e2db79c98ffa4af3fb3caf553f981d124cccc3c637ffb",
		"ro":    "558e0b1b03e2e436eaddae2e07659bc3acd4f808c6766b31574f2517f904c5da",
		"si":    "288df6b72669019d6cc6fda649d23ac782579b3adb45d657befc4e3aca65cca4",
		"sk":    "6f817ca654b93431e8bd479d0bf692f8614269bfb2e3bccff632d6e7f7548e12",
		"sl":    "294b9296c5e86929b440963a325152efb133489f6a08eb2215847f8dfb8bd28c",
		"sq":    "e4db145053513fdba9f4060b00a4df7f4e68bf2d011c6b31d956ced107f0064a",
		"sr":    "b46191665c11ba1d9a1d26c67962eff3c49d049184d09693a9d06758e3b900cc",
		"ta":    "1a54f4aac24fa5a5f6b70760d7f13aeb32d6290f8f9a6dcfc3f8d2b0068a1a25",
		"tg":    "ead5ae858174dab694c488fa547c5711370d18f7b2a9899b88f3f3419fa41cfa",
		"th":    "720b404ffde4ea14a229f7822f08ecb8afed668600b089292e04e1cb11af1c52",
		"tk":    "ce4a71fb14580d47a28f5d9544a581b7f77d52b3d961f9d812411eedae5c5d43",
		"tr":    "668cf748ee2c0e82ae2d351fd537b496247e457c5cba7724e061c47c74025eac",
		"ur":    "975109752ed0d3117162a3254cc842059246d10b21737eb5057756736e8e23b1",
		"vi":    "cfcabcafe547c020a7f6b98f013f91285b108d50462d0e46814e2d12766e3a85",
		"zh":    "69a8a5125824ec7c594bcebe29bb9c1e628008a7a508b410a11eab7acd9e1c71",
	}
	if len(pinned) != len(voiceText) {
		t.Errorf("%d quotes pinned, %d in voice_words.json", len(pinned), len(voiceText))
	}
	for lang, w := range voiceText {
		sum := sha256.Sum256([]byte(w.Quote))
		if got := hex.EncodeToString(sum[:]); got != pinned[lang] {
			t.Errorf("%s: the quote's SHA-256 is %s, pinned %q", lang, got, pinned[lang])
		}
	}
}

// Turning voice on changes what /tafs/privacy and the tafs Terms say, so each
// page's "Last updated" day moves with it, and every language's copy carries
// the same day as the English: a language left on the old day would date the
// voice words before they were there.
func TestLegalPagesShareTheirDayInEveryLanguage(t *testing.T) {
	digits := regexp.MustCompile(`[0-9]+`)
	day := func(t *testing.T, f string) string {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			if !strings.Contains(line, `class="legal-meta"`) {
				continue
			}
			last := ""
			for _, d := range digits.FindAllString(line, -1) {
				if d != "2026" {
					last = d
				}
			}
			return last
		}
		t.Fatalf("%s has no legal-meta line", f)
		return ""
	}
	for _, page := range []string{"tafs_privacy", "tafs_terms"} {
		want := day(t, page+".templ")
		files, err := filepath.Glob("*_" + page + ".templ")
		if err != nil || len(files) != 48 {
			t.Fatalf("%s: want 48 translated templates, got %d (%v)", page, len(files), err)
		}
		for _, f := range files {
			if got := day(t, f); got != want {
				t.Errorf("%s: Last updated day %q, the English says %q", f, got, want)
			}
		}
	}
}

// The Hebrew pages read the same for anyone: the second person singular,
// never the plural (שלכם, אתם, לכם), as the privacy and terms pages say it.
// The voice words are drawn into /he/tafs/privacy and /he/tafs/terms, so they
// follow the same choice.
func TestTheHebrewVoiceWordsUseTheSingularYou(t *testing.T) {
	he, ok := voiceText["he"]
	if !ok {
		t.Fatal("voice_words.json has no Hebrew")
	}
	for field, text := range map[string]string{"label": he.Label, "text": he.Text, "quote": he.Quote, "sharing": he.Sharing, "terms": he.Terms} {
		for _, plural := range []string{"שלכם", "אתם", "לכם"} {
			if strings.Contains(text, plural) {
				t.Errorf("he.%s says %q: the Hebrew pages use the singular", field, plural)
			}
		}
	}
}
