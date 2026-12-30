package main

import (
	"strings"
	"testing"
)

func TestCheckProductionPosture(t *testing.T) {
	prod := map[string]string{
		envDeployEnv:        "production",
		envAuthProv:         "clerk",
		envDatabaseURL:      "postgresql://x",
		envAnchorPrivateKey: "0xabc",
		envRegionTable:      "/opt/kiff/geo/country.csv.gz",
	}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for kk, vv := range prod {
			m[kk] = vv
		}
		m[k] = v
		return m
	}
	cases := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"production, complete", prod, ""},
		{"development skips the checks", map[string]string{envDeployEnv: "development"}, ""},
		{"unset skips the checks", map[string]string{}, ""},
		{"unknown value", map[string]string{envDeployEnv: "prod"}, "unknown KIFF_ENV"},
		{"stub auth", with(envAuthProv, "stub"), "KIFF_AUTH_PROVIDER=clerk"},
		{"auth unset", with(envAuthProv, ""), "KIFF_AUTH_PROVIDER=clerk"},
		{"no database", with(envDatabaseURL, ""), "requires KIFF_DATABASE_URL"},
		{"receipts disabled", with(envReceiptMode, "Disabled"), "KIFF_RECEIPT_MODE=disabled"},
		{"no signing key", with(envAnchorPrivateKey, " "), "random key"},
		{"no region table", with(envRegionTable, ""), "requires KIFF_REGION_TABLE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkProductionPosture(func(k string) string { return tc.env[k] })
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("want nil, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

// Invariant: the test stack's KIFF is held to what people's is, and holds no key and no name of people's
// Category: sign-in and money
// Attack: tries run on a KIFF that takes any typed subject, charges real money, or signs as people's KIFF does
// Refused: it doesn't start, and says which setting
func TestTheTestStacksKIFFStartsAsPeoplesDoesAndWithNothingOfIts(t *testing.T) {
	whole := map[string]string{
		envDeployEnv: "teststack", envAuthProv: "clerk", envDatabaseURL: "postgresql://x", envAnchorPrivateKey: "0xabc", envRegionTable: "/opt/kiff/geo/country.csv.gz",
		envClerkSecret: "sk_test_x", envStripeSecretKey: "rk_test_x", envOAuthIssuer: "https://api.test.example", envOAuthResource: "https://mcp.test.example/mcp",
		envPermitIssuer: "https://api.test.example", envAppBaseURL: "https://app.test.example",
	}
	said := func(name, value string) error {
		return checkProductionPosture(func(k string) string {
			if k == name {
				return value
			}
			return whole[k]
		})
	}
	if err := said("", ""); err != nil {
		t.Fatalf("whole: %v", err)
	}
	for name, bad := range map[string][]string{
		envAuthProv: {"", "stub"}, envDatabaseURL: {""}, envReceiptMode: {"disabled"}, envAnchorPrivateKey: {""}, envRegionTable: {""},
		envClerkSecret: {"sk_live_abc", "x"}, envStripeSecretKey: {"sk_live_abc", "rk_live_"}, envPurchasesLive: {"on", "yes"},
		envOAuthIssuer: {"", "https://api.kiff.dev", "https://api.test.example/"}, envOAuthResource: {"", "https://mcp.kiff.dev/mcp"}, envPermitIssuer: {"", "https://API.kiff.dev", "https://api.test.example/"},
		envAppBaseURL:     {"", "https://app.kiff.dev", "http://app.test.example"},
		envPhoneAlertURLs: {"https://cloud.tafs.kiff.dev/v1/kiff/alerts"}, envYesTafsURL: {"https://cloud.tafs.kiff.dev/v1/kiff-yes"}, envResumeTafsURL: {"https://cloud.tafs.kiff.dev"},
		envDeletionTafsURL: {"https://cloud.tafs.kiff.dev"}, envDeletionPlanqueURL: {"https://planque.kiff.dev"}, envCoachURL: {"https://cloud.tafs.kiff.dev/mcp"},
		"KIFF_CONTROL_HOSTS": {"https://own.test.example,https://cloud.tafs.kiff.dev"}, envPlanqueURLs: {"https://planque.kiff.dev"},
		envAskHostKIFF: {"api.kiff.dev"}, envAskHostGateway: {"mcp.kiff.dev"}, envAskHostTafs: {"cloud.tafs.kiff.dev"}, envAskHostPlanque: {"planque.kiff.dev"},
	} {
		for _, value := range bad {
			if err := said(name, value); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%q: %v", name, value, err)
			}
		}
	}
	// People's has its live keys, as it did.
	if err := checkProductionPosture(func(k string) string {
		return map[string]string{envDeployEnv: "production", envAuthProv: "clerk", envDatabaseURL: "x", envAnchorPrivateKey: "0xabc", envRegionTable: "x",
			envClerkSecret: "sk_live_abc", envStripeSecretKey: "sk_live_abc", envPurchasesLive: "on"}[k]
	}); err != nil {
		t.Errorf("people's: %v", err)
	}
}
