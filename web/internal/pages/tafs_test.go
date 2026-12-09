package pages

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/components"
)

// tafsByLang is /tafs's words in each language it's served in.
var tafsByLang = map[string]tafsWords{
	"en": tafsEN, "de": tafsDE, "fr": tafsFR, "es": tafsES, "it": tafsIT, "pt": tafsPT, "nl": tafsNL, "pl": tafsPL,
}

// emptyWords lists the words left empty in v, by their path, and each list
// of stickers whose length differs from English's.
func emptyWords(v, en reflect.Value, path string) []string {
	var out []string
	switch v.Kind() {
	case reflect.String:
		if v.String() == "" {
			out = append(out, path)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			out = append(out, emptyWords(v.Field(i), en.Field(i), path+"."+v.Type().Field(i).Name)...)
		}
	case reflect.Array, reflect.Slice:
		if v.Len() != en.Len() {
			out = append(out, path+" (length)")
		}
		for i := 0; i < v.Len() && i < en.Len(); i++ {
			out = append(out, emptyWords(v.Index(i), en.Index(i), path)...)
		}
	}
	return out
}

// /tafs in every language: every word its own, the same screens, today's
// prices as the language writes them, the links, and the footer's line.
func TestTafsInEveryLanguage(t *testing.T) {
	langs := append([]string{"en"}, languagesWith("/tafs")...)
	if len(langs) != len(tafsByLang) {
		t.Fatalf("/tafs is served in %d languages, and %d have words", len(langs), len(tafsByLang))
	}
	for _, lang := range langs {
		w, ok := tafsByLang[lang]
		if !ok {
			t.Fatalf("%s has no words", lang)
		}
		t.Run(lang, func(t *testing.T) {
			if w.lang() != lang {
				t.Fatalf("its money is written as %q's", w.lang())
			}
			// English's empty fields are the ones no screen uses.
			for _, p := range emptyWords(reflect.ValueOf(w), reflect.ValueOf(tafsEN), "") {
				if !slices.Contains(emptyWords(reflect.ValueOf(tafsEN), reflect.ValueOf(tafsEN), ""), p) {
					t.Errorf("%s is empty", p)
				}
			}
			raw := renderPage(t, lang, "/tafs")
			body := html.UnescapeString(raw)
			if !strings.Contains(raw, `<html lang="`+lang+`"`) {
				t.Errorf("the page isn't marked as %s", lang)
			}
			if n := strings.Count(raw, "<h1"); n != 1 {
				t.Errorf("%d h1s, want one", n)
			}
			for _, s := range []string{
				w.H1, w.H1Em, w.Lede, w.Jobs[0], w.Taf.Big, w.Problem.Big, w.Problem.Giant, w.DoesLines[2][1],
				w.Different.Big, w.Shots.Card, w.Shots.Record, w.Shots.Pause, w.Shots.Video2, w.Shots.Video3, w.Names.Big, w.Glosses[1], w.Why.Big, w.Why.Giant,
				w.Price.Big, w.priceLine(), w.topUp(), w.Price.Stickers[3], w.Cost.money(TafsSoloCents),
				w.GetSoon.Big, w.GetSoon.Small, w.download().comingAppStore(), w.Tagline,
				// Its head: the title, description and share tags say what tafs is.
				"<title>" + w.Title + "</title>", `<meta name="description" content="` + w.Description + `">`,
				`property="og:title" content="` + w.Title + `"`, `property="og:description" content="` + w.Description + `"`,
				`property="og:type" content="website"`, `property="og:url" content="https://kiff.dev` + components.LangPath(lang, "/tafs") + `"`,
				`property="og:image" content="https://kiff.dev/static/img/og/kiff-og.png"`,
				// The Google band, and its link to tafs's privacy policy's Google section.
				`<h2 id="google-h">` + w.Google.Head + "</h2>", w.Google.Text,
				`<a href="` + string(w.legalPath(tafsGoogleURL)) + `">` + w.Google.Link + " →</a>" + w.legalInEnglish(tafsGoogleURL) + "</p>",
				// tafs's own documents, in the footer's Legal column, in this
				// language where they are served in it.
				`<a href="` + string(w.legalPath("/tafs/privacy")) + `">` + w.TafsPrivacy + "</a>" + w.legalInEnglish("/tafs/privacy"),
				`<a href="` + string(w.legalPath("/tafs/terms")) + `">` + w.TafsTerms + "</a>" + w.legalInEnglish("/tafs/terms"),
				"Part of Claude for Startups.</span> " + w.Cost.NotAffiliated,
				// The three words stay French in every language.
				">taf<", ">planque<", ">kiff<",
				// The screens people are sent to, and the links.
				`id="top"`, `id="pricing"`, `id="download"`, `href="#pricing"`, `href="#download"`,
				`href="https://play.example/tafs"`, `href="https://github.com/kiff/tafs"`,
				`href="/docs"`, `href="/whitepaper"`, `href="mailto:support@kiff.dev"`,
				`href="` + components.LangPath(lang, "/security") + `"`, `href="` + components.LangPath(lang, "/privacy") + `"`,
				`href="` + components.LangPath(lang, "/terms") + `"`,
			} {
				if !strings.Contains(body, s) {
					t.Errorf("missing %q", s)
				}
			}
			// The Google band opens the footer, open (never in a fold), and is
			// nowhere else: the first screen keeps to its words.
			foot, band, row1 := strings.Index(body, `<footer class="kf">`), strings.Index(body, `id="google"`), strings.Index(body, `class="row1"`)
			if strings.Count(body, `id="google"`) != 1 || !(foot < band && band < row1) {
				t.Errorf("the Google band doesn't open the footer")
			}
			if strings.Contains(body[foot:], "<details") {
				t.Errorf("the footer folds something away; the Google band must be open")
			}
			if hero := body[strings.Index(body, `id="top"`):strings.Index(body, `<section class="p taf">`)]; strings.Contains(hero, w.Google.Head) {
				t.Errorf("the Google band is back on the first screen")
			}
			// What a Card is, as the example Card's caption.
			if !strings.Contains(body, `<p class="kcap"><b>`+w.Card.Label+`</b> `) || !strings.Contains(body, w.CardLine) {
				t.Errorf("the example Card has no caption")
			}
			if strings.Contains(body, `class="gdata"`) || strings.Contains(body, "/privacy#google") && !strings.Contains(body, "/tafs/privacy#google") {
				t.Errorf("the footer's Google block is back")
			}
			// Every language's page links to every language's, in the stickers and the footer.
			for _, l := range components.SiteLanguages {
				if n := strings.Count(raw, `href="`+components.LangPath(l, "/tafs")+`"`); n != 2 {
					t.Errorf("%d links to %s's page, want 2", n, l)
				}
			}
			if n := strings.Count(raw, `aria-current="page"`); n != 2 {
				t.Errorf("%d links marked as this page, want 2", n)
			}
			// The App Store line is no link until the app is there.
			if regexp.MustCompile(`<a[^>]*>[^<]*` + regexp.QuoteMeta(w.download().comingAppStore())).MatchString(body) {
				t.Errorf("the App Store line is a link")
			}
			// "Get it" leads to every computer's download, not the phones alone.
			if !regexp.MustCompile(`<a[^>]*href="` + regexp.QuoteMeta(string(w.path("/tafs/download"))) + `"[^>]*>\s*<span>` + regexp.QuoteMeta(w.Get.Stickers[1])).MatchString(raw) {
				t.Errorf("\"Get it\" doesn't link the computers' downloads")
			}
			lower := strings.ToLower(body)
			for _, never := range []string{
				// The three words are French, never "French slang", in any language.
				"slang", "argot", "jerga", "gergo", "gíria", "calão", "żargon",
				// Fonts are the site's own.
				"fonts.googleapis.com", "fonts.gstatic.com",
			} {
				if strings.Contains(lower, never) {
					t.Errorf("says %q", never)
				}
			}
			if lang == "en" {
				return
			}
			// Nothing of the English page is left in a translation.
			for _, en := range []string{tafsEN.H1, tafsEN.Lede, tafsEN.Taf.Big, tafsEN.Different.Small, tafsEN.priceLine(), tafsEN.Tagline, tafsEN.Glosses[2],
				tafsEN.Google.Text, tafsEN.Google.Link} {
				if strings.Contains(body, en) {
					t.Errorf("English left in: %q", en)
				}
			}
		})
	}
}

