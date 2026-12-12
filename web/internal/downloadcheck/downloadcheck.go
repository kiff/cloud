// Package downloadcheck checks that the live /tafs/download shows what the
// computers' published releases say it should: each computer's row (available
// with its version, size and SHA-256, coming soon, or not available) and the
// page's meta, og and twitter description.
//
// It computes what the page should show with the page's own code: package
// desktop reads the same releases the site reads, under the same rules, and
// package pages builds the rows (DesktopApps) and the description
// (DownloadDescription). So there is no second data source and no list of
// computers of its own.
package downloadcheck

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kiff/cloud/web/internal/content/desktop"
	"github.com/kiff/cloud/web/internal/content/stores"
	"github.com/kiff/cloud/web/internal/pages"
)

// DefaultGrace is how long a release just published may be missing from the
// page before it counts as a mismatch: the site reads the releases again
// every 10 minutes.
const DefaultGrace = 15 * time.Minute

// Config is one check.
type Config struct {
	// Site is the site's root, e.g. "https://kiff.dev".
	Site string
	// Langs are the page's languages to check; "en" is /tafs/download, any
	// other /<lang>/tafs/download.
	Langs []string
	// Releases is the deploy's KIFF_DESKTOP_RELEASES == "on". Off, the site
	// reads nothing and every computer is coming soon, so that is expected.
	Releases bool
	// NotAvailable is the deploy's KIFF_DESKTOP_NOT_AVAILABLE.
	NotAvailable string
	// GitHubAPI is GitHub's API root; empty is api.github.com.
	GitHubAPI string
	// Token, when set, is sent to GitHub for its higher rate limit.
	Token string
	// Client fetches the page and the releases; nil is a 15-second client.
	Client *http.Client
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Grace is DefaultGrace when zero.
	Grace time.Duration
	// Stores is the deploy's KIFF_STORE_STATE == "on": the site reads
	// stores.json, so the check reads it too, and checks /tafs's line and the
	// Wear OS card against it, and that neither store's read is stale.
	Stores bool
	// Stale is how old a store's own read (stores.json's read_at) may be;
	// zero is DefaultStale.
	Stale time.Duration
}

// DefaultStale is how old a store's read in stores.json may be before it's a
// finding: store-state.yml runs hourly, so three missed runs.
const DefaultStale = 3 * time.Hour

// SiteStale is how long ago the site may have last read the releases or the
// stores (X-Kiff-Data-Read): it reads every 10 minutes.
const SiteStale = 30 * time.Minute

// Finding is one thing the live page shows differently from the releases.
type Finding struct {
	// Lang is the page's language, "en" for /tafs/download.
	Lang string
	// What names it: "linux row", "description", "page".
	What string
	// Want and Got are what the releases say and what the page shows.
	Want, Got string
	// Pending is a release published within the grace: not yet a mismatch.
	Pending bool
}

// Report is a check's result.
type Report struct {
	// Expected is each computer as the releases say the page should show it.
	Expected []pages.DesktopApp
	// Langs are the languages checked.
	Langs    []string
	Findings []Finding
}

// Mismatch is any finding outside the grace.
func (r Report) Mismatch() bool {
	for _, f := range r.Findings {
		if !f.Pending {
			return true
		}
	}
	return false
}

// Text is the report in plain words, for the run's log and the comment.
func (r Report) Text() string {
	var b strings.Builder
	switch {
	case r.Mismatch():
		b.WriteString("The live /tafs/download doesn't match the computers' published releases.\n")
	case len(r.Findings) > 0:
		b.WriteString("The live /tafs/download matches, except for releases published in the last minutes, which the page reads within 10 minutes.\n")
	default:
		b.WriteString("The live /tafs/download matches the computers' published releases.\n")
	}
	b.WriteString("\nWhat the releases say:\n")
	for _, a := range r.Expected {
		b.WriteString("- " + a.Name + ": " + rowText(a.State, a.Version, a.Size, a.SHA256) + "\n")
	}
	if len(r.Findings) > 0 {
		b.WriteString("\nWhat differs:\n")
		for _, f := range r.Findings {
			tag := ""
			if f.Pending {
				tag = " (pending: just published)"
			}
			fmt.Fprintf(&b, "- %s, %s%s:\n  - wanted: %s\n  - live: %s\n", pagePath(f.Lang), f.What, tag, f.Want, f.Got)
		}
	}
	b.WriteString("\nChecked: " + strings.Join(pathsOf(r.Langs), ", ") + ".\n")
	return b.String()
}

