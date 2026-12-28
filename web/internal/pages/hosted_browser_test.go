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

// The hosted browser is on /tafs/privacy: the page-first step before
// PLANQUE_BROWSER_OFFER offers it to every account. The
// paragraph is drawn in every language, so it's never a page that leaves it out.
func TestHostedBrowserIsOnForCustomersAsShipped(t *testing.T) {
	if !mustHostedBrowser(hostedBrowserJSON) {
		t.Error("hosted_browser.json says customers: false; the hosted browser is offered to customers, so /tafs/privacy describes it")
	}
}

func TestHostedBrowserFlagRefusesAnythingElse(t *testing.T) {
	for _, bad := range []string{`{}`, `{"customers": "yes"}`, `{"customers": false}`, `{"customers": false, "pictures": false, "downloads": false}`, `{"customers": false, "pictures": false, "downloads": false, "health": false}`, `{"customers": false, "pictures": false, "downloads": false, "health": false, "pay": false}`, `{"customers": false, "pictures": false, "shots": "no", "downloads": false, "health": false, "pay": false}`, `{"customers": false, "pictures": false, "shots": false, "downloads": false, "health": false, "pay": false}`, `{"customers": false, "pictures": false, "shots": false, "downloads": false, "health": false, "pay": false, "gpc": "yes"}`, `true`, ``} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%q was accepted", bad)
				}
			}()
			mustHostedBrowser([]byte(bad))
		}()
	}
}

// Every language of /tafs/privacy names its own words for the hosted browser,
// never the English fallback.
func TestEveryPrivacyLanguageHasHostedBrowserWords(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil || len(files) == 0 {
		t.Fatal("no privacy templates found")
	}
	call := regexp.MustCompile(`hostedBrowserWords\("([a-z-]+)"\)`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		langs := map[string]bool{}
		for _, m := range call.FindAllStringSubmatch(string(b), -1) {
			langs[m[1]] = true
		}
		if len(langs) != 1 {
			t.Errorf("%s: want one language's hosted browser words, got %v", f, langs)
		}
		for l := range langs {
			w, ok := hostedBrowserText[l]
			if !ok || w.Label == "" || w.Text == "" {
				t.Errorf("%s: no hosted browser words for %q", f, l)
			}
		}
	}
}

// The English paragraph says only what planque does today: no screenshot,
// no pay or order, values of secret fields removed.
func TestHostedBrowserEnglishSaysWhatIsTrue(t *testing.T) {
	w := hostedBrowserText["en"]
	for _, want := range []string{"Ireland", "only on the sites its connection lists", "never stored or logged",
		"deleted when you disconnect it", "the values of password, card and code fields removed",
		"last four digits", "Keys, tokens, IBANs and links that carry a password or token are masked too, where they can be recognized",
		"can't pay or place an order", "No screenshot of these pages is kept", "as processor"} {
		if !strings.Contains(w.Text, want) {
			t.Errorf("the English paragraph lacks %q", want)
		}
	}
}

func TestHostedBrowserShowsOnlyWhenOffered(t *testing.T) {
	saved := HostedBrowserForCustomers
	defer func() { HostedBrowserForCustomers = saved }()
	render := func() string {
		var b bytes.Buffer
		if err := TafsPrivacy().Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(b.String(), "&#39;", "'")
	}
	label := "<strong>" + hostedBrowserText["en"].Label + "</strong>"
	HostedBrowserForCustomers = false
	if strings.Contains(render(), label) {
		t.Error("/tafs/privacy describes the hosted browser while it isn't offered to customers")
	}
	HostedBrowserForCustomers = true
	s := render()
	if !strings.Contains(s, label+" "+hostedBrowserWords("en").Text+"</li>") {
		t.Error("/tafs/privacy doesn't describe the hosted browser once it's offered")
	}
	if strings.Index(s, label) < strings.Index(s, "Your browser (Chrome):") {
		t.Error("the hosted browser's item should follow the Chrome item")
	}
}

