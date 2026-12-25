package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// twoGitHubs is GitHub as the site meets it: its API, which refuses an address
// past 60 reads in an hour, and its own site, whose /releases/latest answers
// with the newest release's tag in its address. The hour is the test's.
type twoGitHubs struct {
	t         *testing.T
	api, site *httptest.Server
	minute    int
	// reads is the minute of each read of the API that was answered or refused.
	reads []int
	asks  int
	// latest is each repository's newest release, and its file's digest.
	latest map[string]struct{ tag, sha string }
	// says, when set, is the site's answer in place of the right one.
	says func(w http.ResponseWriter, r *http.Request)
}

func newTwoGitHubs(t *testing.T) *twoGitHubs {
	g := &twoGitHubs{t: t, latest: map[string]struct{ tag, sha string }{}}
	g.api = httptest.NewServer(http.HandlerFunc(g.serveAPI))
	g.site = httptest.NewServer(http.HandlerFunc(g.serveSite))
	t.Cleanup(g.api.Close)
	t.Cleanup(g.site.Close)
	t.Cleanup(ResetForTest)
	for os, ch := range Channels {
		tag := "v1.0.0"
		if ch.Tag != "" {
			tag = ch.Tag + "1.0.0"
		}
		g.publish(os, tag, sha)
	}
	return g
}

func (g *twoGitHubs) publish(os, tag, digest string) {
	g.latest[Channels[os].Repo] = struct{ tag, sha string }{tag, digest}
}

func (g *twoGitHubs) lastHour() int {
	n := 0
	for _, m := range g.reads {
		if m > g.minute-60 {
			n++
		}
	}
	return n
}

func (g *twoGitHubs) serveAPI(w http.ResponseWriter, r *http.Request) {
	g.reads = append(g.reads, g.minute)
	if g.lastHour() > 60 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	for os, ch := range Channels {
		rel, ok := g.latest[ch.Repo]
		at := "/repos/" + ch.Repo + "/releases"
		switch {
		case !strings.HasPrefix(r.URL.Path, at):
			continue
		case !ok:
			http.NotFound(w, r)
			return
		case r.URL.Path == at+"/assets/1":
			_, _ = w.Write([]byte(`{"signed": true, "signer": "Kiff Agents OÜ"}`))
			return
		}
		name := ch.Prefix + "tafs" + ch.Suffix
		one := map[string]any{"tag_name": rel.tag, "assets": []map[string]any{
			{"name": name, "size": 10, "digest": "sha256:" + rel.sha,
				"browser_download_url": "https://github.com/" + ch.Repo + "/releases/download/" + rel.tag + "/" + name},
			{"name": SignedFile, "size": 50, "url": g.api.URL + at + "/assets/1"},
		}}
		if Channels[os].Tag != "" {
			_ = json.NewEncoder(w).Encode([]any{one})
			return
		}
		_ = json.NewEncoder(w).Encode(one)
		return
	}
	http.NotFound(w, r)
}

