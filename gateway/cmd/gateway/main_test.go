package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestRobotsDisallowsAll(t *testing.T) {
	rr := httptest.NewRecorder()
	robots(rr, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	if rr.Code != http.StatusOK || rr.Body.String() != "User-agent: *\nDisallow: /\n" {
		t.Fatalf("GET /robots.txt: got %d %q", rr.Code, rr.Body.String())
	}
}

// Purchases in the gateway are on with KIFF_PURCHASES=on, for the accounts KIFF_PURCHASES_TENANTS names; in the test
// phase (KIFF_PURCHASES_LIVE not on), none named is purchases off for every account, with why, never every account.
func TestATestPhaseThatNamesNoAccountDescribesNoPay(t *testing.T) {
	env := func(vars map[string]string) func(string) string { return func(k string) string { return vars[k] } }
	for name, c := range map[string]struct {
		vars    map[string]string
		on      bool
		tenants int
		off     string
	}{
		"off":                    {map[string]string{}, false, 0, ""},
		"test phase, none named": {map[string]string{"KIFF_PURCHASES": "on"}, false, 0, noTestAccount},
		"test phase, blank list": {map[string]string{"KIFF_PURCHASES": "on", "KIFF_PURCHASES_TENANTS": " , "}, false, 0, noTestAccount},
		"test phase, one named":  {map[string]string{"KIFF_PURCHASES": "on", "KIFF_PURCHASES_TENANTS": "t_test"}, true, 1, ""},
		"live phase, none named": {map[string]string{"KIFF_PURCHASES": "on", "KIFF_PURCHASES_LIVE": "on"}, true, 0, ""},
	} {
		on, tenants, off := purchasesOn(env(c.vars))
		if on != c.on || len(tenants) != c.tenants || off != c.off {
			t.Errorf("%s: on %v, tenants %v, off %q", name, on, tenants, off)
		}
	}
}

// The connection handler is given the control transport, so every listing
// it makes (discover, connect, the probe) is redacted of it in production,
// not only in tests that set it.
func TestTheConnectionHandlerIsGivenTheControlTransport(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i := strings.Index(s, "connections := &connection.Handler{")
	if i < 0 {
		t.Fatal("main.go makes no connection.Handler")
	}
	end := strings.Index(s[i:], "}\n	connections.Register(mux)")
	if end < 0 || !strings.Contains(s[i:i+end], "ControlTransport: controlTransport") {
		t.Fatalf("the connection handler isn't given the control transport: %s", s[i:i+max(end, 0)])
	}
	// And the gateway asks it for a relay's own tools: without this each stays as it was when it was connected.
	if !strings.Contains(s[i:], "\n	g.OwnWords = connections.OwnWords") {
		t.Error("the gateway isn't given what reads a relay's own tools again")
	}
}

// The planques beside this KIFF are set before the gateway records its tools'
// classes at start: a reviewed row that holds only by planque's cut (the
// charge read) lowers a tool only on one of their grants, so recorded before
// them, every such grant was raised by its name at each start.
func TestThePlanquesAreSetBeforeTheClassesAreRecorded(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	set, record := strings.Index(s, "gateway.SetPlanqueURLs("), strings.Index(s, "catalog.RecordClasses(")
	if set < 0 || record < 0 || set > record {
		t.Fatalf("SetPlanqueURLs at %d, RecordClasses at %d: the planques must be set first", set, record)
	}
}
