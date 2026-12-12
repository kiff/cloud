package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func renderDownloadView(t *testing.T, v DownloadView) string {
	t.Helper()
	var buf bytes.Buffer
	if err := Download(v).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// The page's sections come in one order for every visitor: the phone, the
// watches, the computers, Chrome, then the footer and, behind its links, the
// versions.
func TestDownloadSectionsInOrder(t *testing.T) {
	releasedAll(t)
	for _, device := range []string{"macos", "windows", "linux", "ios", "android", ""} {
		body := renderDownloadView(t, DownloadView{Device: device, Desktop: DesktopApps()})
		last := -1
		for _, id := range []string{`id="dl-phone"`, `id="dl-watch"`, `id="dl-computer"`, `id="dl-browser"`, `class="dl-foot"`, `id="versions"`} {
			i := strings.Index(body, id)
			if i < 0 || i < last {
				t.Errorf("%q: %s is missing or out of order", device, id)
			}
			last = i
		}
		phone := body[strings.Index(body, `id="dl-phone"`):strings.Index(body, `id="dl-watch"`)]
		for _, want := range []string{"dl-badge dl-apple", "dl-badge dl-play"} {
			if !strings.Contains(phone, want) && !(want == "dl-badge dl-apple" && strings.Contains(phone, downloadEN.ComingAppStore)) {
				t.Errorf("%q: the phone's section lacks %s", device, want)
			}
		}
		if strings.Index(body, `class="dl-watch dl-os-applewatch`) > strings.Index(body, `class="dl-watch dl-os-wearos`) {
			t.Errorf("%q: Apple Watch isn't before Wear OS", device)
		}
	}
}

// Mac, Windows and Linux are three cards of one kind, in that order, each
// with its download once its file is out; the visitor's own is highlighted
// and its button is the main one. The macOS 12 app is not a card.
func TestThreeComputerCardsWithTheVisitorsHighlighted(t *testing.T) {
	releasedAll(t)
	apps := DesktopApps()
	for i := range apps {
		if apps[i].OS == "macos13" {
			apps[i].State, apps[i].URL = "available", "https://github.com/kiff/tafs/releases/download/mac-v1.0.0/tafs-mac-1.0.0.dmg"
		}
	}
	for device, want := range map[string]string{"macos": "macos13", "windows": "windows", "linux": "linux", "ios": "", "": ""} {
		body := renderDownloadView(t, DownloadView{Device: device, Desktop: apps})
		cards := body[strings.Index(body, `id="dl-computer"`):strings.Index(body, `id="dl-browser"`)]
		if n := strings.Count(cards, `<div class="dl-card `); n != 3 {
			t.Errorf("%q: %d cards, want 3", device, n)
		}
		last := -1
		for _, os := range []string{"macos13", "windows", "linux"} {
			i := strings.Index(cards, `<div class="dl-card dl-os-`+os)
			if i < last {
				t.Errorf("%q: the %s card is missing or out of order", device, os)
			}
			last = i
		}
		for _, name := range []string{"Mac", "Windows", "Linux"} {
			if !strings.Contains(cards, ">Download for "+name+"</a>") {
				t.Errorf("%q: no download on the %s card", device, name)
			}
		}
		if strings.Contains(cards, "dl-os-macos ") || strings.Contains(cards, `data-os="macos"`) {
			t.Errorf("%q: the macOS 12 app is a card", device)
		}
		got := ""
		if i := strings.Index(cards, " dl-yours"); i >= 0 {
			rest := cards[:i]
			got = rest[strings.LastIndex(rest, "dl-os-")+len("dl-os-"):]
		}
		if got != want {
			t.Errorf("%q: highlighted %q, want %q", device, got, want)
		}
		if n := strings.Count(cards, "dl-get dl-get-main"); (want != "") != (n == 1) || n > 1 {
			t.Errorf("%q: %d main buttons", device, n)
		}
		if want != "" && !strings.Contains(cards, `<span class="dl-foryou">`) {
			t.Errorf("%q: no line names the visitor's computer", device)
		}
	}
}

// Invariant: every computer app that is a direct download carries the beta tag, whatever Windows' signing switch says, and the Mac App Store listing never does; a Mac visitor whose card is the App Store gets the direct download second, beside it, tagged beta, and nobody else gets that line
// Category: truth
// Attack: the page calls a beta download a finished app, or tags the App Store's reviewed app a beta
// Refused: the tag follows what each link is: a file from a release is a beta, the store listing isn't
func TestEveryDirectDownloadIsABeta(t *testing.T) {
	t.Cleanup(func() { setWindowsSigned(false) })
	for _, signed := range []bool{false, true} {
		setWindowsSigned(signed)
		for _, a := range DesktopApps() {
			if !beta(a) {
				t.Errorf("signed %v: %s isn't tagged beta", signed, a.OS)
			}
		}
		body := renderDownloadView(t, DownloadView{Desktop: DesktopApps()})
		if !strings.Contains(body, `<span class="dl-tag">Beta</span>`) {
			t.Errorf("signed %v: no beta tag on the page", signed)
		}
		if unsignedWindows(DesktopApp{OS: "windows"}) == signed {
			t.Errorf("signed %v: the unsigned note's rule", signed)
		}
	}
	// Each direct download's card and its versions heading carry the tag.
	releasedAll(t)
	all := renderDownloadView(t, DownloadView{Desktop: DesktopApps()})
	for _, os := range []string{"windows", "linux"} {
		card := all[strings.Index(all, `data-os="`+os+`"`):]
		if i := strings.Index(card, `<span class="dl-tag">Beta</span>`); i < 0 || i > strings.Index(card, "</div>") {
			t.Errorf("%s's card has no beta tag", os)
		}
	}
	if n := strings.Count(all[strings.Index(all, `id="versions"`):], `<span class="dl-tag">Beta</span>`); n < 4 {
		t.Errorf("%d beta tags in the versions, want one per direct download", n)
	}
	releasedMac13(t, "")
	MacAppStore = true
	var store DesktopApp
	for _, a := range DesktopApps() {
		if a.OS == "macos13" {
			store = a
		}
	}
	if !store.store() || beta(store) {
		t.Fatalf("the Mac App Store listing: store %v, beta %v", store.store(), beta(store))
	}
	// The macOS 12 file, for the Mac visitor's second line.
	apps := DesktopApps()
	for i := range apps {
		if apps[i].OS == "macos" {
			apps[i].URL = "https://github.com/kiff/tafs-macos/releases/download/v0.2/tafs-0.2.dmg"
		}
	}
	mac := renderDownloadView(t, DownloadView{Device: "macos", Desktop: apps})
	second := `<p class="k-small dl-alt"><a href="#macos12">` + MontereyLink + `</a> <span class="dl-tag">Beta</span></p>`
	if !strings.Contains(mac, second) {
		t.Error("a Mac visitor doesn't get the direct download second, tagged beta")
	}
	if i, j := strings.Index(mac, "Download on the Mac App Store"), strings.Index(mac, second); i < 0 || j < i {
		t.Error("the direct download isn't after the App Store")
	}
	for _, device := range []string{"windows", "linux", "ios", ""} {
		if strings.Contains(renderDownloadView(t, DownloadView{Device: device, Desktop: apps}), `class="k-small dl-alt"`) {
			t.Errorf("%q gets the Mac's second line", device)
		}
	}
}

// While Windows' installer isn't signed, what Windows asks before it runs is
// on Windows' card, under its button, in every language: read at the moment
// Windows asks, not in the footer. Once it's signed, the line is nowhere.
func TestWindowsLineIsOnItsCard(t *testing.T) {
	releasedAll(t)
	t.Cleanup(func() { setWindowsSigned(false) })
	for _, w := range allDownloadWords {
		setWindowsSigned(false)
		body := renderDownloadView(t, DownloadView{Desktop: DesktopApps(), W: w})
		line := `<p class="dl-warn">` + htmlEscape(w.note("windows", "")) + `</p>`
		i := strings.Index(body, `data-os="windows"`)
		if i < 0 {
			t.Fatalf("%s: no Windows card", w.Lang)
		}
		card := body[i:]
		if j := strings.Index(card[1:], `data-os="`); j >= 0 {
			card = card[:j+1]
		} else {
			card = card[:strings.Index(card, "</section>")]
		}
		button := strings.Index(card, `class="dl-get`)
		if button < 0 || strings.Index(card, line) < button {
			t.Errorf("%s: the unsigned line isn't under Windows' button", w.Lang)
		}
		if strings.Count(body, line) != 1 {
			t.Errorf("%s: the unsigned line is on the page %d times, want once, on the card", w.Lang, strings.Count(body, line))
		}
		setWindowsSigned(true)
		if body := renderDownloadView(t, DownloadView{Desktop: DesktopApps(), W: w}); strings.Contains(body, "dl-warn") {
			t.Errorf("%s: a signed installer still carries the unsigned line", w.Lang)
		}
	}
}

// The Chrome Web Store's and the App Store's badges are named in the page's
// language, each translation its own.
func TestStoreBadgesAreNamedInThePagesLanguage(t *testing.T) {
	for _, w := range allDownloadWords {
		body := renderDownloadView(t, DownloadView{AppStoreLive: true, Desktop: DesktopApps(), W: w})
		for _, alt := range []string{w.chromeAlt(), w.appStoreAlt()} {
			if !strings.Contains(body, `alt="`+htmlEscape(alt)+`"`) {
				t.Errorf("%s: no badge named %q", w.Lang, alt)
			}
		}
		if w.Lang != "en" && w.Lang != "" && (w.ChromeAlt == "" || w.ChromeAlt == downloadEN.ChromeAlt || w.AppStoreAlt == "" || w.AppStoreAlt == downloadEN.AppStoreAlt) {
			t.Errorf("%s: a badge is named in English", w.Lang)
		}
	}
}

// The footer carries the full trademark notice in every language, and its
// links: to the versions, to the macOS 12 app, to the release notes once a
// file is out, and to the prices.
func TestDownloadFooterHasTheFullNotice(t *testing.T) {
	releasedAll(t)
	for _, w := range allDownloadWords {
		body := renderDownloadView(t, DownloadView{Desktop: DesktopApps(), W: w})
		i := strings.Index(body, `<footer class="dl-foot">`)
		if i < 0 {
			t.Fatalf("%s: no footer", w.Lang)
		}
		foot := body[i : i+strings.Index(body[i:], "</footer>")]
		for _, want := range []string{
			htmlEscape(getFor(w.Lang).Notice),
			`<a href="#versions">` + htmlEscape(w.FootVersions) + `</a>`,
			`<a href="#macos12">` + MontereyLink + `</a>`,
			`<a href="#release-notes">` + htmlEscape(w.FootNotes) + `</a>`,
			`<a href="` + w.pricingHref() + `">` + htmlEscape(w.FootCost) + `</a>`,
		} {
			if !strings.Contains(foot, want) {
				t.Errorf("%s: the footer lacks %q", w.Lang, want)
			}
		}
	}
}

// Each file's version, size and SHA-256, how to check it, Linux's signed
// SHA256SUMS, the macOS 12 app's note and download, and each release's notes
// are still on the page, further down, where the footer's links lead.
func TestTheVersionsAreStillOnThePage(t *testing.T) {
	releasedAll(t)
	body := renderDownloadView(t, DownloadView{Device: "linux", Desktop: DesktopApps()})
	i := strings.Index(body, `id="versions"`)
	if i < 0 {
		t.Fatal("no versions section")
	}
	versions := body[i:]
	for _, want := range []string{
		"Version v1.1.0 · 16 MB", "Version v0.2 · 16 MB",
		"SHA-256: <code>" + releaseSHA + "</code>",
		"Check that the file&#39;s SHA-256 matches before you open it.",
		"SHA256SUMS is signed with the release key <code>" + LinuxReleaseKey + "</code>",
		"To approve with a security key, Linux needs libfido2.",
		`id="macos12"`, "Signed with Apple&#39;s Developer ID and notarized by Apple.",
		`href="https://github.com/kiff/tafs-macos/releases/download/v0.2/tafs-0.2.dmg" class="dl-get">Download for macOS 12</a>`,
		`id="release-notes"`,
		`href="https://github.com/kiff/tafs-windows/releases/tag/v1.1.0"`,
		`href="https://github.com/kiff/tafs-linux/releases/tag/v1.1.0"`,
		`href="https://github.com/kiff/tafs-macos/releases/tag/v0.2"`,
	} {
		if !strings.Contains(versions, want) {
			t.Errorf("the versions lack %q", want)
		}
	}
	if n := strings.Count(versions, "<code>"+releaseSHA+"</code>"); n != 3 {
		t.Errorf("%d SHA-256s in the versions, want 3 (Windows, Linux, macOS 12)", n)
	}
	// Windows' unsigned line is in the footer, once.
	if n := strings.Count(body, "This beta isn&#39;t signed yet."); n != 1 || strings.Index(body, "This beta isn&#39;t signed yet.") > i {
		t.Errorf("Windows' unsigned line shows %d times, or not in the footer", n)
	}
}

func TestReleaseNotes(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/kiff/tafs/releases/download/mac-v1.0.0/tafs-mac-1.0.0.dmg": "https://github.com/kiff/tafs/releases/tag/mac-v1.0.0",
		"https://kiff.dev/download/tafs.msix":                                          "",
		"https://github.com/kiff/tafs/releases/download/":                              "",
	} {
		if got := releaseNotes(DesktopApp{URL: url}); got != want {
			t.Errorf("%s: %q, want %q", url, got, want)
		}
	}
}

