package stack_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/stack"
	"github.com/kiff/cloud/contract"
)

func env(kv ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) string { return m[k] }
}

func own(kv ...string) func(string) string {
	return env(append([]string{contract.EnvName, contract.TestStack, stack.EnvTafsWeb, "https://web.test.example", stack.EnvSite, "https://test.example", stack.EnvSignIns, "https://accounts.test.example/user"}, kv...)...)
}

// Invariant: the KIFF that people use answers its own addresses' pages alone, and no setting moves them
// Category: sign-in
// Attack: a setting on production names another page, which then reads a person's answers or takes their sign-in and passkey
// Refused: production, and any KIFF that isn't the test stack's, doesn't start with one set
func TestOnlyTheTestStackHasAddressesOfItsOwn(t *testing.T) {
	for _, kind := range []string{"production", "", "development", "test", "Production"} {
		a, err := stack.Read(env(contract.EnvName, kind))
		if err != nil || a != stack.Production {
			t.Errorf("%q: %+v %v", kind, a, err)
		}
		for _, name := range []string{stack.EnvTafsWeb, stack.EnvSite, stack.EnvSignIns} {
			if a, err := stack.Read(env(contract.EnvName, kind, name, "https://web.test.example")); err == nil || a != stack.Production {
				t.Errorf("%q with %s: %+v %v", kind, name, a, err)
			}
		}
	}
}

// The test stack has each of its own, whole, and none of production's.
func TestTheTestStackHasEachOfItsOwn(t *testing.T) {
	a, err := stack.Read(own())
	if err != nil || a != (stack.Addresses{TafsWeb: "https://web.test.example", Site: "https://test.example", SignIns: "https://accounts.test.example/user"}) {
		t.Fatalf("%+v %v", a, err)
	}
	for _, bad := range []string{"", "http://test.example", "test.example", "https://test.example/", "https://TEST.example", "https://a@test.example", "https://test.example?x=1",
		"https://test.example#x", "https://kiff.dev", "https://kiff.dev:8443", "https://tafs.kiff.dev", "https://accounts.kiff.dev"} {
		for _, name := range []string{stack.EnvTafsWeb, stack.EnvSite} {
			if _, err := stack.Read(own(name, bad)); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%q: %v", name, bad, err)
			}
		}
	}
	if _, err := stack.Read(own(stack.EnvSignIns, "https://accounts.kiff.dev/user")); err == nil {
		t.Error("the test stack sends people to production's sign-ins")
	}
}

// A passkey of one KIFF is nothing to the other: another site, on another origin.
func TestAPasskeyIsForItsOwnStack(t *testing.T) {
	app := []auth.AndroidApp{}
	if rp := stack.Production.Passkeys(app); rp.ID != "kiff.dev" || !slices.Equal(rp.Origins, []string{"https://kiff.dev"}) {
		t.Errorf("production's: %+v", rp)
	}
	if rp := stack.Production.OpsPasskeys("https://elsewhere.example"); rp.ID != "kiff.dev" || !slices.Equal(rp.Origins, []string{"https://app.kiff.dev"}) {
		t.Errorf("production's operators': %+v", rp)
	}
	a, _ := stack.Read(own())
	if rp := a.Passkeys(app); rp.ID != "test.example" || !slices.Equal(rp.Origins, []string{"https://test.example"}) {
		t.Errorf("the test stack's: %+v", rp)
	}
	if rp := a.OpsPasskeys("https://app.test.example/"); rp.ID != "test.example" || !slices.Equal(rp.Origins, []string{"https://app.test.example"}) {
		t.Errorf("the test stack's operators': %+v", rp)
	}
}
