package main

import (
	"fmt"
	"strings"

	"github.com/kiff/cloud/contract"
)

// envDeployEnv names the environment the binary runs in; the deploy script writes
// KIFF_ENV=production on the production box. A production run refuses
// stub sign-in, which lets anyone sign in as anyone.
const envDeployEnv = "KIFF_ENV"

// checkProductionPosture returns an error when KIFF_ENV=production and
// KIFF_AUTH_PROVIDER is anything but clerk, KIFF_REGION_TABLE is unset, or
// KIFF_COOKIE_SECURE turns the session cookie's Secure flag off. Outside production it only
// rejects an unknown KIFF_ENV value, so a typo cannot turn the check off.
func checkProductionPosture(getenv func(string) string) error {
	switch strings.ToLower(strings.TrimSpace(getenv(envDeployEnv))) {
	case "", "development", "test":
		return nil
	case "production", contract.TestStack:
	default:
		return fmt.Errorf("unknown %s value %q (expected production, teststack, development, or test)", envDeployEnv, getenv(envDeployEnv))
	}
	kind := strings.ToLower(strings.TrimSpace(getenv(envDeployEnv)))
	if p := strings.TrimSpace(getenv(envAuthProvider)); p != "clerk" {
		return fmt.Errorf("%s=%s requires %s=clerk (got %q); stub sign-in accepts any typed subject", envDeployEnv, kind, envAuthProvider, p)
	}
	if strings.TrimSpace(getenv(envRegionTable)) == "" {
		return fmt.Errorf("%s=%s requires %s; without it the sign-in pages don't check the caller's country", envDeployEnv, kind, envRegionTable)
	}
	if !parseBoolEnv(getenv(envCookieSecure), true) {
		return fmt.Errorf("%s=%s requires the session cookie to be Secure (got %s=%q)", envDeployEnv, kind, envCookieSecure, getenv(envCookieSecure))
	}
	if kind == contract.TestStack {
		// People sign in at its own Clerk alone.
		if s, p := strings.TrimSpace(getenv(envClerkSecretKey)), strings.TrimSpace(getenv(envClerkPublishableKey)); s != "" && !strings.HasPrefix(s, "sk_test_") || p != "" && !strings.HasPrefix(p, "pk_test_") {
			return fmt.Errorf("%s=%s takes Clerk's test keys alone", envDeployEnv, contract.TestStack)
		}
		if at := contract.AtPeoples(getenv, "KIFF_API_BASE_URL", "KIFF_GATEWAY_BASE_URL", envAppHost, envCookieDomain, envClerkFrontendAPI, envPlanqueURL, envPublicAPIURL, envPublicGatewayURL); len(at) > 0 {
			return fmt.Errorf("%s=%s has production's address in %s", envDeployEnv, contract.TestStack, strings.Join(at, ", "))
		}
	}
	return nil
}
