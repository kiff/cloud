package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// notForApps are the reads of a person's own that no app's session reaches, by who asks them instead. A read that an app needs
// goes on auth.PhoneSessionRules, and never here.
var notForApps = map[string][]string{
	"the dashboard, in a browser's session": {
		"GET /v1/me/approver-grants", "GET /v1/me/attention", "GET /v1/me/billing-budget", "GET /v1/me/billing/changes", "GET /v1/me/billing/tier",
		"GET /v1/me/controls", "GET /v1/me/controls/{control_id}/decisions", "GET /v1/me/credits/allowance",
		"GET /v1/me/domain", "GET /v1/me/domain/draft", "GET /v1/me/domains", "GET /v1/me/domains/{domain}", "GET /v1/me/domains/{domain}/activity/series",
		"GET /v1/me/domains/{domain}/evidence", "GET /v1/me/domains/{domain}/usage", "GET /v1/me/domains/{domain}/yaml",
		"GET /v1/me/export", "GET /v1/me/mandates/{id}/buying", "GET /v1/me/mandates/{id}/warnings", "GET /v1/me/memberships", "GET /v1/me/notification-prefs",
		"GET /v1/me/pays/{proposal}", "GET /v1/me/permit-targets", "GET /v1/me/proof-pack/{action}", "GET /v1/me/review-ratio", "GET /v1/me/stream",
		"GET /v1/me/support/tickets", "GET /v1/me/support/tickets/{id}", "GET /v1/me/usage/counters", "GET /v1/me/usage/people", "GET /v1/me/wallet",
		"GET /v1/me/agents/{id}/connect-links"},
	"a key, never a session": {"GET /v1/me/agent-drafts/{id}/approval", "GET /v1/me/card", "GET /v1/me/holds"},
}

// Invariant: a read of a person's own is served to the apps, or somebody decided that it isn't
// Category: fail closed, unseen
// Attack: a route is added for an app's screen and its handler tested, and nobody puts it on the list a device's session is held to
// Refused: a 403 before the handler, on every phone and computer at once, that no test of the handler can see
func TestEachReadOfAPersonsOwnIsForTheAppsOrNamed(t *testing.T) {
	var kept []string
	for _, routes := range notForApps {
		kept = append(kept, routes...)
	}
	pattern, name := regexp.MustCompile(`Handle(?:Func)?\("(GET /v1/me(?:/[^"]*)?)"`), regexp.MustCompile(`\{[^}]+\}`)
	bare := func(route string) string { return name.ReplaceAllString(route, "{}") }
	served, apps := map[string]bool{}, map[string]bool{}
	for _, route := range auth.PhoneSessionRules {
		apps[bare(route)] = true
	}
	for _, root := range []string{"../../internal", "."} {
		if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range pattern.FindAllStringSubmatch(string(src), -1) {
				served[m[1]] = true
				switch on, off := apps[bare(m[1])], slices.Contains(kept, m[1]); {
				case !on && !off:
					t.Errorf("%s registers %q, which no app's session reaches: put it on auth.PhoneSessionRules, or name it in notForApps with who asks it", path, m[1])
				case on && off:
					t.Errorf("%q is on both lists", m[1])
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(served) < 60 {
		t.Fatalf("found only %d reads; the scan is not seeing the handlers", len(served))
	}
	for _, route := range kept {
		if !served[route] {
			t.Errorf("%q is named, and nothing serves it", route)
		}
	}
}

// Invariant: a taf's Card tab reads KIFF's lines from a phone and from a computer, and the list opens nothing else with it
// Category: fail closed, unseen
// Attack: the route as an app asks it, with a phone's session and a computer's that only views; a write at the same address
// Refused: the write, and a read of the same agent that isn't on the list
func TestAnAppReadsATafsCardLines(t *testing.T) {
	gate := auth.DefaultRoutePolicy().Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	phone := auth.Identity{Tenant: "t1", Subject: "ana", MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin), Method: auth.MethodDeveloper,
		DeviceID: "dev_1", DeviceSessionID: "ds_1", DeviceKey: []byte{1}, ApprovalKey: []byte{2}, ApprovalMode: auth.ApprovalModeKey}
	computer := phone
	computer.ApprovalKey, computer.ApprovalMode = nil, auth.ApprovalModeView
	viewer := phone
	viewer.MemberRole, viewer.Roles = membership.RoleViewer, membership.IdentityRoles(membership.RoleViewer)
	for who, id := range map[string]auth.Identity{"a phone": phone, "a computer that views": computer, "a viewer's phone": viewer} {
		for _, c := range []struct {
			method, path string
			want         int
		}{
			{http.MethodGet, "/v1/me/agents/agent:taf/card-lines", http.StatusOK},
			{http.MethodGet, "/v1/me/agents/agent:taf/card-lines?include=use", http.StatusOK},
			{http.MethodPost, "/v1/me/agents/agent:taf/card-lines", http.StatusForbidden},
			{http.MethodGet, "/v1/me/agents/agent:taf/connect-links", http.StatusForbidden},
		} {
			rr, r := httptest.NewRecorder(), httptest.NewRequest(c.method, c.path, nil)
			gate.ServeHTTP(rr, r.WithContext(auth.WithIdentity(r.Context(), id)))
			if rr.Code != c.want {
				t.Errorf("%s, %s %s: %d, want %d: %s", who, c.method, c.path, rr.Code, c.want, rr.Body)
			}
		}
	}
}
