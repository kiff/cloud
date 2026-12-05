package mcp

import (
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
	want := map[string]string{"named/mcp": value, "named/away": value, "other/landed": "", "other/mcp": ""}
	for k, v := range want {
		if seen[k] != v {
			t.Errorf("%s got %q, want %q", k, seen[k], v)
		}
	}
	// No value or no origins: the client as it was.
	plain := &http.Client{}
	if WithOriginHeader(plain, nil, name, value) != plain || WithOriginHeader(plain, map[string]bool{"https://a": true}, name, "") != plain {
		t.Error("an empty config changed the client")
	}
}