// The English page says what the approved design says, word for word, with
// its prices from the plans and its models from the app.
func TestTafsEnglishAsDesigned(t *testing.T) {
	body := html.UnescapeString(renderPage(t, "en", "/tafs"))
	for _, s := range []string{
		"The assistant that runs <em>your company's routine work.</em>",
		"Across the apps you already use. You set its limits, the actions that matter wait for your yes, and the AI never sees your passwords.",
		"Acknowledge every support ticket", "Save a customer who cancels",
		// The real app screens beside the words (crops of Android captures), each with what it shows.
		`/static/img/tafs/shots/card-light.png?v=`, `/static/img/tafs/shots/card-dark.webp?v=`,
		"A taf's Card in the tafs app: refunds up to €50 each, more asks you first, at most €5,000 a day; anything outside it is refused.",
		`data-play="Play the video" data-pause="Pause the video"`,
		// The two videos, in their phones: muted, inline, loaded only once played, WebM first.
		`<video muted playsinline loop preload="none" controls poster="https://`,
		`/tafs/video-2.webm" type="video/webm">`, `/tafs/video-2.mp4" type="video/mp4">`, `/tafs/video-3.webm"`,
		"A taf handles a refund request within its Card. Test data.",
		"€12.45 a month to start, with 500 credits, VAT included. Runs on Claude Sonnet 5.5.",
		">€12.45<", "Top up<br>from €11.70", "Heavy use<br>~€160 / month",
		"No answer means no.", "Three French words", "Hand over the taf. Keep the keys in the planque. Kiff.",
		"Coming to the App Store", "We believe in open code. Read it on GitHub.",
		"<title>tafs: AI agents that do your routine work</title>",
		// What tafs does with a Google account, as Google's review of the
		// sign-in asks the home page to say, never more than the app does.
		`<h2 id="google-h">What tafs does with your Google account</h2>`,
		"When you connect a Google app, a taf uses it only within its Card.",
		// Google's automated branding check reads this line on the home page,
		// in Google's own terms; /tafs/privacy §6 says the same.
		"tafs doesn't create or edit images or video: its AI writes text. It never uses Google APIs or Google user data to create, edit or share intimate images of anyone (non-consensual intimate imagery, NCII), or any other image of a person.",
		`<a href="/tafs/privacy#google">How we handle Google data →</a>`,
		`<a href="/tafs/privacy">tafs privacy</a>`, `<a href="/tafs/terms">tafs terms</a>`,
		"© ", " KIFF · <span lang=\"en\">Part of Claude for Startups.</span> KIFF is not affiliated with or endorsed by Anthropic.",
		// NVIDIA's member badge, full colour, under the tagline.
		`/static/img/partners/nvidia-inception.svg?v=`, `alt="NVIDIA Inception Program member"`,
		// ElevenLabs' grantee badge beside it, linking to their grants page.
		`<a class="partner-link" href="https://elevenlabs.io/startup-grants" rel="noopener">`,
		`/static/img/partners/elevenlabs-grants.webp?v=`, `alt="ElevenLabs Grants"`,
	} {
		if !strings.Contains(body, s) {
			t.Errorf("missing %q", s)
		}
	}
	// The badge is our own file: nothing on the page loads from ElevenLabs, so
	// no visitor's request reaches them. Only the badge's link points there.
	if m := elevenLabsLoad.FindString(body); m != "" {
		t.Errorf("the page loads from ElevenLabs: %s", m)
	}
	// Talk's voice is Azure's, so the page never says ElevenLabs powers it.
	if strings.Contains(strings.ToLower(body), "powered by") {
		t.Errorf("the page says powered by")
	}
	// A taf sends within its Card, so the page never says nothing is sent without you.
	if strings.Contains(strings.ToLower(body), "nothing is sent without") {
		t.Errorf("the page says nothing is sent without your yes")
	}
}

