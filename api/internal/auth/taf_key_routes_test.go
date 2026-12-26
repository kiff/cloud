package auth

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// notForATafsKey are the routes an agent's key may be used on (RuntimeKeyRules, AgentKeyOnly) that its gateway key doesn't reach,
// each with why.
var notForATafsKey = map[string]string{
	"GET /v1/me/mandates":                "a taf reads its Card at /v1/me/card; this is another runtime key's",
	"GET /v1/me/mandates/{id}/statement": "the same",
	"POST /v1/agents/{id}/access":        "a taf's runtime asks at /v1/me/access, which names no agent",
}

// Invariant: a route made for an agent's key is one that a taf's key reaches, or one that says why not
// Category: authority
// Attack: a route is marked for an agent's key and the door in front of it, a list of its own, never let that key in: each side's
// test is green, and the taf is refused every time it asks how its pay ended
// Refused: the walk over every such route is red; and what a taf's key never does stays shut, a person's word among it
func TestATafsKeyReachesEachRouteMadeForIt(t *testing.T) {
	taf := Identity{Tenant: "t1", AgentID: "agt_1", APIKey: true, Method: MethodAPIKey, Roles: []string{RoleGatewayAgent}}
	reaches := func(route string, id Identity) bool {
		method, path, _ := strings.Cut(route, " ")
		return GatewayRouteAllowed(httptest.NewRequest(method, regexp.MustCompile(`\{[a-z_]+\}`).ReplaceAllString(path, "x1"), nil), id)
	}
	for route, scope := range RuntimeKeyRules {
		if scope != AgentKeyOnly {
			continue
		}
		if got, why := reaches(route, taf), notForATafsKey[route]; got == (why != "") {
			t.Errorf("%s: a taf's key reaches it %v, and it's said not to: %q", route, got, why)
		}
	}
	for route := range notForATafsKey {
		if RuntimeKeyRules[route] != AgentKeyOnly {
			t.Errorf("%s isn't made for an agent's key any more: take it out", route)
		}
	}
	for _, route := range []string{"POST /v1/me/did-this-happen/{proposal}", "GET /v1/me/did-this-happen", "GET /v1/me/pays", "POST /v1/me/pays/{proposal}",
		"GET /v1/me/pays/{proposal}/{more}", "DELETE /v1/me/pays/{proposal}", "GET /v1/proposals", "GET /v1/me/agents"} {
		if reaches(route, taf) {
			t.Errorf("%s: a taf's key reaches it", route)
		}
	}
	// A client signed in over OAuth runs nobody's taf: it reads no pay.
	client := taf
	client.Metadata = map[string]string{"oauth_grant_id": "g1"}
	if reaches("GET /v1/me/pays/{proposal}", client) {
		t.Error("a signed-in client reads a taf's pay")
	}
}