func (g *twoGitHubs) serveSite(w http.ResponseWriter, r *http.Request) {
	g.asks++
	if a := r.Header.Get("Authorization"); a != "" {
		g.t.Errorf("a key was sent to GitHub's own site: %q", a)
	}
	repo, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/releases/latest")
	if !ok || r.Method != http.MethodHead {
		g.t.Errorf("GitHub's own site was asked %s %s", r.Method, r.URL.Path)
	}
	if g.says != nil {
		g.says(w, r)
		return
	}
	rel, ok := g.latest[repo]
	if !ok {
		http.Redirect(w, r, "/"+repo+"/releases", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/"+repo+"/releases/tag/"+rel.tag, http.StatusFound)
}

func (g *twoGitHubs) source() *Source { return &Source{API: g.api.URL, GitHub: g.site.URL, Token: "k"} }

// A day of rounds, with two more starts in one hour and a new version in that
// same hour: the page has the version at the next round, and no hour comes
// near the 60 reads GitHub lets an address make.
func TestADayOfRoundsStaysFarUnderGitHubsLimit(t *testing.T) {
	g := newTwoGitHubs(t)
	src, n, most := g.source(), 0, 0
	for g.minute = 0; g.minute < 24*60; g.minute += 10 {
		switch g.minute {
		case 320, 340: // the site starts again, and forgets what it held
			ResetForTest()
			src, n = g.source(), 0
		case 350:
			g.publish("windows", "v1.0.1", sha)
		}
		if err := src.round(context.Background(), n); err != nil {
			t.Fatalf("minute %d: %v", g.minute, err)
		}
		n++
		for os, ch := range Channels {
			if _, r := Of(os); r.Version != g.latest[ch.Repo].tag || !r.Signed {
				t.Fatalf("minute %d: %s shows %+v, and %s is out", g.minute, os, r, g.latest[ch.Repo].tag)
			}
		}
		most = max(most, g.lastHour())
	}
	if most > 30 {
		t.Fatalf("%d reads of GitHub's API in one hour, of the 60 it allows", most)
	}
	if g.asks == 0 {
		t.Fatal("GitHub's own site was never asked")
	}
}

// A file replaced under the same tag is seen at the next whole read, within
// the hour, and a release taken down at the next round.
func TestAReplacedFileIsSeenWithinTheHourAndAReleaseTakenDownAtTheNextRound(t *testing.T) {
	g := newTwoGitHubs(t)
	src := g.source()
	do := func(n int) {
		t.Helper()
		if err := src.round(context.Background(), n); err != nil {
			t.Fatal(err)
		}
	}
	do(0)
	other := strings.Repeat("ab", 32)
	g.publish("linux", "v1.0.0", other)
	for n := 1; n <= wholeEvery; n++ {
		do(n)
	}
	if _, r := Of("linux"); r.SHA256 != other {
		t.Fatalf("a replaced file isn't seen after an hour: %+v", r)
	}
	delete(g.latest, Channels["linux"].Repo)
	do(wholeEvery + 1)
	if s, _ := Of("linux"); s != StateComingSoon {
		t.Fatalf("a release taken down is still %s", s)
	}
	// And a repository with no release isn't read again while it has none.
	before := len(g.reads)
	do(wholeEvery + 2)
	if n := len(g.reads) - before; n != 0 {
		t.Fatalf("%d reads of the API with nothing new", n)
	}
}

// A release out before its file is read at each round until the file is there.
func TestAReleaseWithNoFileYetIsReadAgainAtTheNextRound(t *testing.T) {
	g := newTwoGitHubs(t)
	src := g.source()
	g.publish("linux", "v1.0.1", "not one")
	if err := src.round(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	if s, _ := Of("linux"); s != StateComingSoon {
		t.Fatalf("a file with no digest is %s", s)
	}
	g.publish("linux", "v1.0.1", sha)
	if err := src.round(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if s, _ := Of("linux"); s != StateAvailable {
		t.Fatalf("the file is there, and the page says %s", s)
	}
}

// What GitHub's own site answers is held against the tag last read, and no
// more: an answer that can't be read is a failed read, which is said and
// changes nothing, and is never "nothing new".
func TestAnAnswerOfGitHubsOwnSiteThatCantBeReadIsSaid(t *testing.T) {
	for name, says := range map[string]func(w http.ResponseWriter, r *http.Request){
		"it's down":              func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"too many asks":          func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) },
		"a page, and no address": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
		"a move with no address": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusFound) },
		"another repository's": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/a/b/releases/tag/v9", http.StatusFound)
		},
		"a sign-in page's address": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) },
	} {
		t.Run(name, func(t *testing.T) {
			g := newTwoGitHubs(t)
			src := g.source()
			if err := src.round(context.Background(), 0); err != nil {
				t.Fatal(err)
			}
			_, was := Of("windows")
			lastRead.Store(1)
			before := len(g.reads)
			g.says = says
			var said string
			src.Logf = func(format string, args ...any) { said = format }
			src.roundLogged(context.Background(), 1)
			if said == "" {
				t.Error("nothing was said in the log")
			}
			if _, r := Of("windows"); r != was {
				t.Errorf("the page changed: %+v", r)
			}
			if LastRead() != time.Unix(1, 0).UTC() {
				t.Error("a round that failed counts as a good one")
			}
			if n := len(g.reads) - before; n != 0 {
				t.Errorf("%d reads of the API", n)
			}
		})
	}
}

// A new version whose read failed is read again at the next round, not an
// hour later.
func TestANewVersionThatCouldntBeReadIsReadAtTheNextRound(t *testing.T) {
	g := newTwoGitHubs(t)
	src := g.source()
	if err := src.round(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	g.publish("windows", "v1.0.1", sha)
	g.reads = make([]int, 60) // the hour's reads are spent, by somebody else
	if err := src.round(context.Background(), 1); err == nil {
		t.Fatal("a refused read isn't an error")
	}
	if _, r := Of("windows"); r.Version != "v1.0.0" {
		t.Fatalf("shows %s", r.Version)
	}
	g.reads = nil
	if err := src.round(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	if _, r := Of("windows"); r.Version != "v1.0.1" {
		t.Fatalf("shows %s, and v1.0.1 is out", r.Version)
	}
	// The computers that didn't change weren't read.
	if n := len(g.reads); n != 2 {
		t.Fatalf("%d reads of the API for one new version, want its release and its release.json", n)
	}
}