// Each of the page's 8 languages has every new line, in its own words, and
// renders it; the "for you" line names the computer, with no placeholder left.
func TestDownloadNewLinesInEveryLanguage(t *testing.T) {
	releasedAll(t)
	for _, w := range allDownloadWords {
		lines := map[string]string{
			"Lead": w.Lead, "StartHere": w.StartHere, "PhoneTitle": w.PhoneTitle, "PhoneBody": w.PhoneBody,
			"QRCaption": w.QRCaption, "WatchTitle": w.WatchTitle, "ComputerTitle": w.ComputerTitle,
			"Beta": w.Beta, "BrowserTitle": w.BrowserTitle,
			"FootVersions": w.FootVersions, "FootNotes": w.FootNotes, "FootCost": w.FootCost,
		}
		body := renderDownloadView(t, DownloadView{Device: "windows", Desktop: DesktopApps(), W: w})
		for name, line := range lines {
			if line == "" {
				t.Errorf("%s: %s is empty", w.Lang, name)
				continue
			}
			if !strings.Contains(body, htmlEscape(line)) {
				t.Errorf("%s: %s %q isn't on the page", w.Lang, name, line)
			}
		}
		if !strings.Contains(w.ForYou, "{os}") {
			t.Errorf("%s: ForYou %q has no {os}", w.Lang, w.ForYou)
		}
		forYou := htmlEscape(strings.ReplaceAll(w.ForYou, "{os}", "Windows"))
		if !strings.Contains(body, `<span class="dl-foryou">`+forYou+`</span>`) || strings.Contains(body, "{os}") {
			t.Errorf("%s: the for-you line isn't %q", w.Lang, forYou)
		}
		if w.Lang != "en" {
			for name, line := range lines {
				if en := map[string]string{"Lead": downloadEN.Lead, "PhoneBody": downloadEN.PhoneBody, "QRCaption": downloadEN.QRCaption}[name]; en != "" && line == en {
					t.Errorf("%s: %s is the English", w.Lang, name)
				}
			}
		}
	}
}

