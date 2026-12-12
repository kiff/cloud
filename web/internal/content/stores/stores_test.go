package stores

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 12, 0, 30, 0, 0, time.UTC)

func good() map[string]any {
	at := now.Add(-20 * time.Minute).Format(time.RFC3339)
	return map[string]any{
		"version": 1, "read_at": at,
		"play": map[string]any{"read_at": at, "countries": 110,
			"phone": map[string]any{"live": true, "version": "1.2.6"},
			"wear":  map[string]any{"live": true, "version": "0.4.12"}},
		"app_store": map[string]any{"read_at": at,
			"iphone": map[string]any{"live": true, "version": "1.3"},
			"mac":    map[string]any{"live": true, "version": "1.3"}},
	}
}

func raw(t *testing.T, m map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDecodeReadsTonightsStores(t *testing.T) {
	s, err := Decode(raw(t, good()), now)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Play.Wear.Live || s.Play.Wear.Version != "0.4.12" || s.Play.Countries != 110 || !s.AppStore.Mac.Live {
		t.Fatalf("read %+v", s)
	}
}

func TestDecodeRefusesWhatIsntWhole(t *testing.T) {
	cases := map[string]func(m map[string]any){
		"form 2":               func(m map[string]any) { m["version"] = 2 },
		"no read_at":           func(m map[string]any) { delete(m, "read_at") },
		"play never read":      func(m map[string]any) { delete(m["play"].(map[string]any), "read_at") },
		"read in the future":   func(m map[string]any) { m["read_at"] = now.Add(time.Hour).Format(time.RFC3339) },
		"live with no version": func(m map[string]any) { m["play"].(map[string]any)["wear"] = map[string]any{"live": true} },
		"a version that isn't": func(m map[string]any) {
			m["app_store"].(map[string]any)["iphone"] = map[string]any{"live": true, "version": "<b>1</b>"}
		},
		"no countries":         func(m map[string]any) { m["play"].(map[string]any)["countries"] = 0 },
		"too many countries":   func(m map[string]any) { m["play"].(map[string]any)["countries"] = 400 },
		"countries, phone off": func(m map[string]any) { m["play"].(map[string]any)["phone"] = map[string]any{"live": false} },
	}
	for name, change := range cases {
		m := good()
		change(m)
		if _, err := Decode(raw(t, m), now); err == nil {
			t.Errorf("%s: read as good", name)
		}
	}
	if _, err := Decode([]byte("not json"), now); err == nil {
		t.Error("not json: read as good")
	}
}

// fake is GitHub: the store-state release and its stores.json asset.
type fake struct {
	release, file string
	code          int
	auth          atomic.Value
	srv           *httptest.Server
}

func newFake(t *testing.T, file string) *fake {
	f := &fake{file: file, code: http.StatusOK}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.auth.Store(r.Header.Get("Authorization"))
		if f.code != http.StatusOK {
			w.WriteHeader(f.code)
			return
		}
		switch r.URL.Path {
		case "/repos/kiff/tafs/releases/tags/store-state":
			w.Write([]byte(f.release))
		case "/repos/kiff/tafs/releases/assets/7", "/repos/other/repo/releases/assets/7":
			if r.Header.Get("Accept") != "application/octet-stream" {
				w.WriteHeader(http.StatusUnsupportedMediaType)
				return
			}
			w.Write([]byte(f.file))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.srv.Close)
	f.release = f.releaseWith(f.srv.URL+"/repos/kiff/tafs/releases/assets/7", true)
	return f
}

func (f *fake) releaseWith(assetURL string, pre bool) string {
	b, _ := json.Marshal(map[string]any{"tag_name": "store-state", "prerelease": pre, "draft": false,
		"assets": []map[string]any{{"name": "stores.json", "url": assetURL, "size": len(f.file)}}})
	return string(b)
}

func TestReadHoldsAGoodFileAndKeepsItThroughFailures(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	f := newFake(t, string(raw(t, good())))
	src := &Source{API: f.srv.URL, Now: func() time.Time { return now }, Token: "t0"}
	if _, known := Now(); known {
		t.Fatal("known before any read")
	}
	if err := src.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	s, known := Now()
	if !known || !s.Play.Wear.Live || !LastRead().Equal(now) {
		t.Fatalf("after a good read: %+v %v", s, known)
	}
	if f.auth.Load() != "Bearer t0" {
		t.Fatalf("the token wasn't sent: %v", f.auth.Load())
	}
	gen := Generation()

	// GitHub down, a broken file, a release that isn't the prerelease, a link
	// off the repository: each keeps what the page had.
	f.code = http.StatusForbidden
	if err := src.Read(context.Background()); err == nil {
		t.Error("a 403 read as good")
	}
	f.code = http.StatusOK
	f.file = `{"version":1}`
	f.release = f.releaseWith(f.srv.URL+"/repos/kiff/tafs/releases/assets/7", true)
	if err := src.Read(context.Background()); err == nil {
		t.Error("a broken file read as good")
	}
	f.file = string(raw(t, good()))
	f.release = f.releaseWith(f.srv.URL+"/repos/kiff/tafs/releases/assets/7", false)
	if err := src.Read(context.Background()); err == nil || !strings.Contains(err.Error(), "prerelease") {
		t.Errorf("a latest release read as the store state: %v", err)
	}
	// The same scheme as the fake API on another host, so only the host check stops it.
	f.release = f.releaseWith(strings.Replace(f.srv.URL, "127.0.0.1", "localhost", 1)+"/repos/kiff/tafs/releases/assets/7", true)
	if err := src.Read(context.Background()); err == nil {
		t.Error("an asset off the API's host read as good")
	}
	// On the API's own host, another repository's asset (served, so only the path check stops it).
	f.release = f.releaseWith(f.srv.URL+"/repos/other/repo/releases/assets/7", true)
	if err := src.Read(context.Background()); err == nil {
		t.Error("another repository's asset read as good")
	}
	if s2, known := Now(); !known || s2 != s || Generation() != gen {
		t.Fatalf("a failed read changed the state: %+v", s2)
	}
}

func TestReadSeesAStoreChange(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	m := good()
	m["play"].(map[string]any)["wear"] = map[string]any{"live": false}
	f := newFake(t, string(raw(t, m)))
	src := &Source{API: f.srv.URL, Now: func() time.Time { return now }}
	if err := src.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, _ := Now(); s.Play.Wear.Live {
		t.Fatal("wear read as live")
	}
	gen := Generation()
	f.file = string(raw(t, good()))
	f.release = f.releaseWith(f.srv.URL+"/repos/kiff/tafs/releases/assets/7", true)
	if err := src.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, _ := Now(); !s.Play.Wear.Live || Generation() == gen {
		t.Fatal("Wear going live didn't reach the state")
	}
}