// What would make a visitor's browser fetch from an ElevenLabs host: a src,
// srcset, poster or object data, a <link>, a CSS url() or a script.
var elevenLabsLoad = regexp.MustCompile(`(?i)(?:\b(?:src|srcset|poster|data)\s*=\s*"[^"]*|<link\b[^>]*|url\(\s*['"]?[^)]*|<script\b[^>]*)elevenlabs\.io`)

// A giant word is sized by its width, so a long word in any language fits.
func TestTafsFit(t *testing.T) {
	short, long := tafsFit("taf")["style"].(string), tafsFit("Nicht angreifbar.")["style"].(string)
	if short != "--n:1.98;--nw:1.98" || long != "--n:9.90;--nw:6.60" {
		t.Errorf("fit: %q, %q", short, long)
	}
	if got := tafsRing(strings.Repeat("x", 60), 360)["lengthAdjust"]; got != "spacingAndGlyphs" {
		t.Errorf("a long ring is %v, want squeezed", got)
	}
}

// Google's branding review asks the home page to say, plainly, that the app
// doesn't use Google APIs for non-consensual intimate imagery: every
// language's Google band names both, in Google's terms.
func TestTafsGoogleBandSaysItMakesNoImages(t *testing.T) {
	want := map[string][2]string{
		"en": {"Google APIs", "(non-consensual intimate imagery, NCII)"},
		"de": {"Google-APIs", "(nicht einvernehmliche intime Bilder, NCII)"},
		"fr": {"API Google", "(images intimes non consenties, NCII)"},
		"es": {"API de Google", "(imágenes íntimas no consentidas, NCII)"},
		"it": {"API di Google", "(immagini intime non consensuali, NCII)"},
		"nl": {"Google-API's", "(intieme beelden zonder toestemming, NCII)"},
		"pl": {"API Google", "(intymne obrazy bez zgody, NCII)"},
		"pt": {"APIs do Google", "(imagens íntimas não consentidas, NCII)"},
	}
	for lang, w := range tafsByLang {
		line, ok := want[lang]
		if !ok {
			t.Errorf("%s: no images line to check", lang)
			continue
		}
		for _, s := range line {
			if !strings.Contains(w.Google.Text, s) {
				t.Errorf("%s: the Google band leaves out %q: %q", lang, s, w.Google.Text)
			}
		}
	}
}

