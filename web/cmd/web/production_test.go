package main

import (
	"strings"
	"testing"
)

func TestCheckProductionPosture(t *testing.T) {
	cases := []struct {
		env     map[string]string
		wantErr string
	}{
		{map[string]string{envDeployEnv: "production", envAuthProvider: "clerk", envRegionTable: "/opt/kiff/geo/country.csv.gz"}, ""},
		{map[string]string{envDeployEnv: "production", envAuthProvider: "clerk"}, "requires KIFF_REGION_TABLE"},
		{map[string]string{envDeployEnv: "production", envAuthProvider: "clerk", envRegionTable: "/opt/kiff/geo/country.csv.gz", envCookieSecure: "true"}, ""},
		{map[string]string{envDeployEnv: "production", envAuthProvider: "clerk", envRegionTable: "/opt/kiff/geo/country.csv.gz", envCookieSecure: "false"}, "session cookie to be Secure"},
		{map[string]string{envDeployEnv: "production", envAuthProvider: "clerk", envRegionTable: "/opt/kiff/geo/country.csv.gz", envCookieSecure: " Off "}, "session cookie to be Secure"},
		{map[string]string{envDeployEnv: "production", envAuthProvider: "clerk", envRegionTable: "/opt/kiff/geo/country.csv.gz", envCookieSecure: "0"}, "session cookie to be Secure"},
		{map[string]string{envAuthProvider: "stub", envCookieSecure: "false"}, ""},
		{map[string]string{envDeployEnv: "production", envAuthProvider: "stub"}, "requires KIFF_AUTH_PROVIDER=clerk"},
		{map[string]string{envDeployEnv: "production"}, "requires KIFF_AUTH_PROVIDER=clerk"},
		{map[string]string{envAuthProvider: "stub"}, ""},
		{map[string]string{envDeployEnv: "prod"}, "unknown KIFF_ENV"},
		{map[string]string{envDeployEnv: "teststack", envAuthProvider: "clerk", envRegionTable: "x", envClerkSecretKey: "sk_test_x", envClerkPublishableKey: "pk_test_x"}, ""},
		{map[string]string{envDeployEnv: "teststack", envAuthProvider: "stub", envRegionTable: "x"}, "requires KIFF_AUTH_PROVIDER=clerk"},
		{map[string]string{envDeployEnv: "teststack", envAuthProvider: "clerk"}, "requires KIFF_REGION_TABLE"},
		{map[string]string{envDeployEnv: "teststack", envAuthProvider: "clerk", envRegionTable: "x", envClerkSecretKey: "sk_live_abc"}, "test keys alone"},
		{map[string]string{envDeployEnv: "teststack", envAuthProvider: "clerk", envRegionTable: "x", envClerkPublishableKey: "pk_live_xyz"}, "test keys alone"},
		{map[string]string{envDeployEnv: "teststack", envAuthProvider: "clerk", envRegionTable: "x", envAppHost: "app.kiff.dev"}, envAppHost},
		{map[string]string{envDeployEnv: "teststack", envAuthProvider: "clerk", envRegionTable: "x", envCookieDomain: ".kiff.dev"}, envCookieDomain},
	}
	for _, tc := range cases {
		err := checkProductionPosture(func(k string) string { return tc.env[k] })
		if tc.wantErr == "" {
			if err != nil {
				t.Errorf("%v: want nil, got %v", tc.env, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%v: want error containing %q, got %v", tc.env, tc.wantErr, err)
		}
	}
}
