package thumb

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
)

func TestParseShops(t *testing.T) {
	s, err := ParseShops(" otto=otto.de, i.otto.de ; johnlewis=johnlewis.com;")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s["otto"], " "); got != "otto.de i.otto.de" || len(s) != 2 {
		t.Fatalf("shops %v", s)
	}
	for _, bad := range []string{"otto", "otto=", "Otto=otto.de", "otto=Otto.de", "otto=127.0.0.1", "otto=*.otto.de", "otto=otto.de;otto=otto.at", "otto=https://otto.de"} {
		if _, err := ParseShops(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
	if s, err := ParseShops(""); err != nil || len(s) != 0 {
		t.Fatalf("empty: %v %v", s, err)
	}
}

func handlerFor(t *testing.T, srv *httptest.Server, logs io.Writer) Handler {
	t.Helper()
	f := New(WithAllowPrivate())
	if srv != nil {
		pointAt(f, srv)
	}
	return Handler{Fetcher: f, Shops: Shops{"shop": {"shop.test"}}, Logger: slog.New(slog.NewTextHandler(logs, nil))}
}

func post(h http.Handler, id *auth.Identity, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/v1/commerce/thumb", strings.NewReader(body))
	if id != nil {
		r = r.WithContext(auth.WithIdentity(r.Context(), *id))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var key = &auth.Identity{Subject: "key_1", Tenant: "t_acme", APIKey: true, Method: auth.MethodAPIKey}

func TestHandlerAnswersThePicture(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write(pngOf(t, 300, 300)) })
	var logs bytes.Buffer
	w := post(handlerFor(t, srv, &logs), key, `{"shop":"shop","image_url":"http://img.shop.test/p/1.png?q=a+person%27s+search"}`)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	if Kind(w.Body.Bytes()) != "jpeg" {
		t.Fatal("not a JPEG")
	}
	// The log has the host and the outcome, never the path or the query.
	if l := logs.String(); !strings.Contains(l, "host=img.shop.test") || strings.Contains(l, "search") || strings.Contains(l, "/p/1") {
		t.Fatalf("log: %s", l)
	}
}

// Every refusal answers the same: no reason, status or detail of the
// remote reaches the caller.
func TestHandlerRefusesAlike(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/svg":
			w.Write([]byte("<svg/>"))
		case "/gone":
			http.Error(w, "secret detail", http.StatusTeapot)
		default:
			http.Redirect(w, r, "http://shop.test/svg", http.StatusFound)
		}
	})
	var logs bytes.Buffer
	h := handlerFor(t, srv, &logs)
	var answers []string
	for _, body := range []string{
		`{"shop":"other","image_url":"http://shop.test/svg"}`, // not on KIFF's list
		`{"shop":"shop","image_url":"http://other.test/a.png"}`,
		`{"shop":"shop","image_url":"http://shop.test/svg"}`,
		`{"shop":"shop","image_url":"http://shop.test/gone"}`,
		`{"shop":"shop","image_url":"http://shop.test/redirect"}`,
	} {
		w := post(h, key, body)
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", body, w.Code)
		}
		answers = append(answers, w.Body.String())
	}
	for _, a := range answers {
		if a != answers[0] || !strings.Contains(a, `"no_picture"`) {
			t.Fatalf("answers differ or say more: %q", answers)
		}
	}
	for _, want := range []string{"outcome=not_on_shop_list", "outcome=not_shop_host", "outcome=not_a_picture", "outcome=fetch_failed"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %s:\n%s", want, logs.String())
		}
	}
}

func TestHandlerCallerAndBody(t *testing.T) {
	h := handlerFor(t, nil, io.Discard)
	person := &auth.Identity{Subject: "user_1", Tenant: "t_acme", Method: "session"}
	for name, c := range map[string]struct {
		id   *auth.Identity
		body string
		want int
	}{
		"no identity":    {nil, `{"shop":"shop","image_url":"https://shop.test/a.png"}`, http.StatusForbidden},
		"a person":       {person, `{"shop":"shop","image_url":"https://shop.test/a.png"}`, http.StatusForbidden},
		"hosts given":    {key, `{"shop":"shop","image_url":"https://x.test/a.png","shop_hosts":["x.test"]}`, http.StatusBadRequest},
		"no url":         {key, `{"shop":"shop"}`, http.StatusBadRequest},
		"not json":       {key, `shop`, http.StatusBadRequest},
		"too long a url": {key, `{"shop":"shop","image_url":"https://shop.test/` + strings.Repeat("a", 2100) + `"}`, http.StatusBadRequest},
	} {
		if w := post(h, c.id, c.body); w.Code != c.want {
			t.Errorf("%s: %d, want %d", name, w.Code, c.want)
		}
	}
}
