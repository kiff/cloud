package main

import (
	"net/http/httptest"
	"regexp"
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
)

// Invariant: a voice call's session reaches exactly these routes of every
// route the API registers, so a route added later is closed to it until
// it's listed here and in auth.VoiceRouteAllowed.
func TestVoiceSessionReachesOnlyTheListedRoutes(t *testing.T) {
	want := []string{
		"GET /v1/agents/{agent}/halt",
		"GET /v1/halt",
		"GET /v1/me",
		"GET /v1/me/access",
		"GET /v1/me/agent-drafts",
		"GET /v1/me/agent-drafts/{id}",
		"GET /v1/me/agents",
		"GET /v1/me/card-exceptions",
		"GET /v1/me/did-this-happen",
		"GET /v1/me/mandates",
		"POST /v1/me/run-grants",
		"GET /v1/me/usage/credits/runs",
		"POST /v1/auth/device/logout",
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	// The session's own agent is "x", the name every path parameter gets below.
	id := auth.Identity{SessionPurpose: auth.SessionPurposeVoice, SessionAgent: "x"}
	var reached []string
	for _, route := range registeredRoutes(t) {
		method, p, _ := cutRoute(route)
		path := param.ReplaceAllString(p, "x")
		if auth.VoiceRouteAllowed(httptest.NewRequest(method, path, nil), id) {
			reached = append(reached, param.ReplaceAllStringFunc(route, func(string) string { return "{}" }))
		}
	}
	norm := func(rs []string) []string {
		out := make([]string, 0, len(rs))
		for _, r := range rs {
			out = append(out, param.ReplaceAllString(r, "{}"))
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	if got, exp := norm(reached), norm(want); !slices.Equal(got, exp) {
		t.Errorf("a voice session reaches %v\nwant exactly %v", got, exp)
	}
	if auth.VoiceRouteAllowed(httptest.NewRequest("POST", "/v1/auth/device/logout?all=true", nil), id) {
		t.Error("a voice session may sign out everywhere")
	}
	if auth.VoiceRouteAllowed(httptest.NewRequest("GET", "/v1/agents/y/halt", nil), id) {
		t.Error("a voice session reads another agent's halt")
	}
}

func cutRoute(route string) (method, path string, ok bool) {
	for i := 0; i < len(route); i++ {
		if route[i] == ' ' {
			return route[:i], route[i+1:], true
		}
	}
	return route, "", false
}
