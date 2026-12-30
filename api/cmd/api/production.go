package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kiff/cloud/contract"
)

// envDeployEnv names the environment the binary runs in. The deploy script writes
// KIFF_ENV=production on the production box; anything else is a
// development or test run. A production run refuses to start in a posture
// that would quietly weaken a security property: stub sign-in, which lets
// anyone sign in as anyone, or receipts signed by a throwaway key nobody
// can verify after a restart.
const envDeployEnv = "KIFF_ENV"

// checkProductionPosture returns an error when KIFF_ENV=production, or teststack, the test stack's own KIFF, and the
// rest of the environment would start the API with stub auth, without
// Postgres, with receipts disabled, or with receipts signed by a random
// key. Outside production it only rejects an unknown KIFF_ENV value, so a
// typo cannot turn the checks off.
func checkProductionPosture(getenv func(string) string) error {
	switch strings.ToLower(strings.TrimSpace(getenv(envDeployEnv))) {
	case "", "development", "test":
		return nil
	case "production", contract.TestStack:
	default:
		return fmt.Errorf("unknown %s value %q (expected production, teststack, development, or test)", envDeployEnv, getenv(envDeployEnv))
	}
	// The test stack's says so by its own name: it's held to what people's is, or a try there would say nothing of it.
	kind := strings.ToLower(strings.TrimSpace(getenv(envDeployEnv)))
	var errs []error
	if p := strings.TrimSpace(getenv(envAuthProv)); p != "clerk" {
		errs = append(errs, fmt.Errorf("%s=%s requires %s=clerk (got %q); stub sign-in accepts any typed subject", envDeployEnv, kind, envAuthProv, p))
	}
	if strings.TrimSpace(getenv(envDatabaseURL)) == "" {
		errs = append(errs, fmt.Errorf("%s=%s requires %s", envDeployEnv, kind, envDatabaseURL))
	}
	if strings.EqualFold(strings.TrimSpace(getenv(envReceiptMode)), string(receiptModeDisabled)) {
		errs = append(errs, fmt.Errorf("%s=%s does not allow %s=disabled", envDeployEnv, kind, envReceiptMode))
	}
	if strings.TrimSpace(getenv(envAnchorPrivateKey)) == "" {
		errs = append(errs, fmt.Errorf("%s=%s requires %s; without it receipts are signed by a random key that cannot be verified after a restart", envDeployEnv, kind, envAnchorPrivateKey))
	}
	if strings.TrimSpace(getenv(envRegionTable)) == "" {
		errs = append(errs, fmt.Errorf("%s=%s requires %s; without it no session-starting route checks the caller's country", envDeployEnv, kind, envRegionTable))
	}
	if kind == contract.TestStack {
		errs = append(errs, testStackPosture(getenv)...)
	}
	return errors.Join(errs...)
}

// testStackPosture is why the test stack's KIFF wouldn't start: a key of people's sign-in or of real money, or a name that it signs
// or is called by left out, which would be production's (its defaults). What it holds is worth nothing to production, and nothing of
// production's is worth anything to it.
func testStackPosture(getenv func(string) string) []error {
	var errs []error
	for _, name := range []string{envClerkSecret, envStripeSecretKey} {
		if key := strings.TrimSpace(getenv(name)); key != "" && !testKey(key) {
			errs = append(errs, fmt.Errorf("%s=%s takes a test key alone in %s", envDeployEnv, contract.TestStack, name))
		}
	}
	if on := strings.TrimSpace(getenv(envPurchasesLive)); on != "" && !strings.EqualFold(on, "off") {
		errs = append(errs, fmt.Errorf("%s=%s buys with test money: leave %s out", envDeployEnv, contract.TestStack, envPurchasesLive))
	}
	for _, s := range []struct {
		name string
		own  func(string) bool
	}{{envOAuthIssuer, contract.TestStackOrigin}, {envOAuthResource, contract.TestStackAddress}, {envPermitIssuer, contract.TestStackOrigin}, {envAppBaseURL, contract.TestStackAddress}} {
		if !s.own(getenv(s.name)) {
			errs = append(errs, fmt.Errorf("%s=%s needs %s: an https address of its own, and none of production's", envDeployEnv, contract.TestStack, s.name))
		}
	}
	// Whom it tells, asks and calls: its own stack's, or nobody.
	for _, name := range contract.AtPeoples(getenv, envPhoneAlertURLs, envYesTafsURL, envResumeTafsURL, envDeletionTafsURL, envDeletionPlanqueURL, envCoachURL, "KIFF_CONTROL_HOSTS",
		envPlanqueURLs, envAskHostKIFF, envAskHostGateway, envAskHostTafs, envAskHostPlanque) {
		errs = append(errs, fmt.Errorf("%s=%s has production's address in %s", envDeployEnv, contract.TestStack, name))
	}
	return errs
}

// testKey says a key of Stripe's or Clerk's is one of theirs for tests: sk_test_ or rk_test_.
func testKey(key string) bool {
	return strings.HasPrefix(key, "sk_test_") || strings.HasPrefix(key, "rk_test_")
}
