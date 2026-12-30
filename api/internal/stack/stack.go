// Package stack says which KIFF this one is: the one that people use, or the test stack's own, which a try runs on. They're the same
// program, held to the same at their start (cmd/api's posture), and only their keys, data and addresses differ. Most addresses are
// settings of their own already; here are those that stood in the code.
package stack

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/contract"
)

// The test stack's own addresses. No other KIFF may have them set: production's stand here, where nobody changes them by a setting.
const (
	EnvTafsWeb = "KIFF_TAFS_WEB_ORIGIN"
	EnvSite    = "KIFF_SITE_ORIGIN"
	EnvSignIns = "KIFF_SIGN_INS_URL"
)

// Addresses are where a KIFF's people are.
type Addresses struct {
	// TafsWeb is the origin of tafs on the web: the one page of another origin that a browser may read KIFF's answers from, and
	// where a sign-in made there goes back to.
	TafsWeb string
	// Site is the origin that a passkey is made and used on. Its host is what the passkey is for.
	Site string
	// SignIns is the page where a person sees the devices they're signed in on.
	SignIns string
}

// Production is the KIFF that people use.
var Production = Addresses{TafsWeb: "https://tafs.kiff.dev", Site: "https://kiff.dev", SignIns: "https://accounts.kiff.dev/user"}

// Read is this KIFF's addresses. The test stack has each of its own, whole, and none of production's: a try that sends somebody to
// production's page is no try. Anywhere else one that's set stops the start.
func Read(getenv func(string) string) (Addresses, error) {
	a := Production
	test := contract.IsTestStack(getenv)
	var errs []error
	for _, s := range []struct {
		env string
		to  *string
		own func(string) bool
	}{{EnvTafsWeb, &a.TafsWeb, contract.TestStackOrigin}, {EnvSite, &a.Site, contract.TestStackOrigin}, {EnvSignIns, &a.SignIns, contract.TestStackAddress}} {
		said := strings.TrimSpace(getenv(s.env))
		switch {
		case !test && said != "":
			errs = append(errs, fmt.Errorf("%s is the test stack's: only a KIFF with %s=%s has one", s.env, contract.EnvName, contract.TestStack))
		case !test:
		case !s.own(said):
			errs = append(errs, fmt.Errorf("%s=%s needs %s: an https address of its own, and none of production's", contract.EnvName, contract.TestStack, s.env))
		default:
			*s.to = said
		}
	}
	return a, errors.Join(errs...)
}

// Passkeys is who a's passkeys are for, with the Android apps' origins (auth.PasskeyRelyingParty).
func (a Addresses) Passkeys(apps []auth.AndroidApp) auth.RelyingParty {
	return auth.PasskeyRelyingParty(a.kiff(), apps)
}

// OpsPasskeys is who an operator's passkey is for, used on the dashboard's origin: appBaseURL's in the test stack.
func (a Addresses) OpsPasskeys(appBaseURL string) auth.RelyingParty {
	if a == Production {
		return auth.OpsRelyingParty
	}
	return auth.RelyingParty{ID: a.kiff().ID, Origins: []string{strings.TrimRight(appBaseURL, "/")}}
}

func (a Addresses) kiff() auth.RelyingParty {
	if a == Production {
		return auth.KiffRelyingParty
	}
	return auth.RelyingParty{ID: strings.TrimPrefix(a.Site, "https://"), Origins: []string{a.Site}}
}