func pathsOf(langs []string) []string {
	out := make([]string, len(langs))
	for i, l := range langs {
		out[i] = pagePath(l)
	}
	return out
}

func pagePath(lang string) string {
	if lang == "" || lang == "en" {
		return "/tafs/download"
	}
	return "/" + lang + "/tafs/download"
}

func rowText(state, version string, size int64, sha string) string {
	switch state {
	case desktop.StateAvailable:
		return fmt.Sprintf("available, %s, %d bytes, SHA-256 %s", version, size, sha)
	case desktop.StateNotAvailable:
		return "not available"
	case desktop.StateComingSoon:
		return "coming soon"
	case "":
		return "no row"
	}
	return state
}

// ErrReleases is a release read that failed: what the page should show can't
// be known, so nothing is compared.
var ErrReleases = errors.New("the computers' releases couldn't be read")

// Run reads the releases, works out what the page should show, fetches each
// language's live page and compares. An error means the check couldn't be
// made (a release read failed); a page that can't be fetched is a finding.
func Run(ctx context.Context, cfg Config) (Report, error) {
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	now := time.Now
	if cfg.Now != nil {
		now = cfg.Now
	}
	grace := cfg.Grace
	if grace <= 0 {
		grace = DefaultGrace
	}
	langs := cfg.Langs
	if len(langs) == 0 {
		langs = []string{"en"}
	}

	desktop.Reset()
	if cfg.Releases {
		desktop.HoldNotAvailable(cfg.NotAvailable)
		src := &desktop.Source{API: cfg.GitHubAPI, Token: cfg.Token, Client: client}
		if err := src.Read(ctx); err != nil {
			return Report{Langs: langs}, fmt.Errorf("%w: %v", ErrReleases, err)
		}
	}
	stores.Reset()
	if cfg.Stores {
		src := &stores.Source{API: cfg.GitHubAPI, Token: cfg.Token, Client: client, Now: now}
		if err := src.Read(ctx); err != nil {
			return Report{Langs: langs}, fmt.Errorf("%w: %v", ErrReleases, err)
		}
	}
	stale := cfg.Stale
	if stale <= 0 {
		stale = DefaultStale
	}
	expected := pages.DesktopApps()
	published := map[string]time.Time{}
	for _, a := range expected {
		if _, r := desktop.Of(a.OS); !r.Published.IsZero() {
			published[a.OS] = r.Published
		}
	}
	rep := Report{Expected: expected, Langs: langs}
	if st, ok := stores.Now(); ok {
		for name, at := range map[string]time.Time{"Google Play": st.Play.ReadAt, "the App Store": st.AppStore.ReadAt} {
			if now().Sub(at) > stale {
				rep.Findings = append(rep.Findings, Finding{Lang: "en", What: "stores.json, " + name,
					Want: "read in the last " + stale.String(), Got: "last read " + at.UTC().Format(time.RFC3339)})
			}
		}
	}

	for _, lang := range langs {
		if !pages.DownloadLangs(lang) {
			rep.Findings = append(rep.Findings, Finding{Lang: lang, What: "page", Want: "a language the site serves", Got: "unknown language " + strconv.Quote(lang)})
			continue
		}
		body, head, err := fetch(ctx, client, strings.TrimRight(cfg.Site, "/")+pagePath(lang))
		if err != nil {
			rep.Findings = append(rep.Findings, Finding{Lang: lang, What: "page", Want: "the page, 200", Got: err.Error()})
			continue
		}
		live := parse(body)
		rep.Findings = append(rep.Findings, siteReadFindings(lang, pagePath(lang), head, now(), cfg.Stores, cfg.Releases)...)
		if cfg.Stores {
			rep.Findings = append(rep.Findings, storeFindings(lang, pagePath(lang), body)...)
			if tb, _, err := fetch(ctx, client, strings.TrimRight(cfg.Site, "/")+tafsPath(lang)); err != nil {
				rep.Findings = append(rep.Findings, Finding{Lang: lang, What: tafsPath(lang), Want: "the page, 200", Got: err.Error()})
			} else {
				rep.Findings = append(rep.Findings, storeFindings(lang, tafsPath(lang), tb)...)
			}
		}

		// The rows.
		pending := false
		liveApps := make([]pages.DesktopApp, len(expected))
		for i, want := range expected {
			got, ok := live.rows[want.OS]
			liveApps[i] = want
			liveApps[i].State = got.state
			if ok && got == rowOf(want) {
				continue
			}
			f := Finding{Lang: lang, What: want.OS + " row", Want: rowText(want.State, want.Version, want.Size, want.SHA256)}
			if ok {
				f.Got = rowText(got.state, got.version, got.size, got.sha256)
			} else {
				f.Got = "no row for " + want.OS
			}
			if p, ok := published[want.OS]; ok && want.State == desktop.StateAvailable && now().Sub(p) < grace {
				f.Pending = true
				pending = true
			}
			rep.Findings = append(rep.Findings, f)
		}

		// The description: three tags, one text, the one the rows give.
		want := pages.DownloadDescription(lang, expected)
		tags := []string{"description", "og:description", "twitter:description"}
		var got string
		equal := true
		for i, t := range tags {
			v, ok := live.meta[t]
			if !ok {
				rep.Findings = append(rep.Findings, Finding{Lang: lang, What: t, Want: want, Got: "no " + t + " tag"})
				equal = false
				continue
			}
			if i == 0 {
				got = v
			} else if v != got {
				rep.Findings = append(rep.Findings, Finding{Lang: lang, What: t, Want: "the same text as description: " + got, Got: v})
				equal = false
			}
		}
		if equal && got != want {
			f := Finding{Lang: lang, What: "description", Want: want, Got: got}
			// While a release just published hasn't reached the rows, the
			// description follows the rows the page shows.
			if pending && got == pages.DownloadDescription(lang, liveApps) {
				f.Pending = true
			}
			rep.Findings = append(rep.Findings, f)
		}
	}
	return rep, nil
}

