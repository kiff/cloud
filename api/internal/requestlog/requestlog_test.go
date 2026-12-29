package requestlog_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/requestlog"
)

var (
	hex32 = regexp.MustCompile(`^[0-9a-f]{32}$`)
	hex16 = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

// lines are the JSON log lines buf holds.
func lines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not JSON: %q", l)
		}
		out = append(out, m)
	}
	return out
}

// The router's shape: a public mux, and an authenticated sub-mux behind a
// middleware that copies the request, as auth's does.
func router() http.Handler {
	authed := http.NewServeMux()
	authed.HandleFunc("GET /v1/agent-drafts/{id}", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no such draft", http.StatusNotFound)
	})
	authed.HandleFunc("POST /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	authed.HandleFunc("GET /v1/me/stream", func(w http.ResponseWriter, r *http.Request) {
		f, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no flusher", http.StatusInternalServerError)
			return
		}
		w.Write([]byte("data: hello\n\n"))
		f.Flush()
	})
	copying := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(r.Context()))
		})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("User-agent: *")) })
	// The door: a key it doesn't let in never reaches authed.
	door := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Key") == "another" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	mux.Handle("/v1/", requestlog.Asked(authed, door(copying(requestlog.Mark(authed)))))
	return mux
}

// Invariant: a request turned away at the door says which route it asked for, as its pattern
// Category: truth of what's said
// Attack: one of our servers is refused every five minutes for weeks, and each line says "/v1/"; or the line gives the path, with
// the id of somebody's draft in it
// Refused: the line names the route's pattern and no id; a served request's line, and one with no such route, say nothing more
func TestARefusalAtTheDoorSaysWhichRouteItAskedFor(t *testing.T) {
	var buf bytes.Buffer
	h := requestlog.Wrap(router(), slog.New(slog.NewJSONHandler(&buf, nil)))
	for _, c := range []struct{ path, key string }{
		{"/v1/agent-drafts/drf_01M7J02JSECRETID", "another"}, {"/v1/agent-drafts/drf_01M7J02JSECRETID", ""}, {"/v1/nowhere/drf_01M7J02JSECRETID", "another"},
	} {
		req := httptest.NewRequest(http.MethodGet, c.path, nil)
		req.Header.Set("X-Key", c.key)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	if strings.Contains(buf.String(), "SECRETID") {
		t.Errorf("an id is in the log: %s", buf.String())
	}
	got := lines(t, &buf)
	want := []struct {
		route string
		asked any
	}{{"/v1/", "GET /v1/agent-drafts/{id}"}, {"GET /v1/agent-drafts/{id}", nil}, {"/v1/", nil}}
	if len(got) != len(want) {
		t.Fatalf("%d lines: %v", len(got), got)
	}
	for i, w := range want {
		if got[i]["route"] != w.route || got[i]["asked"] != w.asked {
			t.Errorf("line %d: route %v, asked %v; want %v, %v", i, got[i]["route"], got[i]["asked"], w.route, w.asked)
		}
	}
}

// One line per request: the route as matched, never the path or its id;
// the status the handler gave; how long it took. Health checks aren't
// logged, and a path no mux matched is "unmatched".
func TestOneLinePerRequestWithTheRouteNotThePath(t *testing.T) {
	var buf bytes.Buffer
	h := requestlog.Wrap(router(), slog.New(slog.NewJSONHandler(&buf, nil)))
	for _, c := range []struct{ method, path string }{
		{"GET", "/v1/agent-drafts/drf_01M7J02JSECRETID"},
		{"POST", "/v1/agents"},
		{"GET", "/robots.txt"},
		{"GET", "/healthz"},
		{"GET", "/nowhere/tnt_example9"},
		{"GET", "/v1/me/stream"},
	} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(c.method, c.path, nil))
	}
	got := lines(t, &buf)
	want := []struct {
		route  string
		status float64
	}{
		{"GET /v1/agent-drafts/{id}", 404},
		{"POST /v1/agents", 201},
		{"GET /robots.txt", 200},
		{"unmatched", 404},
		{"GET /v1/me/stream", 200},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d: %s", len(got), len(want), buf.String())
	}
	for i, w := range want {
		l := got[i]
		if l["msg"] != requestlog.Msg || l["route"] != w.route || l["status"] != w.status {
			t.Errorf("line %d: %v, want route %q status %v", i, l, w.route, w.status)
		}
		if _, ok := l["duration_ms"].(float64); !ok {
			t.Errorf("line %d has no duration: %v", i, l)
		}
		// route, status, duration, the trace and this hop's span, plus slog's time, level and msg: nothing else.
		if len(l) != 8 {
			t.Errorf("line %d has fields beyond route, status, duration, trace and span: %v", i, l)
		}
		if tr, _ := l["trace"].(string); !hex32.MatchString(tr) {
			t.Errorf("line %d's trace isn't 32 hex: %v", i, l["trace"])
		}
		if sp, _ := l["span"].(string); !hex16.MatchString(sp) {
			t.Errorf("line %d's span isn't 16 hex: %v", i, l["span"])
		}
	}
	for _, secret := range []string{"drf_01M7J02JSECRETID", "tnt_example9", "/nowhere"} {
		if strings.Contains(buf.String(), secret) {
			t.Errorf("a path's id reached the log: %q", secret)
		}
	}
}