// Each language's no-screenshot sentence is the one its paragraph says, once,
// so a switched-on feature swaps exactly that sentence and nothing else.
func TestEveryNoScreenshotSentenceIsInItsParagraph(t *testing.T) {
	for lang, w := range hostedBrowserText {
		ns, ok := hostedBrowserNoScreenshot[lang]
		if !ok || ns == "" {
			t.Errorf("%s: no no-screenshot sentence", lang)
			continue
		}
		if n := strings.Count(w.Text, ns); n != 1 {
			t.Errorf("%s: the no-screenshot sentence is in its paragraph %d times, want once", lang, n)
		}
	}
	for lang := range hostedBrowserNoScreenshot {
		if _, ok := hostedBrowserText[lang]; !ok {
			t.Errorf("%s: a no-screenshot sentence for a language with no paragraph", lang)
		}
	}
}

// As shipped shots is on, as planque's PLANQUE_HOSTED_SCREENSHOTS is live, and
// downloads, the page first: planque's PLANQUE_BROWSER_DOWNLOADS names an
// account only once this deploy is live, and its file reads refuse a taf's key,
// Setup's and an API key. health is on, the page first too: planque keeps when a
// person signed in and when that ended for every site once this deploy is live.
// Every other feature switch is off, each waiting for its words in every
// language and its planque switch. With every switch off the paragraph is the
// base text, word for word.
func TestBrowserSwitchesAsShippedMatchPlanque(t *testing.T) {
	want := browserSwitches{Customers: true, Shots: true, Downloads: true, Health: true}
	if hostedBrowserSwitches != want {
		t.Errorf("hosted_browser.json: %+v, want %+v (each switch as planque runs it)", hostedBrowserSwitches, want)
	}
	for lang, w := range hostedBrowserText {
		if got := withBrowserSwitches(w.Text, lang, browserSwitches{}); got != w.Text {
			t.Errorf("%s: with every switch off the paragraph changed", lang)
		}
	}
}

// A switch can be true only when every language has its words, so no page
// ever says it in English alone, or says nothing.
func TestEveryBrowserSwitchOnHasItsWords(t *testing.T) {
	for lang := range hostedBrowserText {
		on := hostedBrowserOn[lang]
		need := map[string]string{}
		if hostedBrowserSwitches.Pictures {
			need["pictures"], need["kept"] = on.Pictures, on.Kept
		}
		if hostedBrowserSwitches.Shots {
			need["shots"] = on.Shots
		}
		if hostedBrowserSwitches.Downloads {
			need["downloads"], need["kept"] = on.Downloads, on.Kept
		}
		if hostedBrowserSwitches.Health {
			need["health"] = on.Health
		}
		if hostedBrowserSwitches.Pay {
			need["pay"] = on.Pay
		}
		if hostedBrowserSwitches.GPC {
			need["gpc"] = hostedBrowserGPC[lang]
		}
		for what, words := range need {
			if words == "" {
				t.Errorf("%s: %s is switched on with no words", lang, what)
			}
		}
	}
}

// What each switch swaps in, and what it leaves: pictures replace the
// no-screenshot sentence; downloads and what's kept of a sign-in add to it.
func TestBrowserSwitchesSwapOnlyTheirSentence(t *testing.T) {
	saved := hostedBrowserOn["en"]
	defer func() { hostedBrowserOn["en"] = saved }()
	hostedBrowserOn["en"] = hostedBrowserOnItem{Pictures: "P.", Shots: "S.", Downloads: "D.", Kept: "K.", Health: "H."}
	base := hostedBrowserText["en"].Text
	ns := hostedBrowserNoScreenshot["en"]
	for _, c := range []struct {
		sw   browserSwitches
		want string
	}{
		{browserSwitches{Pictures: true}, "P. K."},
		{browserSwitches{Downloads: true}, ns + " D. K."},
		{browserSwitches{Health: true}, ns + " H."},
		{browserSwitches{Pictures: true, Downloads: true, Health: true}, "P. D. K. H."},
		{browserSwitches{Shots: true}, "S."},
		{browserSwitches{Shots: true, Downloads: true}, "S. D. K."},
		{browserSwitches{Pictures: true, Shots: true}, "P. S. K."},
	} {
		if got := withBrowserSwitches(base, "en", c.sw); got != strings.Replace(base, ns, c.want, 1) {
			t.Errorf("%+v: got %q", c.sw, got)
		}
	}
}

