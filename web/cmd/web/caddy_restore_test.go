package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// A restore link's token is its only credential, and it's in the restore
// page's path (/account/restore/{token}). Both vhosts that serve the web
// pages write their access log through a filter that replaces it, so the
// token never lands in a log. Caddy's regexp filter is Go's regexp with
// ReplaceAllString, so the pattern is checked here the way Caddy applies it.
func TestTheAccessLogKeepsNoRestoreToken(t *testing.T) {
	raw, err := os.ReadFile("../../../scripts/caddy/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	conf := string(raw)
	const field = "request>uri regexp "
	for _, host := range []string{"app.kiff.dev", "kiff.dev"} {
		block := siteBlock(t, conf, host)
		if !strings.Contains(block, "format filter {") || !strings.Contains(block, "wrap json") {
			t.Fatalf("%s's log isn't written through a filter that keeps JSON", host)
		}
		i := strings.Index(block, field)
		if i < 0 {
			t.Fatalf("%s's log filter doesn't rewrite request>uri", host)
		}
		args := strings.Fields(strings.SplitN(block[i+len(field):], "\n", 2)[0])
		if len(args) != 2 {
			t.Fatalf("%s: the uri filter takes a pattern and its replacement, got %q", host, args)
		}
		re, err := regexp.Compile(args[0])
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		for in, want := range map[string]string{
			"/account/restore/t_01ABC.c2VjcmV0c2VjcmV0":     "/account/restore/redacted",
			"/account/restore/t_01ABC.c2VjcmV0c2VjcmV0?x=1": "/account/restore/redacted?x=1",
			"/account/restore/t_01ABC.c2VjcmV0c2VjcmV0/":    "/account/restore/redacted",
			"/account/deleted":                              "/account/deleted",
			"/dashboard/settings?tab=account":               "/dashboard/settings?tab=account",
		} {
			got := re.ReplaceAllString(in, args[1])
			if got != want {
				t.Errorf("%s logs %q as %q, want %q", host, in, got, want)
			}
			if strings.Contains(got, "c2VjcmV0") {
				t.Errorf("%s logs a restore token: %q", host, got)
			}
		}
	}
	// The pattern is the restore page's own path, as the web server mounts it.
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), `"GET /account/restore/{token}"`) || !strings.Contains(string(src), `"POST /account/restore/{token}"`) {
		t.Fatal("the restore page isn't mounted at /account/restore/{token}, which the log filter redacts")
	}
}

// siteBlock is the site block that starts with "host {" at the start of a
// line, up to its closing brace at the start of a line.
func siteBlock(t *testing.T, conf, host string) string {
	t.Helper()
	start := strings.Index(conf, "\n"+host+" {\n")
	if start < 0 {
		t.Fatalf("no site block for %s", host)
	}
	rest := conf[start+1:]
	end := strings.Index(rest, "\n}\n")
	if end < 0 {
		t.Fatalf("the %s block doesn't close", host)
	}
	return rest[:end]
}
