package pages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/content/desktop"
)

// macDMG is the Catalyst app's dmg as kiff/tafs publishes it ("mac-v…"),
// which the macOS 13 row offers while the App Store listing isn't live.
const macDMG = "https://github.com/kiff/tafs/releases/download/mac-v1.0/tafs-mac-1.0.dmg"

// releasedMac13 reads a fake GitHub where kiff/tafs carries a published
// mac-v1.0 release with its dmg, and holds back what notAvailable names.
func releasedMac13(t *testing.T, notAvailable string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/kiff/tafs/releases" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`[{"tag_name": "mac-v1.0", "draft": false, "prerelease": false, "assets": [{"name": "tafs-mac-1.0.dmg",
		  "size": 15597295, "digest": "sha256:` + releaseSHA + `", "browser_download_url": "` + macDMG + `"}]}]`))
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(desktop.ResetForTest)
	t.Cleanup(func() { MacAppStore = false })
	if err := (&desktop.Source{API: srv.URL}).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	desktop.HoldNotAvailable(notAvailable)
}

func mac13(t *testing.T) DesktopApp {
	t.Helper()
	for _, a := range DesktopApps() {
		if a.OS == "macos13" {
			return a
		}
	}
	t.Fatal("no macOS 13 row")
	return DesktopApp{}
}

// Off, the macOS 13 row is the dmg its release gives, as before.
func TestMac13RowIsItsReleaseWhileTheStoreIsOff(t *testing.T) {
	releasedMac13(t, "")
	if a := mac13(t); a.State != desktop.StateAvailable || a.URL != macDMG || a.Version != "mac-v1.0" || a.SHA256 != releaseSHA {
		t.Fatalf("store off: %+v", a)
	}
	html := renderDownload(t, downloadEN)
	if !strings.Contains(html, `href="`+macDMG+`"`) || strings.Contains(html, `href="`+AppStoreURL+`" class="dl-get`) || strings.Contains(html, ">"+downloadEN.MacAppStore+"<") {
		t.Error("store off: the dmg isn't offered, or the store's button shows")
	}
}

// On, the macOS 13 row is the App Store listing, which sells the current
// build: it names the store, links it, and offers no dmg, version, size or
// digest, though kiff/tafs still carries mac-v1.0.
func TestMac13RowIsTheAppStoreWhileItIsLive(t *testing.T) {
	releasedMac13(t, "")
	MacAppStore = true
	a := mac13(t)
	if a.State != desktop.StateAvailable || a.URL != AppStoreURL || a.Version != "" || a.Size != 0 || a.SHA256 != "" {
		t.Fatalf("store on: %+v", a)
	}
	html := renderDownload(t, downloadEN)
	for _, want := range []string{`href="` + AppStoreURL + `"`, ">Download on the Mac App Store<", `data-os="macos13" data-state="available" data-version="" data-size="0" data-sha256=""`} {
		if !strings.Contains(html, want) {
			t.Errorf("store on: missing %q", want)
		}
	}
	// The card and All versions both link the listing; release notes don't
	// name it, as the listing is no release.
	if n := strings.Count(html, `href="`+AppStoreURL+`" class="dl-get dl-get-store`); n != 2 {
		t.Errorf("store on: %d store buttons, want the card's and All versions'", n)
	}
	if strings.Contains(html, `id="release-notes"`) {
		t.Error("store on: release notes for the listing, the only computer out")
	}
	for _, not := range []string{macDMG, "mac-v1.0", releaseSHA} {
		if strings.Contains(html, not) {
			t.Errorf("store on: the dmg's %q is still on the page", not)
		}
	}
}

// A macOS 13 row held back by the deploy stays not available, store or not.
func TestMac13HeldBackStaysNotAvailableWithTheStoreOn(t *testing.T) {
	releasedMac13(t, "macos13")
	MacAppStore = true
	if a := mac13(t); a.State != desktop.StateNotAvailable || a.URL != "" {
		t.Fatalf("held back: %+v", a)
	}
}

// The store's button is each language's own, never the English standing in,
// and always names the Mac App Store, the mark Apple's badge gives it.
func TestMacAppStoreButtonInEveryLanguage(t *testing.T) {
	if downloadEN.MacAppStore == "" {
		t.Fatal("no English button")
	}
	for _, w := range downloadByLang {
		if w.Lang == "en" {
			continue
		}
		if w.MacAppStore == "" || w.MacAppStore == downloadEN.MacAppStore || !strings.Contains(w.MacAppStore, "Mac App Store") {
			t.Errorf("%s: button %q", w.Lang, w.MacAppStore)
		}
	}
}

// The store's button shows the Mac App Store, a mark of its own beside the
// App Store, so the footer's trademark notice names it, in every language.
func TestTheNoticeNamesTheMacAppStoreWhenItsButtonShows(t *testing.T) {
	releasedMac13(t, "")
	MacAppStore = true
	for _, w := range allDownloadWords {
		body := renderDownloadView(t, DownloadView{Desktop: DesktopApps(), W: w})
		if !strings.Contains(body, ">"+htmlEscape(w.macAppStore())+"<") {
			t.Fatalf("%s: no store button: the test reads nothing", w.Lang)
		}
		i := strings.Index(body, `<footer class="dl-foot">`)
		if i < 0 {
			t.Fatalf("%s: no footer", w.Lang)
		}
		foot := body[i : i+strings.Index(body[i:], "</footer>")]
		if notice := getFor(w.Lang).Notice; !strings.Contains(notice, "Mac App Store") || !strings.Contains(foot, htmlEscape(notice)) {
			t.Errorf("%s: the footer's notice doesn't name the Mac App Store", w.Lang)
		}
	}
}
