package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The header goes to the named origin on every request, and a redirect from
// there to another origin doesn't carry it; nothing else ever gets it.
func TestTheOriginHeaderGoesOnlyToItsOrigin(t *testing.T) {
	const name, value = "KIFF-Control-Transport", "secret-0123456789"
	var seen = map[string]string{}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen["other"+r.URL.Path] = r.Header.Get(name)
	}))
	defer other.Close()
	named := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen["named"+r.URL.Path] = r.Header.Get(name)
		if r.URL.Path == "/away" {
			http.Redirect(w, r, other.URL+"/landed", http.StatusFound)
		}
	}))
	defer named.Close()
	c := WithOriginHeader(&http.Client{}, map[string]bool{strings.ToLower(named.URL): true}, name, value)
	for _, u := range []string{named.URL + "/mcp", named.URL + "/away", other.URL + "/mcp"} {
		req, _ := http.NewRequest(http.MethodPost, u, nil)
		if u == other.URL+"/mcp" {
			req.Header.Set(name, "a-caller-set-this")
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	// A call withheld from it goes without it, to the named origin too.
	req, _ := http.NewRequestWithContext(WithoutOriginHeader(context.Background()), http.MethodPost, named.URL+"/withheld", nil)
	if resp, err := c.Do(req); err == nil {
		resp.Body.Close()
	}
	want := map[string]string{"named/mcp": value, "named/away": value, "other/landed": "", "other/mcp": "", "named/withheld": ""}
	for k, v := range want {
		if seen[k] != v {
			t.Errorf("%s got %q, want %q", k, seen[k], v)
		}
	}
	// A default port is the same origin.
	for in, out := range map[string]string{"HTTPS://Tafs.Example:443": "https://tafs.example", "http://a:80": "http://a", "https://a:8443": "https://a:8443", "http://a:443": "http://a:443"} {
		scheme, host, _ := strings.Cut(in, "://")
		if got := Origin(scheme, host); got != out {
			t.Errorf("Origin(%s) = %s, want %s", in, got, out)
		}
	}
	// No value or no origins: the client as it was.
	plain := &http.Client{}
	if WithOriginHeader(plain, nil, name, value) != plain || WithOriginHeader(plain, map[string]bool{"https://a": true}, name, "") != plain {
		t.Error("an empty config changed the client")
	}
}
