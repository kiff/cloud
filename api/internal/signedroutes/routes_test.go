package signedroutes

import (
	"slices"
	"testing"
)

func wordsFor(word AskWord) []string {
	var out []string
	for _, r := range All {
		if r.Ask.Is(word) {
			out = append(out, r.Service+" "+r.Pattern)
		}
	}
	slices.Sort(out)
	return out
}

// Invariant: a computer asks its phone only for the acts named here, each read by somebody in review
// Category: authority
// Attack: a route's word is turned to AskYes in its own line, and a compromised computer asks for it from that day
// Refused: this list must be changed with it
func TestEveryActAComputerMayAskForIsNamed(t *testing.T) {
	want := []string{
		"gateway POST /v1/connections/batch",
		"kiff POST /v1/agents/{id}/resume",
		"kiff POST /v1/me/agent-drafts/{id}/confirm",
		"kiff POST /v1/me/card-exceptions/{id}/approve-once",
		"kiff POST /v1/me/did-this-happen/{proposal}",
		"kiff POST /v1/me/mandates",
		"kiff POST /v1/me/mandates/{id}/extra-room",
		"kiff POST /v1/resume",
		"planque POST /v1/accounts/{tenant}/grants/{id}/approve",
		"planque POST /v1/accounts/{tenant}/grants/{id}/connect-fresh",
		"planque POST /v1/accounts/{tenant}/grants/{id}/connect-landed",
		"tafs DELETE /v1/tafs/{taf}",
		"tafs POST /v1/tafs/{taf}/cases/{case}/actions",
		"tafs POST /v1/tafs/{taf}/trial/install",
		"tafs POST /v1/tafs/{taf}/versions/{n}/live",
		"tafs POST /v1/tafs/{taf}/versions/{n}/switch",
	}
	if got := wordsFor(AskYes); !slices.Equal(got, want) {
		t.Errorf("a computer may ask for\n%q\nwant\n%q", got, want)
	}
}

// Invariant: what no ask may name stays so
// Category: authority
// Attack: one of these loses its word, or its row
// Refused: each is named here
func TestEveryActNoComputerMayAskForIsNamed(t *testing.T) {
	want := []string{
		"kiff DELETE /v1/groups/{id}",
		"kiff DELETE /v1/groups/{id}/members/{subject}",
		"kiff DELETE /v1/me/alert-targets/{id}",
		"kiff DELETE /v1/me/devices/{id}",
		"kiff DELETE /v1/me/passkeys/{id}",
		"kiff GET /v1/me/card-exceptions/{id}",
		"kiff POST /v1/account-deletions",
		"kiff POST /v1/agents/{id}/grants",
		"kiff POST /v1/keys",
		"kiff POST /v1/me/agent-drafts",
		"kiff POST /v1/me/agents",
		"kiff POST /v1/me/asks",
		"kiff POST /v1/me/asks/{id}/decline",
		"kiff POST /v1/me/card-exceptions/{id}/allow-draft",
		"kiff POST /v1/me/card-exceptions/{id}/change-card",
		"kiff POST /v1/me/delete",
		"kiff POST /v1/me/device/approval-key",
		"kiff POST /v1/me/device/relink",
		"kiff POST /v1/me/devices/{id}/lift-ask-pause",
		"kiff POST /v1/me/domain/draft/activate",
		"kiff POST /v1/me/pairings",
		"kiff POST /v1/me/passkeys",
		"kiff POST /v1/me/window",
		"kiff POST /v1/me/window/{id}/renew",
		"kiff PUT /v1/groups/{id}/members/{subject}",
		"kiff PUT /v1/me/sign-in",
		"kiff PUT /v1/me/usage/ai",
		"kiff PUT /v1/me/usage/limit",
		"kiff PUT /v1/me/usage/voice",
		"tafs POST /v1/account/delete",
		"tafs POST /v1/me/data-export",
	}
	if got := wordsFor(AskNever); !slices.Equal(got, want) {
		t.Errorf("no computer may ask for\n%q\nwant\n%q", got, want)
	}
}

// Invariant: every route that wants a signature says who signs it and what a computer may do about it
// Category: authority
// Attack: a row with a word nobody defined, one twice, or an approval that a computer's own key is said to be enough for
// Refused: none of them stands
func TestEverySignedRouteHasItsWord(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range All {
		name := r.Service + " " + r.Pattern
		method, path := r.MethodAndPath()
		if seen[name] || method == "" || path == "" || path[0] != '/' {
			t.Errorf("%s: twice, or no route", name)
		}
		seen[name] = true
		if r.By < ByDevice || r.By > ByCheck || !r.Ask.Is(AskOwn) && !r.Ask.Is(AskYes) && !r.Ask.Is(AskNever) {
			t.Errorf("%s: no word", name)
		}
		if r.Ask.Is(AskOwn) != (r.By == ByDevice) && !r.Ask.Is(AskNever) {
			t.Errorf("%s: a computer's own key isn't enough for it, and it says so", name)
		}
	}
}

// Invariant: what any device's key is enough for is named here, one by one
// Category: authority
// Attack: a new act that lets more be spent is written as a plain one, and a computer whose key asks nobody signs it
// Refused: this list must be changed with it, and read by somebody
func TestEveryActAnyDevicesKeySignsIsNamed(t *testing.T) {
	want := []string{
		"DELETE /v1/agents/{id}/grants",
		"DELETE /v1/keys/{id}",
		"DELETE /v1/me/agent-drafts/{id}/trial",
		"GET /v1/me/export",
		"PATCH /v1/groups/{id}",
		"POST /v1/groups",
		"POST /v1/me/agents/{id}/archive",
		"POST /v1/me/alert-targets",
		"POST /v1/me/asks",
		"POST /v1/me/asks/{id}/cancel",
		"POST /v1/me/delete",
		"POST /v1/me/device/approval-key",
		"POST /v1/me/did-this-happen/{proposal}/check",
		"POST /v1/me/pack-requests/{id}/decline",
		"POST /v1/me/window/{id}/close",
		"PUT /v1/me/time-zone",
	}
	got := KIFFs(ByDevice)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("any device's key signs\n%q\nwant\n%q", got, want)
	}
}