// /tafs's "Get it" starts with the phones, as /tafs/download does: the App
// Store's badge once its listing is live (else the line that says it's
// coming, never a link), then Google Play's, and only then the computers.
func TestTafsGetItIsPhonesFirst(t *testing.T) {
	for _, c := range []struct {
		live bool
		play string
	}{{false, "https://play.example/tafs"}, {true, "https://play.example/tafs"}, {false, ""}, {true, ""}} {
		for _, lang := range []string{"en", "de", "pl"} {
			name := fmt.Sprintf("%s live=%v play=%v", lang, c.live, c.play != "")
			page, ok := Translation(lang, "/tafs")
			if !ok {
				t.Fatalf("%s: no /tafs", lang)
			}
			var b bytes.Buffer
			ctx := components.WithCanonicalPath(context.Background(), components.LangPath(lang, "/tafs"))
			if err := page(OfferLinks{AppURL: "https://apps.example/tafs", PlayURL: c.play, AppStoreLive: c.live}).Render(ctx, &b); err != nil {
				t.Fatal(err)
			}
			raw := b.String()
			start := strings.Index(raw, `id="download"`)
			if start < 0 {
				t.Fatalf("%s: no download section", name)
			}
			sec := raw[start:]
			end := strings.Index(sec, "</section>")
			if end < 0 {
				t.Fatalf("%s: the download section isn't closed", name)
			}
			sec = sec[:end]
			stores, computer := strings.Index(sec, `class="stores"`), strings.Index(sec, `class="pf `)
			apple, soon, play := strings.Index(sec, `class="asb"`), strings.Index(sec, `class="soon"`), strings.Index(sec, `class="gpb"`)
			// The row's last store: Google Play's badge when there's one, else
			// the App Store's item. Every computer comes after it.
			last := max(apple, soon, play)
			if stores < 0 || last < stores || (computer >= 0 && computer < last) {
				t.Errorf("%s: stores %d, last store %d, first computer %d", name, stores, last, computer)
			}
			if c.play == "" {
				if play >= 0 {
					t.Errorf("%s: a Google Play badge with no Play link", name)
				}
			} else if play < 0 || play < max(apple, soon) || !strings.Contains(sec, `href="`+c.play+`"`) {
				t.Errorf("%s: Google Play %d, App Store item %d", name, play, max(apple, soon))
			}
			w := tafsByLang[lang]
			if c.live {
				if apple < stores || soon >= 0 || !strings.Contains(sec, `href="`+AppStoreURL+`"`) ||
					!strings.Contains(sec, `alt="`+html.EscapeString(w.download().appStoreAlt())+`"`) {
					t.Errorf("%s: App Store badge %d, coming line %d", name, apple, soon)
				}
			} else if apple >= 0 || soon < stores || !strings.Contains(html.UnescapeString(sec), w.download().comingAppStore()) {
				t.Errorf("%s: App Store badge %d, coming line %d", name, apple, soon)
			}
		}
	}
}

