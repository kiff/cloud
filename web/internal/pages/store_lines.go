package pages

import (
	"fmt"
	"strings"

	"github.com/kiff/cloud/web/internal/content/desktop"
	"github.com/kiff/cloud/web/internal/content/stores"
)

// What the pages say of the stores and of Windows' signature comes from data
// once it has been read: stores.json (package stores) for Google Play and the
// App Store, and the Windows release's own release.json (package desktop) for
// its signature. Until the site has read stores.json once, each store line
// falls back to the deploy's switch (KIFF_WATCH_LIVE, KIFF_APP_STORE_LIVE), as
// the pages said before, and the country count is left out, so a line never
// says a number nobody read.

// wearLive is whether Wear OS's card links Google Play.
func wearLive() bool {
	if s, ok := stores.Now(); ok {
		return s.Play.Wear.Live
	}
	return WatchLive
}

// wearSoon is the Wear OS card's line while the card doesn't link Google Play:
// "Soon" only once stores.json has been read and says the app isn't live there.
// Read and live, the card links Google Play and needs no line.
// Until it's read, the card says nothing of when, so it never says "Soon" of an
// app that is already out (the deploy's switch can't say which).
func wearSoon(soon string) string {
	if s, ok := stores.Now(); ok && !s.Play.Wear.Live {
		return soon
	}
	return ""
}

// macAppStoreLive is whether the macOS 13 row is the Mac App Store listing.
func macAppStoreLive() bool {
	if s, ok := stores.Now(); ok {
		return s.AppStore.Mac.Live
	}
	return MacAppStore
}

// IPhoneLive is whether the App Store badge links the iPhone and iPad app's
// listing; fallback is the deploy's switch, used until stores.json is read.
// The handlers ask it on each request, so the badge follows the data.
func IPhoneLive(fallback bool) bool {
	if s, ok := stores.Now(); ok {
		return s.AppStore.IPhone.Live
	}
	return fallback
}

// windowsSigned is whether Windows' published installer is signed: its
// release's release.json, once a release is offered; else the deploy's switch
// (KIFF_WINDOWS_SIGNED), as before releases were read.
func windowsSigned() bool {
	if state, r := desktop.Of("windows"); state == desktop.StateAvailable {
		return r.Signed
	}
	return WindowsSigned
}

// playCountries is how many countries Google Play offers the phone app in,
// when stores.json says it's published there.
func playCountries() (int, bool) {
	s, ok := stores.Now()
	if !ok || !s.Play.Phone.Live || s.Play.Countries <= 0 {
		return 0, false
	}
	return s.Play.Countries, true
}

// smallParts are "Get it"'s line under the heading, in parts, so each store's
// part follows the data: Google Play with its country count (or without one
// until it's read), the App Store, the Mac App Store when its listing is live,
// the computers' direct downloads (a beta, as their releases say), and Windows
// signed or not.
// A store stores.json says isn't live drops out of the line, so the line never
// says what nobody read; until stores.json is read, each part is as before.
type smallParts struct {
	play, playNoCount, iphone, macStore, computers, winSigned, winUnsigned string
}

var smallByLang = map[string]smallParts{
	"en": {"Android: on Google Play in %d countries and regions.", "Android: on Google Play.", "iPhone and iPad: on the App Store.", "Mac: on the Mac App Store.", "macOS and Linux: a beta download, everywhere.", "Windows: a beta, signed.", "Windows: a beta, not yet signed."},
	"de": {"Android: bei Google Play in %d Ländern und Regionen.", "Android: bei Google Play.", "iPhone und iPad: im App Store.", "Mac: im Mac App Store.", "macOS und Linux: eine Beta als Download, überall.", "Windows: eine Beta, signiert.", "Windows: eine Beta, noch nicht signiert."},
	"es": {"Android: en Google Play en %d países y regiones.", "Android: en Google Play.", "iPhone y iPad: en el App Store.", "Mac: en el Mac App Store.", "macOS y Linux: una beta para descargar, en todas partes.", "Windows: una beta, firmada.", "Windows: una beta, aún no firmada."},
	"fr": {"Android : sur Google Play dans %d pays et régions.", "Android : sur Google Play.", "iPhone et iPad : sur l'App Store.", "Mac : sur le Mac App Store.", "macOS et Linux : une bêta en téléchargement, partout.", "Windows : une bêta, signée.", "Windows : une bêta, pas encore signée."},
	"it": {"Android: su Google Play in %d paesi e regioni.", "Android: su Google Play.", "iPhone e iPad: sull'App Store.", "Mac: sul Mac App Store.", "macOS e Linux: una beta da scaricare, ovunque.", "Windows: una beta, firmata.", "Windows: una beta, non ancora firmata."},
	"nl": {"Android: op Google Play in %d landen en regio's.", "Android: op Google Play.", "iPhone en iPad: in de App Store.", "Mac: in de Mac App Store.", "macOS en Linux: een bèta als download, overal.", "Windows: een bèta, ondertekend.", "Windows: een bèta, nog niet ondertekend."},
	"pl": {"Android: w Google Play w %d krajach i regionach.", "Android: w Google Play.", "iPhone i iPad: w App Store.", "Mac: w Mac App Store.", "macOS i Linux: wersja beta do pobrania, wszędzie.", "Windows: wersja beta, podpisana.", "Windows: wersja beta, jeszcze niepodpisana."},
	"pt": {"Android: no Google Play em %d países e regiões.", "Android: no Google Play.", "iPhone e iPad: na App Store.", "Mac: na Mac App Store.", "macOS e Linux: uma beta para transferir, em todo o lado.", "Windows: uma beta, assinada.", "Windows: uma beta, ainda não assinada."},
}

// smallLine is the line in lang, from the data as it stands.
func smallLine(lang string) string {
	p, ok := smallByLang[lang]
	if !ok {
		p = smallByLang["en"]
	}
	s, read := stores.Now()
	var parts []string
	if n, ok := playCountries(); ok {
		parts = append(parts, fmt.Sprintf(p.play, n))
	} else if !read || s.Play.Phone.Live {
		parts = append(parts, p.playNoCount)
	}
	if !read || s.AppStore.IPhone.Live {
		parts = append(parts, p.iphone)
	}
	if macAppStoreLive() {
		parts = append(parts, p.macStore)
	}
	parts = append(parts, p.computers)
	if windowsSigned() {
		parts = append(parts, p.winSigned)
	} else {
		parts = append(parts, p.winUnsigned)
	}
	return strings.Join(parts, " ")
}

// SmallLine is "Get it"'s line under the heading in lang, as the pages draw it
// now: for the download check.
func SmallLine(lang string) string { return smallLine(lang) }

// WearLive is whether Wear OS's card links Google Play now: for the download
// check.
func WearLive() bool { return wearLive() }
