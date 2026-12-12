package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/content/llmstxt"
	"github.com/kiff/cloud/web/internal/pages"
)

// ldScripts are a page's JSON-LD elements, parsed.
var ldScript = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)

func ldObjects(t *testing.T, body string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, m := range ldScript.FindAllStringSubmatch(body, -1) {
		var v map[string]any
		if err := json.Unmarshal([]byte(m[1]), &v); err != nil {
			t.Fatalf("JSON-LD that isn't JSON: %v\n%s", err, m[1])
		}
		out = append(out, v)
	}
	return out
}

func serveLD(t *testing.T, h http.Handler, path, ua string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("User-Agent", ua)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d", path, rec.Code)
	}
	return rec.Body.String()
}

// Invariant: /tafs, /tafs/download and /tafs/pricing carry the tafs app's structured data beside the site's KIFF Organization: a SoftwareApplication named tafs, a business application on iOS, iPadOS, Android, macOS, Windows and Linux, published by KIFF, with the official description and today's three plans from the site's own prices, and the store listings that are live; another page carries none of it
// Category: truth
// Attack: the app's data says a price, a platform or a store the pages don't, or claims a rating, or a page closes its script element from inside the data
// Refused: the data is built from the price table and the live store links only, and no "<" reaches the head inside it
func TestTheTafsPagesSayWhatTheAppIs(t *testing.T) {
	o := OfferLinks{PlayURL: "https://play.google.com/store/apps/details?id=dev.kiff.tafs"}
	for _, c := range []struct {
		path string
		h    http.Handler
	}{
		{"/tafs", Tafs(o)},
		{"/tafs/download", Download(o, false)},
		{"/tafs/pricing", TafsPricing(o)},
	} {
		body := serveLD(t, c.h, c.path, "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)")
		var app map[string]any
		org := false
		for _, v := range ldObjects(t, body) {
			if v["@type"] == "SoftwareApplication" && v["name"] == "tafs" {
				app = v
			}
			if g, ok := v["@graph"].([]any); ok {
				for _, n := range g {
					if m, _ := n.(map[string]any); m["@id"] == "https://kiff.dev/#org" {
						org = true
					}
				}
			}
		}
		if app == nil || !org {
			t.Fatalf("%s: tafs app %v, KIFF's Organization %v", c.path, app != nil, org)
		}
		want := map[string]any{
			"@id": "https://kiff.dev/tafs#app", "applicationCategory": "BusinessApplication",
			"operatingSystem": "iOS, iPadOS, Android, macOS, Windows, Linux", "url": "https://kiff.dev/tafs",
			"downloadUrl": "https://kiff.dev/tafs/download", "description": pages.TafsAppDescription,
		}
		for k, v := range want {
			if app[k] != v {
				t.Errorf("%s: %s is %v, want %v", c.path, k, app[k], v)
			}
		}
		if p, _ := app["publisher"].(map[string]any); p["@id"] != "https://kiff.dev/#org" || p["name"] != "KIFF" || p["@type"] != "Organization" {
			t.Errorf("%s: publisher %v", c.path, app["publisher"])
		}
		offers, _ := app["offers"].([]any)
		var got []string
		for _, x := range offers {
			m, _ := x.(map[string]any)
			got = append(got, m["name"].(string)+" "+m["price"].(string)+" "+m["priceCurrency"].(string))
		}
		// From the price table /tafs/pricing renders, never a copy of it.
		euros := func(c int) string { return fmt.Sprintf("%d.%02d", c/100, c%100) }
		wantOffers := "Solo " + euros(pages.TafsSoloCents) + " EUR; Solo Plus " + euros(pages.TafsSoloPlusCents) + " EUR; Solo Max " + euros(pages.TafsSoloMaxCents) + " EUR"
		if strings.Join(got, "; ") != wantOffers {
			t.Errorf("%s: offers %v, want %s", c.path, got, wantOffers)
		}
		// The App Store isn't live here, so only Google Play is linked.
		if s, _ := app["sameAs"].([]any); len(s) != 1 || s[0] != o.PlayURL {
			t.Errorf("%s: sameAs %v", c.path, app["sameAs"])
		}
		for _, claim := range []string{"aggregateRating", "review", "award"} {
			if _, ok := app[claim]; ok {
				t.Errorf("%s: claims %s", c.path, claim)
			}
		}
	}
	// With the App Store live, its listing joins.
	live := ldObjects(t, serveLD(t, Download(o, true), "/tafs/download", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)"))
	found := false
	for _, v := range live {
		if s, ok := v["sameAs"].([]any); ok && v["name"] == "tafs" {
			for _, u := range s {
				found = found || u == pages.AppStoreURL
			}
		}
	}
	if pages.IPhoneLive(true) && !found {
		t.Error("the App Store is live and isn't linked")
	}
	// llms.txt says the same description, word for word.
	if !strings.Contains(llmstxt.Content(), "> "+pages.TafsAppDescription+"\n") {
		t.Error("llms.txt doesn't lead with the official description")
	}
	// A translated /tafs page carries it too.
	for _, r := range TranslatedRoutes() {
		if r.Page != "/tafs" {
			continue
		}
		found := false
		for _, v := range ldObjects(t, serveLD(t, Translated(r.Lang, r.Page, o), r.Path, "")) {
			found = found || v["name"] == "tafs"
		}
		if !found {
			t.Errorf("%s doesn't carry the tafs app's data", r.Path)
		}
	}
	// Another page carries none of it.
	if strings.Contains(serveLD(t, TafsWatch(), "/tafs/watch", ""), `"name":"tafs"`) {
		t.Error("/tafs/watch carries the tafs app's data")
	}
}