// Until the App Store listing is live, "Get it" names Google Play alone and
// says the App Store is coming; once it's live, it names both. The other
// state's lines never show, in any of /tafs's languages.
func TestTafsGetItSaysTheAppStoreOnlyOnceLive(t *testing.T) {
	for lang, w := range tafsByLang {
		for _, live := range []bool{false, true} {
			page, ok := Translation(lang, "/tafs")
			if !ok {
				t.Fatalf("%s: no /tafs", lang)
			}
			var b bytes.Buffer
			ctx := components.WithCanonicalPath(context.Background(), components.LangPath(lang, "/tafs"))
			if err := page(OfferLinks{PlayURL: "https://play.example/tafs", AppStoreLive: live}).Render(ctx, &b); err != nil {
				t.Fatal(err)
			}
			text := html.UnescapeString(b.String())
			want, never := w.GetSoon, tafsLines{w.Get.Big, w.Get.Small}
			if live {
				want, never = never, want
			}
			for _, s := range []string{want.Big, want.Small} {
				if !strings.Contains(text, s) {
					t.Errorf("%s live=%v: missing %q", lang, live, s)
				}
			}
			for _, s := range []string{never.Big, never.Small} {
				if strings.Contains(text, s) {
					t.Errorf("%s live=%v: says %q", lang, live, s)
				}
			}
		}
	}
	// In English, a page whose listing isn't live never says tafs is "on"
	// or "and" the App Store, only that it's coming to it.
	var b bytes.Buffer
	if err := tafsPage(tafsEN, OfferLinks{PlayURL: "https://play.example/tafs"}).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"on the App Store", "and the App Store"} {
		if strings.Contains(html.UnescapeString(b.String()), s) {
			t.Errorf("not live, the English page says %q", s)
		}
	}
}
