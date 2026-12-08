package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// "Replace this one" (the owner's yes, 7 Dec): a phone signing in is asked whether it replaces one of the person's own
// phones the API offers, with "No, keep them all" chosen by default. The pick goes to the API with the approval; a pick
// the review didn't offer approves nothing.
func TestDeviceApprove_AsksWhichPhoneItReplacesAndKeepsThemAllByDefault(t *testing.T) {
	t.Parallel()
	var approvals atomic.Int32
	var replaces atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/device/pending":
			_, _ = w.Write([]byte(`{"user_code":"BCDF-GHJK","device_name":"OPPO","has_key":true,"key_fingerprint":"3f2a 91c0 7b1e 0d44",` +
				`"replaceable_class":"phone","replaceable":[{"id":"dev_pixel","name":"Pixel","display_name":"Pixel","kind":"android_phone",` +
				`"created_at":"2026-12-03T10:00:00Z","last_used_at":"2026-12-06T18:00:00Z"}]}`))
		case "/v1/auth/device/approve":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			approvals.Add(1)
			replaces.Store(body["replaces"])
			_, _ = w.Write([]byte(`{"status":"approved"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	api, _ := apiclient.NewSessionAwareWithTransport(srv.URL, 0, srv.Client().Transport)
	mux := http.NewServeMux()
	NewDeviceApproveHandler(api, nil, nil, nil).Register(mux)

	req := httptest.NewRequest(http.MethodGet, "/auth/device?code=BCDF-GHJK", nil)
	req = req.WithContext(withSession(req.Context(), deviceTestSession()))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	page := rec.Body.String()
	for _, want := range []string{"Does this phone replace one of these?", "Yes, it replaces \u2068Pixel\u2069", "Added 2026-12-03 · last used 2026-12-06",
		`name="replaces" value="dev_pixel"`, "No, keep them all", "Once this one is approved, \u2068Pixel\u2069 is removed"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	// The default keeps them all: the empty choice is the checked one, and the device's isn't.
	if !strings.Contains(page, `value="" checked`) || strings.Contains(page, `value="dev_pixel" checked`) {
		t.Errorf("the default isn't \"keep them all\":\n%s", page)
	}

	const form = "user_code=BCDF-GHJK&key_fingerprint=3f2a+91c0+7b1e+0d44&reviewed=1"
	// A pick the review didn't offer: nothing approved.
	devicePost(t, mux, form+"&replaces=dev_someone_else")
	if n := approvals.Load(); n != 0 {
		t.Fatalf("a pick not offered approved (%d)", n)
	}
	// The offered phone picked: approved, replacing it.
	devicePost(t, mux, form+"&replaces=dev_pixel")
	if n, got := approvals.Load(), replaces.Load(); n != 1 || got != "dev_pixel" {
		t.Fatalf("approvals %d, replaces %v; want 1, dev_pixel", n, got)
	}
	// Left at the default: approved, replacing nothing.
	devicePost(t, mux, form+"&replaces=")
	if n, got := approvals.Load(), replaces.Load(); n != 2 || got != "" {
		t.Fatalf("approvals %d, replaces %v; want 2, none", n, got)
	}
}