func fetch(ctx context.Context, client *http.Client, url string) (string, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", "kiff.dev download-check")
	res, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("%s answered %d", url, res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return "", nil, err
	}
	return string(raw), res.Header, nil
}

// tafsPath is /tafs in lang.
func tafsPath(lang string) string {
	if lang == "" || lang == "en" {
		return "/tafs"
	}
	return "/" + lang + "/tafs"
}

// siteReadFindings reads X-Kiff-Data-Read: each of the site's reads must be
// recent, or the page may be showing an old release or store state. A site
// that sends no such header is from before it (nothing to read).
func siteReadFindings(lang, path string, head http.Header, now time.Time, stores bool, releases bool) []Finding {
	var out []Finding
	if head.Get("X-Kiff-Data-Read") == "" {
		return nil
	}
	got := map[string]string{}
	for _, part := range strings.Split(head.Get("X-Kiff-Data-Read"), ";") {
		if k, v, ok := strings.Cut(strings.TrimSpace(part), "="); ok {
			got[k] = v
		}
	}
	for _, k := range []string{"releases", "stores"} {
		if (k == "releases" && !releases) || (k == "stores" && !stores) {
			continue
		}
		at, err := time.Parse(time.RFC3339, got[k])
		if err != nil || now.Sub(at) > SiteStale {
			v := got[k]
			if v == "" {
				v = "not said"
			}
			out = append(out, Finding{Lang: lang, What: path + ", the site's read of the " + k,
				Want: "read in the last " + SiteStale.String(), Got: v})
		}
	}
	return out
}