// The test stack asks this same KIFF, so its refusals stand in the same log: a line says that the test stack asked only where the
// caller said exactly that. Anything else has no word of it, so an alarm still counts the line, and the value sent is never logged.
func TestALineSaysThatTheTestStackAsked(t *testing.T) {
	for _, c := range []struct {
		name string
		sent []string
		from any
	}{
		{"the test stack's own word", []string{"test"}, "test"},
		{"nothing said", nil, nil},
		{"production's name", []string{"production"}, nil},
		{"another spelling", []string{"TEST"}, nil},
		{"somebody's words", []string{"test, and a secret"}, nil},
		{"a second value after another", []string{"production", "test"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			h := requestlog.Wrap(router(), slog.New(slog.NewJSONHandler(&buf, nil)))
			r := httptest.NewRequest("GET", "/v1/agent-drafts/x", nil)
			r.Header.Set("X-Key", "another")
			for _, v := range c.sent {
				r.Header.Add(requestlog.StackHeader, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			got := lines(t, &buf)
			if len(got) != 1 || w.Code != http.StatusForbidden || got[0]["status"] != float64(http.StatusForbidden) {
				t.Fatalf("one refused line, whoever asks: %d, %v", w.Code, got)
			}
			if got[0]["from"] != c.from {
				t.Errorf("from is %v, want %v", got[0]["from"], c.from)
			}
			if c.from == nil && len(c.sent) > 0 && strings.Contains(buf.String(), c.sent[0]) {
				t.Errorf("the line carries what was sent: %s", buf.String())
			}
		})
	}
}

// Invariant: a line says what kind of credential its request came with, by its form, and never the credential
// Category: truth of what's said
// Attack: an app is turned away, and its line reads as one of our own servers'; or a key stands in the log
// Refused: KIFF's own keys read "key", a person's sessions "session", and one with none says nothing; no line holds any of them
func TestALineSaysWhatKindOfCredentialItsRequestCarried(t *testing.T) {
	var buf bytes.Buffer
	h := requestlog.Wrap(router(), slog.New(slog.NewJSONHandler(&buf, nil)))
	cases := []struct {
		header string
		want   any
	}{
		{"Bearer kiff_live_acme_SECRETSECRETSECRETSECRETSECRET22", "key"}, {"bearer  kiff_live_acme_SECRETSECRETSECRETSECRETSECRET22", "key"},
		{"Bearer kiff_dev_SECRETSECRETSECRETSECRETSECRET22", "session"}, {"Bearer eyJSECRET.SECRET.SECRET", "session"},
		{"Basic SECRET", nil}, {"Bearer", nil}, {"", nil},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodPost, "/v1/agents", nil)
		req.Header.Set("Authorization", c.header)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	if strings.Contains(buf.String(), "SECRET") || strings.Contains(buf.String(), "acme") {
		t.Errorf("a credential is in the log: %s", buf.String())
	}
	got := lines(t, &buf)
	if len(got) != len(cases) {
		t.Fatalf("%d lines: %v", len(got), got)
	}
	for i, c := range cases {
		if got[i]["carried"] != c.want {
			t.Errorf("%.12q: %v, want %v", c.header, got[i]["carried"], c.want)
		}
	}
}
