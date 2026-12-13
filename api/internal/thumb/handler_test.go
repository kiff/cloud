package thumb

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
)

func handlerFor(t *testing.T, srv *httptest.Server, logs io.Writer) Handler {
	t.Helper()
	f := New(WithAllowPrivate())
	if srv != nil {
		pointAt(f, srv)
	}
	hosts := &MemoryPictureHosts{}
	if err := hosts.Register(t.Context(), "t_acme", "shop.test", []string{"shop.test", "img.shop.test"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return Handler{Fetcher: f, Hosts: hosts, Logger: slog.New(slog.NewTextHandler(logs, nil))}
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
	w := post(handlerFor(t, srv, &logs), key, `{"image_url":"http://img.shop.test/p/1.png?q=a+person%27s+search"}`)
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
		`{"image_url":"http://other.test/a.png"}`,        // no registration holds it
		`{"image_url":"http://sub.img.shop.test/a.png"}`, // a subdomain of a registered host: exact hosts only
		`{"image_url":"http://shop.test/svg"}`,
		`{"image_url":"http://shop.test/gone"}`,
		`{"image_url":"http://shop.test/redirect"}`,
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
	for _, want := range []string{"outcome=not_this_page", "outcome=not_a_picture", "outcome=fetch_failed"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %s:\n%s", want, logs.String())
		}
	}
}

func TestHandlerCallerAndBody(t *testing.T) {
	h := handlerFor(t, nil, io.Discard)
	// No membership resolved: a session that isn't the account's member.
	person := &auth.Identity{Subject: "user_1", Tenant: "t_acme", Method: "session"}
	for name, c := range map[string]struct {
		id   *auth.Identity
		body string
		want int
	}{
		"no identity":    {nil, `{"image_url":"https://shop.test/a.png"}`, http.StatusForbidden},
		"not a member":   {person, `{"image_url":"https://shop.test/a.png"}`, http.StatusForbidden},
		"hosts given":    {key, `{"image_url":"https://x.test/a.png","image_hosts":["x.test"]}`, http.StatusBadRequest},
		"a shop named":   {key, `{"shop":"shop","image_url":"https://shop.test/a.png"}`, http.StatusBadRequest},
		"no url":         {key, `{}`, http.StatusBadRequest},
		"not json":       {key, `shop`, http.StatusBadRequest},
		"too long a url": {key, `{"image_url":"https://shop.test/` + strings.Repeat("a", 2100) + `"}`, http.StatusBadRequest},
	} {
		if w := post(h, c.id, c.body); w.Code != c.want {
			t.Errorf("%s: %d, want %d", name, w.Code, c.want)
		}
	}
}

// A person's session gets their own account's pictures once the auth
// middleware has resolved their membership in it; anything else is
// refused with one answer that says nothing about the account.
func TestHandlerMemberSession(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write(pngOf(t, 300, 300)) })
	h := handlerFor(t, srv, io.Discard)
	body := `{"image_url":"http://img.shop.test/p/1.png"}`
	member := auth.Identity{Subject: "user_1", Tenant: "t_acme", Method: auth.MethodDeveloper, MemberRole: "viewer"}
	if w := post(h, &member, body); w.Code != http.StatusOK || Kind(w.Body.Bytes()) != "jpeg" {
		t.Fatalf("member: %d", w.Code)
	}
	web := member
	web.Method = "session"
	if w := post(h, &web, body); w.Code != http.StatusOK {
		t.Fatalf("web session: %d", w.Code)
	}
	// Another account's member: its own account holds no such host, so
	// nothing of t_acme's comes back.
	other := member
	other.Tenant = "t_other"
	if w := post(h, &other, body); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("other account: %d", w.Code)
	}
	var refused []string
	for name, id := range map[string]auth.Identity{
		"no membership":   {Subject: "user_1", Tenant: "t_acme", Method: "session"},
		"no account":      {Subject: "user_1", Method: auth.MethodDeveloper, MemberRole: "viewer"},
		"voice session":   {Subject: "user_1", Tenant: "t_acme", Method: auth.MethodDeveloper, MemberRole: "viewer", SessionPurpose: auth.SessionPurposeVoice},
		"key, no account": {Subject: "key_1", APIKey: true, Method: auth.MethodAPIKey},
	} {
		id := id
		w := post(h, &id, body)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, w.Code)
		}
		refused = append(refused, w.Body.String())
	}
	for _, a := range refused {
		if a != refused[0] || !strings.Contains(a, `"not_allowed"`) {
			t.Fatalf("refusals differ or say more: %q", refused)
		}
	}
}