// storeFindings checks a page's store parts: the line under "Get it" and the
// Wear OS card's state, against what the data says now.
func storeFindings(lang, path, body string) []Finding {
	var out []Finding
	if want := html.EscapeString(pages.SmallLine(lang)); !strings.Contains(body, want) && strings.Contains(body, `class="small"`) {
		out = append(out, Finding{Lang: lang, What: path + ", the line under Get it", Want: pages.SmallLine(lang), Got: "not on the page"})
	}
	live := strings.Contains(body, `dl-watch-live dl-os-wearos`) || strings.Contains(body, `dl-os-wearos dl-watch-live`)
	if strings.Contains(body, "dl-os-wearos") && live != pages.WearLive() {
		w := map[bool]string{true: "Wear OS links Google Play", false: "Wear OS isn't on Google Play yet"}
		out = append(out, Finding{Lang: lang, What: path + ", the Wear OS card", Want: w[pages.WearLive()], Got: w[live]})
	}
	// The card's line while it doesn't link Play: "Soon" only when the data says Wear OS isn't live there, and nothing
	// when the stores aren't read, so a "Soon" for an app that's out can't pass.
	if !live && !pages.WearLive() {
		if got, ok := wearLine(body); ok && got != html.EscapeString(pages.WearSoon(lang)) {
			want, said := pages.WearSoon(lang), html.UnescapeString(got)
			if want == "" {
				want = "no line (the stores aren't read)"
			}
			if said == "" {
				said = "no line"
			}
			out = append(out, Finding{Lang: lang, What: path + ", the Wear OS card's line", Want: want, Got: said})
		}
	}
	return out
}

// wearLine is the Wear OS card's state line as the page has it ("" when the card
// has none), and whether the page has the card at all.
func wearLine(body string) (string, bool) {
	i := strings.Index(body, "dl-os-wearos")
	if i < 0 {
		return "", false
	}
	card := body[i:]
	if end := strings.Index(card, "</div>"); end >= 0 {
		card = card[:end]
	}
	const open = `<span class="dl-watch-state">`
	j := strings.Index(card, open)
	if j < 0 {
		return "", true
	}
	line := card[j+len(open):]
	if end := strings.Index(line, "</span>"); end >= 0 {
		line = line[:end]
	}
	return line, true
}

// row is a computer's row as the page renders it, from its data attributes.
type row struct {
	state, version, sha256 string
	size                   int64
}

func rowOf(a pages.DesktopApp) row {
	return row{state: a.State, version: a.Version, sha256: a.SHA256, size: a.Size}
}

type page struct {
	rows map[string]row
	meta map[string]string
}

var (
	tagRE  = regexp.MustCompile(`<(div|meta)\s[^>]*>`)
	attrRE = regexp.MustCompile(`([a-zA-Z_:][-a-zA-Z0-9_:.]*)="([^"]*)"`)
)

// parse reads the rows (a div with data-os and data-state) and the meta tags.
// templ writes every attribute double-quoted and escaped.
func parse(body string) page {
	p := page{rows: map[string]row{}, meta: map[string]string{}}
	for _, m := range tagRE.FindAllStringSubmatch(body, -1) {
		attrs := map[string]string{}
		for _, a := range attrRE.FindAllStringSubmatch(m[0], -1) {
			attrs[strings.ToLower(a[1])] = html.UnescapeString(a[2])
		}
		switch m[1] {
		case "div":
			os, ok := attrs["data-os"]
			if !ok {
				continue
			}
			if _, ok := attrs["data-state"]; !ok {
				continue
			}
			size, _ := strconv.ParseInt(attrs["data-size"], 10, 64)
			p.rows[os] = row{state: attrs["data-state"], version: attrs["data-version"], sha256: attrs["data-sha256"], size: size}
		case "meta":
			key := attrs["name"]
			if key == "" {
				key = attrs["property"]
			}
			if key == "description" || key == "og:description" || key == "twitter:description" {
				if _, seen := p.meta[key]; !seen {
					p.meta[key] = attrs["content"]
				}
			}
		}
	}
	return p
}
