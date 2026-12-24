package gateway

import (
	"strings"
	"testing"
)

const testStack = "https://planque.test.example/mcp/tnt_ours"

func testGrantsSet(t *testing.T) {
	t.Helper()
	if err := SetTestGrants(testStack, []string{testPlanque}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetTestGrants("", nil) })
}

// Invariant: a test planque's word counts for one account, at one address
// Category: authority
// Attack: another account, another host, a longer account or host, a port, a user, a query, or another audience passes for the
// address that's named
// Refused: the address is compared in its parts, and it's the permits' audience and the caller's own account
func TestATestGrantIsOneAddressAndOneAccount(t *testing.T) {
	testGrantsSet(t)
	const at = testStack + "/grt_1"
	if got := OnTestGrant("tnt_ours", ModeRelay, at, at); got != "grt_1" {
		t.Fatalf("the grant itself: %q", got)
	}
	for name, c := range map[string]struct{ tenant, mode, address, audience string }{
		"another account connects it":   {"tnt_other", ModeRelay, at, at},
		"no account":                    {"", ModeRelay, at, at},
		"another account's grant":       {"tnt_other", ModeRelay, "https://planque.test.example/mcp/tnt_other/grt_1", ""},
		"a longer account":              {"tnt_ours", ModeRelay, "https://planque.test.example/mcp/tnt_oursx/grt_1", ""},
		"a longer host":                 {"tnt_ours", ModeRelay, "https://planque.test.example.evil.example/mcp/tnt_ours/grt_1", ""},
		"a port":                        {"tnt_ours", ModeRelay, "https://planque.test.example:8443/mcp/tnt_ours/grt_1", ""},
		"a user":                        {"tnt_ours", ModeRelay, "https://planque.test.example@evil.example/mcp/tnt_ours/grt_1", ""},
		"with no TLS":                   {"tnt_ours", ModeRelay, "http://planque.test.example/mcp/tnt_ours/grt_1", ""},
		"a query":                       {"tnt_ours", ModeRelay, at + "?x=1", ""},
		"an escape":                     {"tnt_ours", ModeRelay, "https://planque.test.example/mcp/tnt%5Fours/grt_1", ""},
		"a step up":                     {"tnt_ours", ModeRelay, testStack + "/../tnt_ours/grt_1", ""},
		"no grant":                      {"tnt_ours", ModeRelay, testStack + "/", ""},
		"another audience":              {"tnt_ours", ModeRelay, at, testPlanque + "/mcp/tnt_ours/grt_1"},
		"a tool that checks for itself": {"tnt_ours", ModeVerify, at, at},
	} {
		audience := c.audience
		if audience == "" {
			audience = c.address
		}
		if got := OnTestGrant(c.tenant, c.mode, c.address, audience); got != "" {
			t.Errorf("%s: taken as %q", name, got)
		}
	}
}

// An entry that would say more than one planque and one account stops the start, and none is set.
func TestATestGrantNamesOnePlanqueAndOneAccount(t *testing.T) {
	testGrantsSet(t)
	for _, wrong := range []string{
		"https://planque.test.example", "https://planque.test.example/mcp", "https://planque.test.example/mcp/", "https://planque.test.example/mcp/*",
		testStack + "/grt_1", "http://planque.test.example/mcp/tnt_ours", testStack + "?all=1", "tnt_ours",
		testPlanque + "/mcp/tnt_ours", "https://PLANQUE.example/mcp/tnt_ours", testStack + ",https://planque.test.example/mcp/",
	} {
		err := SetTestGrants(wrong, []string{testPlanque})
		if err == nil || strings.Contains(err.Error(), "tnt_") {
			t.Errorf("%s: %v", wrong, err)
		}
	}
	const at = testStack + "/grt_1"
	if OnTestGrant("tnt_ours", ModeRelay, at, at) == "" {
		t.Error("a wrong setting took away the one that stood")
	}
}

// On its test grant a tool is classed as it is for people, by its app's reviewed row and what planque leaves out; connected by
// anybody else at that address, which kept no vendor's name, it isn't.
func TestATestGrantsToolIsClassedAsPeoplesIs(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	testGrantsSet(t)
	on := func(base string, vendor, app string) Tool {
		at := base + "/grt_1"
		return Tool{Name: "ledger", VendorTool: vendor, App: app, ReadOnly: true, Mode: ModeRelay, UpstreamURL: at, Audience: at}
	}
	const look = "GMAIL_FETCH_EMAILS"
	want := on(testPlanque+"/mcp/tnt_1", look, "gmail").ClassRecord()
	if got := on(testStack, look, "gmail").ClassRecord(); want.Class != string(ClassRead) || got.Class != want.Class || got.HandsOut != want.HandsOut || got.Known != want.Known {
		t.Errorf("on a test grant %+v, for people %+v", got, want)
	}
	if onPlanqueGrant(on(testStack, "", "")) || !onPlanqueGrant(on(testStack, look, "gmail")) || onPlanqueGrant(on("https://planque.test.example/mcp/tnt_other", look, "gmail")) {
		t.Error("whose word counts at that address")
	}
}

// The listing names a test grant's tool by its vendor's own name, as it does on people's planque, so whoever reads the list
// there reads it as here; and nobody else's at that address.
func TestATestGrantsToolIsListedByItsVendorsName(t *testing.T) {
	relays := []string{testPlanque}
	testGrantsSet(t)
	on := func(at string) Tool {
		return Tool{Name: "ledger", VendorTool: "GMAIL_FETCH_EMAILS", App: "gmail", Mode: ModeRelay, UpstreamURL: at, Audience: at}
	}
	for at, want := range map[string]any{
		testStack + "/grt_1":                               "GMAIL_FETCH_EMAILS",
		testPlanque + "/mcp/tnt_1/grt_1":                   "GMAIL_FETCH_EMAILS",
		"https://planque.test.example/mcp/tnt_other/grt_1": nil,
	} {
		if got := toolMeta(on(at), relays)[MetaVendorTool]; got != want {
			t.Errorf("%s: listed as %v, want %v", at, got, want)
		}
	}
}
