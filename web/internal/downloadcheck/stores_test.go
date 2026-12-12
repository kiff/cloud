package downloadcheck

import (
	"html"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/content/stores"
	"github.com/kiff/cloud/web/internal/pages"
)

var at = time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)

func held(wear bool, countries int) {
	stores.Hold(stores.State{Version: 1, ReadAt: at,
		Play:     stores.Play{ReadAt: at, Phone: stores.App{Live: true, Version: "1.2.6"}, Wear: stores.App{Live: wear, Version: map[bool]string{true: "0.4.12"}[wear]}, Countries: countries},
		AppStore: stores.AppStore{ReadAt: at, IPhone: stores.App{Live: true, Version: "1.3"}, Mac: stores.App{Live: true, Version: "1.3"}}}, at)
}

// Tonight's misses, as the live pages had them: "Soon on Google Play" for a
// Wear app that's live, and 108 countries where Play gives 110.
func TestTonightsStoreMissesAreFound(t *testing.T) {
	t.Cleanup(stores.Reset)
	held(true, 110)
	page := `<p class="small">Android: on Google Play in 108 countries and regions. iPhone and iPad: on the App Store.</p>` +
		`<div class="dl-watch dl-os-wearos" aria-disabled="true"><span class="dl-watch-state">Soon on Google Play</span></div>`
	got := storeFindings("en", "/tafs", page)
	if len(got) != 2 || !strings.Contains(got[0].What, "line under Get it") || !strings.Contains(got[1].What, "Wear OS card") {
		t.Fatalf("findings %+v", got)
	}
	// The page as the data says it: nothing found.
	ok := `<p class="small">` + pages.SmallLine("en") + `</p><a class="dl-watch dl-watch-live dl-os-wearos" href="x"></a>`
	if f := storeFindings("en", "/tafs", ok); len(f) != 0 {
		t.Fatalf("a page that matches: %+v", f)
	}
}

func TestASiteThatStoppedReadingIsFound(t *testing.T) {
	h := http.Header{}
	h.Set("X-Kiff-Data-Read", "releases="+at.Add(-5*time.Minute).Format(time.RFC3339)+"; stores="+at.Add(-2*time.Hour).Format(time.RFC3339))
	got := siteReadFindings("en", "/tafs/download", h, at, true, true)
	if len(got) != 1 || !strings.Contains(got[0].What, "stores") {
		t.Fatalf("findings %+v", got)
	}
	// "never": the site hasn't read the stores since it started.
	h.Set("X-Kiff-Data-Read", "releases="+at.Format(time.RFC3339)+"; stores=never")
	if got := siteReadFindings("fr", "/fr/tafs/download", h, at, true, true); len(got) != 1 || got[0].Got != "never" {
		t.Fatalf("never read: %+v", got)
	}
	// A site from before the header says nothing about its reads.
	if got := siteReadFindings("fr", "/fr/tafs/download", http.Header{}, at, true, true); len(got) != 0 {
		t.Fatalf("no header: %+v", got)
	}
	if got := siteReadFindings("fr", "/fr/tafs/download", http.Header{}, at, false, false); len(got) != 0 {
		t.Fatalf("nothing read, nothing to say: %+v", got)
	}
}

// The Wear OS card's line follows the same data as the page: with the stores
// unread, a "Soon" is found (the live miss of 12 Dec, in every language) and no
// line passes; with them read and Wear OS not live, "Soon" passes and no line
// is found.
func TestTheWearCardsLineIsCheckedAgainstTheData(t *testing.T) {
	t.Cleanup(stores.Reset)
	card := func(line string) string {
		if line == "" {
			return `<div class="dl-watch dl-os-wearos" aria-disabled="true"><b class="dl-watch-name">Wear OS</b></div>`
		}
		return `<div class="dl-watch dl-os-wearos" aria-disabled="true"><b class="dl-watch-name">Wear OS</b><span class="dl-watch-state">` + line + `</span></div>`
	}
	for _, lang := range []string{"en", "de", "es", "fr", "it", "nl", "pl", "pt"} {
		stores.Reset()
		held(false, 110)
		soon := pages.WearSoon(lang)
		if soon == "" {
			t.Fatalf("%s: read and not live, the pages say no line", lang)
		}
		stores.Reset()
		if got := storeFindings(lang, "/tafs", card(html.EscapeString(soon))); len(got) != 1 || !strings.Contains(got[0].What, "Wear OS card's line") {
			t.Errorf("%s, not read: a Soon passed: %+v", lang, got)
		}
		if got := storeFindings(lang, "/tafs", card("")); len(got) != 0 {
			t.Errorf("%s, not read: no line was found: %+v", lang, got)
		}

		held(false, 110)
		if got := storeFindings(lang, "/tafs", card(html.EscapeString(soon))); len(got) != 0 {
			t.Errorf("%s, read, not live: Soon was found: %+v", lang, got)
		}
		if got := storeFindings(lang, "/tafs", card("")); len(got) != 1 {
			t.Errorf("%s, read, not live: no line passed: %+v", lang, got)
		}
	}
}