// Every language's can't-pay sentence is its paragraph's own, once, so the
// pay switch swaps exactly it.
func TestEveryCantPaySentenceIsInItsParagraph(t *testing.T) {
	for lang, w := range hostedBrowserText {
		cp := hostedBrowserCantPay[lang]
		if cp == "" {
			t.Errorf("%s: no can't-pay sentence", lang)
			continue
		}
		if n := strings.Count(w.Text, cp); n != 1 {
			t.Errorf("%s: the can't-pay sentence is in its paragraph %d times, want once", lang, n)
		}
	}
	for lang := range hostedBrowserCantPay {
		if _, ok := hostedBrowserText[lang]; !ok {
			t.Errorf("%s: a can't-pay sentence for a language with no paragraph", lang)
		}
	}
}

// Pay swaps only its sentence, and leaves the no-screenshot one to the others.
func TestPaySwitchSwapsOnlyItsSentence(t *testing.T) {
	saved := hostedBrowserOn["en"]
	defer func() { hostedBrowserOn["en"] = saved }()
	hostedBrowserOn["en"] = hostedBrowserOnItem{Pictures: "P.", Kept: "K.", Pay: "Y."}
	base := hostedBrowserText["en"].Text
	cp, ns := hostedBrowserCantPay["en"], hostedBrowserNoScreenshot["en"]
	if got, want := withBrowserSwitches(base, "en", browserSwitches{Pay: true}), strings.Replace(base, cp, "Y.", 1); got != want {
		t.Errorf("pay alone: got %q", got)
	}
	want := strings.Replace(strings.Replace(base, cp, "Y.", 1), ns, "P. K.", 1)
	if got := withBrowserSwitches(base, "en", browserSwitches{Pay: true, Pictures: true}); got != want {
		t.Errorf("pay and pictures: got %q", got)
	}
}

// Every language's hosted paragraph says the masking, with its limit: an IBAN
// is named in each, as the shared vector masks one.
func TestEveryHostedBrowserParagraphSaysWhatIsMasked(t *testing.T) {
	for lang, w := range hostedBrowserText {
		if strings.Count(w.Text, "IBAN") != 1 {
			t.Errorf("%s: the hosted paragraph names IBAN %d times, want 1", lang, strings.Count(w.Text, "IBAN"))
		}
	}
}

// The covered step pictures (planque's PLANQUE_HOSTED_SCREENSHOTS, a switch of
// its own beside evidence) have their sentence in every language, so shots can
// turn true with no page saying it in English alone. Each names the 30 days,
// stays apart from the evidence sentence, and leaves the no-screenshot
// sentence out once it's on.
func TestEveryLanguageHasTheStepPicturesSentence(t *testing.T) {
	for lang, w := range hostedBrowserText {
		on := hostedBrowserOn[lang]
		if on.Shots == "" {
			t.Errorf("%s: no step pictures sentence", lang)
			continue
		}
		if !strings.Contains(on.Shots, "30") {
			t.Errorf("%s: the step pictures sentence doesn't say 30 days", lang)
		}
		if on.Shots == on.Pictures {
			t.Errorf("%s: the step pictures sentence is the evidence sentence", lang)
		}
		got := withBrowserSwitches(w.Text, lang, browserSwitches{Shots: true})
		if strings.Contains(got, hostedBrowserNoScreenshot[lang]) || strings.Count(got, on.Shots) != 1 {
			t.Errorf("%s: with shots on, the paragraph doesn't swap the no-screenshot sentence for the step pictures one", lang)
		}
	}
}

