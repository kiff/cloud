package gateway

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
)

// A try on a test stack is worth what it has in common with what people have. Its planque isn't one this KIFF runs beside
// (KIFF_PLANQUE_URLS), so its tools were kept with no app and no vendor's name, and classed by the name an agent gave them. A
// test grant is one planque's address with one account: on that account alone, and at that address alone, a tool is
// planque's as any other is.

// testGrant is an entry of KIFF_PLANQUE_TEST_GRANTS, in its parts.
type testGrant struct{ scheme, host, account string }

var (
	testGrants  atomic.Pointer[[]testGrant]
	accountName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// SetTestGrants sets the test grants from the setting: entries of https://<planque>/mcp/<account>, comma-separated. One that
// names no account, or more than one, or the host of a planque this KIFF runs beside, is an error, and none is set.
func SetTestGrants(setting string, planques []string) error {
	var gs []testGrant
	for i, raw := range strings.Split(setting, ",") {
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		// The entry's place and not its words: it names an account.
		fault := func(why string) error { return fmt.Errorf("test grant %d: %s", i+1, why) }
		u, parts, ok := grantParts(raw)
		switch {
		case !ok || u.Scheme != "https":
			return fault("want https://<planque>/mcp/<account>")
		case len(parts) != 1 || !accountName.MatchString(parts[0]):
			return fault("it names one account, by its id")
		case onRelayHost(raw, planques):
			return fault("that planque is one KIFF runs beside, for every account")
		}
		gs = append(gs, testGrant{u.Scheme, strings.ToLower(u.Host), parts[0]})
	}
	testGrants.Store(&gs)
	return nil
}

// grantParts is a planque address and what stands after its /mcp/, in parts. ok is false for one with anything beside a
// plain scheme, host and path.
func grantParts(raw string) (u *url.URL, parts []string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.EscapedPath() != u.Path {
		return nil, nil, false
	}
	rest, ok := strings.CutPrefix(u.Path, "/mcp/")
	return u, strings.Split(rest, "/"), ok
}

// testGrantOf is the account and grant of a relay tool at a test grant's address, which is its permits' audience too. Both ""
// for any other tool.
func testGrantOf(mode, address, audience string) (account, grant string) {
	gs := testGrants.Load()
	if gs == nil || len(*gs) == 0 || mode != ModeRelay || audience != address {
		return "", ""
	}
	u, parts, ok := grantParts(address)
	if !ok || len(parts) != 2 || parts[1] == "" {
		return "", ""
	}
	for _, g := range *gs {
		if u.Scheme == g.scheme && strings.ToLower(u.Host) == g.host && parts[0] == g.account {
			return parts[0], parts[1]
		}
	}
	return "", ""
}

// OnTestGrant is the grant of a tool that tenant connects at a test grant's address, or "": the account in the address is its
// own.
func OnTestGrant(tenant, mode, address, audience string) string {
	if account, grant := testGrantOf(mode, address, audience); account != "" && account == tenant {
		return grant
	}
	return ""
}

// onTestGrant is OnTestGrant for a tool that's connected. Its vendor's name was kept only if its own account connected it.
func (t Tool) onTestGrant() string {
	if t.VendorTool == "" {
		return ""
	}
	_, grant := testGrantOf(t.Mode, t.UpstreamURL, t.Audience)
	return grant
}