// The pricing link goes to the pricing page in the page's language, which
// every download language has, so none of them says "in English".
func TestDownloadLinksPricingInItsLanguage(t *testing.T) {
	for _, w := range allDownloadWords {
		lang := w.Lang
		want := "/" + lang + "/tafs/pricing"
		if lang == "en" || lang == "" {
			want = "/tafs/pricing"
		}
		if got := w.pricingHref(); got != want {
			t.Errorf("%s: pricing at %q, want %q", lang, got, want)
		}
	}
}

// Once Windows' installer is signed, its card says who signed it, under its
// button, by the name Windows shows as the publisher, in every language, as
// macOS 12's line says Apple's notarization.
func TestWindowsSignedLineIsOnItsCard(t *testing.T) {
	releasedAll(t)
	t.Cleanup(func() { setWindowsSigned(false) })
	setWindowsSigned(true)
	for _, w := range allDownloadWords {
		got := w.note("windows", "")
		if !strings.Contains(got, "Kiff Agents OÜ") || !strings.Contains(got, "Microsoft") {
			t.Errorf("%s: the signed line %q doesn't name Kiff Agents OÜ and Microsoft", w.Lang, got)
		}
		body := renderDownloadView(t, DownloadView{Desktop: DesktopApps(), W: w})
		line := `<p class="dl-sign">` + htmlEscape(got) + `</p>`
		i := strings.Index(body, `data-os="windows"`)
		if i < 0 {
			t.Fatalf("%s: no Windows card", w.Lang)
		}
		card := body[i:]
		if j := strings.Index(card[1:], `data-os="`); j >= 0 {
			card = card[:j+1]
		}
		if button := strings.Index(card, `class="dl-get`); button < 0 || strings.Index(card, line) < button {
			t.Errorf("%s: the signed line isn't under Windows' button", w.Lang)
		}
		if strings.Count(body, line) != 1 {
			t.Errorf("%s: the signed line is on the page %d times, want once", w.Lang, strings.Count(body, line))
		}
	}
	setWindowsSigned(false)
	if body := renderDownloadView(t, DownloadView{Desktop: DesktopApps()}); strings.Contains(body, `class="dl-sign"`) {
		t.Error("an unsigned installer carries the signed line")
	}
}