// The English step pictures sentence says what planque's hosted_shots.go does,
// and nothing it doesn't: covered, none of a sensitive site, only on an
// approved grant with pictures consent, never to the AI, 30 days.
func TestStepPicturesEnglishSaysWhatIsTrue(t *testing.T) {
	s := hostedBrowserOn["en"].Shots
	for _, want := range []string{
		"one picture of the page as that step left it",
		"password fields and other sites' frames covered",
		"none of a page that takes a payment or shows a code field or a secret",
		"nor of a finance, adult or piracy site or a password manager",
		"only for a connection you approved with its pictures sentence",
		"only while your account's AI consent covers pictures",
		"shown under that step in the taf's Activity",
		"never sent to our AI provider",
		"deleted after 30 days",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the English step pictures sentence lacks %q", want)
		}
	}
	for _, never := range []string{"Record", "address", "last four"} {
		if strings.Contains(s, never) {
			t.Errorf("the English step pictures sentence says %q, which is the evidence pictures', not these", never)
		}
	}
}

// The GPC sentence is in every language with a paragraph, and in none
// without one, so the switch can turn true with no page saying it in English
// alone. Each names the signal once, and with the switch on it's added at the
// paragraph's end, once, leaving the rest word for word, with the other
// switches' swaps still applied.
func TestEveryLanguageHasTheGPCSentence(t *testing.T) {
	for lang, w := range hostedBrowserText {
		g := hostedBrowserGPC[lang]
		if g == "" {
			t.Errorf("%s: no GPC sentence", lang)
			continue
		}
		if strings.Count(g, "Global Privacy Control") != 1 {
			t.Errorf("%s: the GPC sentence names the signal %d times, want once", lang, strings.Count(g, "Global Privacy Control"))
		}
		if strings.Contains(w.Text, "Global Privacy Control") {
			t.Errorf("%s: the paragraph names the signal with the switch off", lang)
		}
		if got := withBrowserSwitches(w.Text, lang, browserSwitches{GPC: true}); got != w.Text+" "+g {
			t.Errorf("%s: with gpc on, the paragraph isn't today's with the GPC sentence at its end", lang)
		}
		got := withBrowserSwitches(w.Text, lang, browserSwitches{GPC: true, Shots: true})
		if want := withBrowserSwitches(w.Text, lang, browserSwitches{Shots: true}) + " " + g; got != want {
			t.Errorf("%s: gpc with shots isn't shots' paragraph with the GPC sentence at its end", lang)
		}
	}
	for lang := range hostedBrowserGPC {
		if _, ok := hostedBrowserText[lang]; !ok {
			t.Errorf("%s: a GPC sentence for a language with no paragraph", lang)
		}
	}
}

// The English GPC sentence says what planque does, and nothing it doesn't:
// only with the person's yes, the site decides, and a cookie banner stays
// theirs. It never says the site will stop, or that a taf answers a banner.
func TestGPCEnglishSaysWhatIsTrue(t *testing.T) {
	g := hostedBrowserGPC["en"]
	for _, want := range []string{
		"If you said yes to asking sites not to sell or share your data",
		"with the Global Privacy Control signal",
		"The site decides whether to honour it.",
		"A taf never answers a cookie banner for you",
	} {
		if !strings.Contains(g, want) {
			t.Errorf("the English GPC sentence lacks %q", want)
		}
	}
	for _, never := range []string{"won't sell", "will not sell", "stops", "blocks", "opts you out"} {
		if strings.Contains(g, never) {
			t.Errorf("the English GPC sentence says %q, more than the signal does", never)
		}
	}
}
