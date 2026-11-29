package main

import (
	"net/http"
	"net/http/httptest"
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
