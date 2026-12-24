package connection

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: Coach's tools are connected with no other signature only as given, at the one address they have
// Category: authority
// Attack: a tool that a job's yes didn't name, or one of another name, address, read mark or audience than KIFF's list and its
// own address give
// Refused: each, by its own reason; what the yes named, or the account has, passes
func TestWhichOfCoachsToolsNeedNoOtherSignature(t *testing.T) {
	const home, other = "https://tafs.example/v1/mcp", "https://other.example/v1/mcp"
	gateway.SetControlHosts([]string{"https://tafs.example"})
	t.Cleanup(func() { gateway.SetControlHosts(nil) })
	has := []Connection{{Name: "taf_dial", URL: home, Control: true, Mode: gateway.ModeVerify}}
	if !coachGiven(has[0]) {
		t.Fatal("the fixture isn't one of Coach's tools as an account has it")
	}
	one := func(name, tool, url, audience string, read bool) createRequest {
		var r createRequest
		r.Name, r.Tool, r.URL, r.Audience, r.ReadOnly = name, tool, url, audience, read
		return r
	}
	signed := []string{"tafs_state", "taf_task"}
	for name, c := range map[string]struct {
		one    createRequest
		signed []string
		why    string
	}{
		"a look the yes named":          {one("tafs_state", "tafs_state", home, home, true), signed, ""},
		"an act the yes named":          {one("taf_task", "taf_task", home, home, false), signed, ""},
		"one the account has":           {one("taf_dial", "taf_dial", home, "tafs", false), nil, ""},
		"one it has, beside a yes":      {one("taf_dial", "taf_dial", home, "tafs", false), signed, ""},
		"one the yes didn't name":       {one("version_install", "version_install", home, home, false), signed, "hasn't been given"},
		"no yes":                        {one("tafs_state", "tafs_state", home, home, true), nil, "hasn't been given"},
		"at another address":            {one("tafs_state", "tafs_state", other, home, true), signed, "only where Coach's tools already are"},
		"its permits for another":       {one("tafs_state", "tafs_state", home, other, true), signed, "permits are for where"},
		"an act said to be a look":      {one("taf_task", "taf_task", home, home, true), signed, "read mark"},
		"another tool under its name":   {one("tafs_state", "taf_secret", home, home, true), signed, "only as the tool of that name"},
		"a name that's not on the list": {one("taf_secret", "taf_secret", home, home, false), append([]string{"taf_secret"}, signed...), "isn't on KIFF's list"},
	} {
		if got := coachRefused(c.one, home, c.signed, has); (got == "") != (c.why == "") || !strings.Contains(got, c.why) {
			t.Errorf("%s: %q, want %q", name, got, c.why)
		}
	}
}
