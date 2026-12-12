package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/content/stores"
)

// "Get it"'s line says only the stores stores.json says are live: a store
// it says isn't drops out of the line, in every language, and until the file
// is read each part is as before.
func TestTheLineUnderGetItSaysOnlyLiveStores(t *testing.T) {
	t.Cleanup(stores.Reset)
	at := time.Now().UTC()
	hold := func(phone, iphone bool, countries int) {
		stores.Hold(stores.State{Version: 1, ReadAt: at,
			Play:     stores.Play{ReadAt: at, Phone: stores.App{Live: phone}, Countries: countries},
			AppStore: stores.AppStore{ReadAt: at, IPhone: stores.App{Live: iphone}}}, at)
	}
	for lang, p := range smallByLang {
		stores.Reset()
		if got := smallLine(lang); !strings.HasPrefix(got, p.playNoCount+" "+p.iphone+" "+p.computers+" ") {
			t.Errorf("%s, not read yet: %q", lang, got)
		}

		hold(true, true, 110)
		if got := smallLine(lang); !strings.Contains(got, strings.Replace(p.play, "%d", "110", 1)+" "+p.iphone+" ") {
			t.Errorf("%s, both live: %q", lang, got)
		}

		hold(false, true, 0)
		if got := smallLine(lang); strings.Contains(got, p.playNoCount) || strings.Contains(got, strings.SplitN(p.play, "%d", 2)[0]) || !strings.HasPrefix(got, p.iphone+" ") {
			t.Errorf("%s, Play not live: Android still said, or the line doesn't start with the iPhone: %q", lang, got)
		}

		hold(true, false, 110)
		if got := smallLine(lang); strings.Contains(got, p.iphone) {
			t.Errorf("%s, the App Store not live: still said: %q", lang, got)
		}

		hold(false, false, 0)
		if got := smallLine(lang); !strings.HasPrefix(got, p.computers+" ") {
			t.Errorf("%s, neither live: %q", lang, got)
		}
	}
}

// The Wear OS card never says "Soon" of an app nobody has read: until
// stores.json is read, the card says nothing of when, in every language, even
// with the deploy's switch off; once it's read and says Wear OS isn't live, the
// card says "Soon"; once it says it's live, the card links Google Play.
func TestTheWearCardSaysSoonOnlyWhenStoresSayItIsNotLive(t *testing.T) {
	t.Cleanup(stores.Reset)
	WatchLive = false
	at := time.Now().UTC()
	hold := func(wear bool) {
		stores.Hold(stores.State{Version: 1, ReadAt: at,
			Play: stores.Play{ReadAt: at, Phone: stores.App{Live: true}, Wear: stores.App{Live: wear}, Countries: 110}}, at)
	}
	// /tafs draws the same card as /tafs/download.
	tafsPage := func(lang string) string {
		t.Helper()
		page := Tafs
		if lang != "en" {
			var ok bool
			if page, ok = Translation(lang, "/tafs"); !ok {
				t.Fatalf("/tafs isn't served in %s", lang)
			}
		}
		var b bytes.Buffer
		if err := page(OfferLinks{}).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	for _, w := range allDownloadWords {
		soon := getFor(w.Lang).WearOS

		stores.Reset()
		if html := renderDownload(t, w); strings.Contains(html, soon) {
			t.Errorf("%s, not read yet: the Wear OS card says %q", w.Lang, soon)
		}
		if html := tafsPage(w.Lang); strings.Contains(html, soon) {
			t.Errorf("%s /tafs, not read yet: the Wear OS card says %q", w.Lang, soon)
		}

		hold(false)
		if html := renderDownload(t, w); !strings.Contains(html, soon) {
			t.Errorf("%s, read and not live: the Wear OS card doesn't say %q", w.Lang, soon)
		}
		if html := tafsPage(w.Lang); !strings.Contains(html, soon) {
			t.Errorf("%s /tafs, read and not live: the Wear OS card doesn't say %q", w.Lang, soon)
		}

		hold(true)
		if html := renderDownload(t, w); strings.Contains(html, soon) {
			t.Errorf("%s, read and live: the Wear OS card says %q", w.Lang, soon)
		}
		var buf bytes.Buffer
		if err := Download(DownloadView{Device: "macos", Desktop: DesktopApps(), W: w, PlayURL: "https://play.google.com/store/apps/details?id=dev.kiff.tafs"}).Render(context.Background(), &buf); err != nil {
			t.Fatal(err)
		}
		html := buf.String()
		if strings.Contains(html, soon) || !strings.Contains(html, "dl-watch-live dl-os-wearos") {
			t.Errorf("%s, read and live: the Wear OS card doesn't link Google Play, or still says %q", w.Lang, soon)
		}
	}
}

// The direct downloads are betas, as their own releases say, and the line says
// so in every language; the Mac App Store's app isn't, so it's named apart,
// only while stores.json says its listing is live.
func TestTheLineUnderGetItSaysTheDirectDownloadsAreBetas(t *testing.T) {
	t.Cleanup(stores.Reset)
	at := time.Now().UTC()
	hold := func(mac bool) {
		stores.Hold(stores.State{Version: 1, ReadAt: at,
			Play:     stores.Play{ReadAt: at, Phone: stores.App{Live: true}, Countries: 110},
			AppStore: stores.AppStore{ReadAt: at, IPhone: stores.App{Live: true}, Mac: stores.App{Live: mac}}}, at)
	}
	for lang, p := range smallByLang {
		if !strings.Contains(strings.ToLower(p.computers), "beta") && !strings.Contains(strings.ToLower(p.computers), "bêta") && !strings.Contains(strings.ToLower(p.computers), "bèta") {
			t.Errorf("%s: the direct downloads aren't called a beta: %q", lang, p.computers)
		}
		if strings.Contains(strings.ToLower(p.macStore), "beta") {
			t.Errorf("%s: the Mac App Store's app is called a beta: %q", lang, p.macStore)
		}
		hold(true)
		if got := smallLine(lang); !strings.Contains(got, p.iphone+" "+p.macStore+" "+p.computers+" ") {
			t.Errorf("%s, the Mac App Store live: %q", lang, got)
		}
		hold(false)
		if got := smallLine(lang); strings.Contains(got, p.macStore) {
			t.Errorf("%s, the Mac App Store not live: still said: %q", lang, got)
		}
	}
}
