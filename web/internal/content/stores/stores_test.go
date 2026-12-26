package stores

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

// fake is GitHub's own site: stores.json at its download link, and nothing else.
type fake struct {
	file string
	code int
	srv  *httptest.Server
}

func newFake(t *testing.T, file string) *fake {
	f := &fake{file: file, code: http.StatusOK}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/kiff/tafs/releases/download/store-state/stores.json":
			// GitHub answers with where the file is kept.
			http.Redirect(w, r, "/kept/7", http.StatusFound)
		case "/kept/7":
			w.WriteHeader(f.code)
			w.Write([]byte(f.file))
		default:
			t.Errorf("GitHub was asked %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func TestReadHoldsAGoodFileAndKeepsItThroughFailures(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	f := newFake(t, string(raw(t, good())))
	src := &Source{GitHub: f.srv.URL, Now: func() time.Time { return now }}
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
	gen := Generation()

	// GitHub down, no file there, a broken one, one that's too large: each
	// keeps what the page had.
	whole := f.file
	for name, c := range map[string]struct {
		code int
		file string
	}{
		"refused":   {http.StatusForbidden, whole},
		"no file":   {http.StatusNotFound, "Not Found"},
		"broken":    {http.StatusOK, `{"version":1}`},
		"a page":    {http.StatusOK, "<html>"},
		"too large": {http.StatusOK, whole + strings.Repeat(" ", maxIn)},
	} {
		f.code, f.file = c.code, c.file
		if err := src.Read(context.Background()); err == nil {
			t.Errorf("%s: read as good", name)
		}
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
	src := &Source{GitHub: f.srv.URL, Now: func() time.Time { return now }}
	if err := src.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, _ := Now(); s.Play.Wear.Live {
		t.Fatal("wear read as live")
	}
	gen := Generation()
	f.file = string(raw(t, good()))
	if err := src.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, _ := Now(); !s.Play.Wear.Live || Generation() == gen {
		t.Fatal("Wear going live didn't reach the state")
	}
}
