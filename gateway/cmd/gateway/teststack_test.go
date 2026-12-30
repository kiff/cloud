package main

import (
	"strings"
	"testing"
)

// Invariant: the test stack's gateway takes tokens for itself alone, and pays with test money
// Category: sign-in and money
// Attack: its own address is left out, and it stands in for people's gateway
// Refused: it doesn't start, and says which setting
func TestTheTestStacksGatewayStartsWithNothingOfPeoples(t *testing.T) {
	whole := map[string]string{"KIFF_ENV": "teststack", "KIFF_GATEWAY_RESOURCE": "https://mcp.test.example/mcp", "KIFF_OAUTH_ISSUER": "https://api.test.example"}
	said := func(name, value string) error {
		return checkTestStack(func(k string) string {
			if k == name {
				return value
			}
			return whole[k]
		})
	}
	if err := said("", ""); err != nil {
		t.Fatalf("whole: %v", err)
	}
	for name, bad := range map[string][]string{"KIFF_GATEWAY_RESOURCE": {"", "https://mcp.kiff.dev/mcp"}, "KIFF_OAUTH_ISSUER": {"", "https://api.kiff.dev", "https://api.test.example/"}, "KIFF_PURCHASES_LIVE": {"on"},
		"KIFF_PLANQUE_URLS": {"https://planque.kiff.dev"}, "KIFF_CONTROL_HOSTS": {"https://cloud.tafs.kiff.dev"}, "KIFF_COACH_URL": {"https://cloud.tafs.kiff.dev/mcp"},
		"KIFF_CONTROL_TRANSPORT_ORIGINS": {"https://cloud.tafs.kiff.dev"}, "KIFF_API_URL": {"https://api.kiff.dev"}, "KIFF_APP_BASE_URL": {"https://app.kiff.dev"}} {
		for _, value := range bad {
			if err := said(name, value); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%q: %v", name, value, err)
			}
		}
	}
	// People's leaves both out, and has its live phase: it starts as before.
	if err := checkTestStack(func(k string) string { return map[string]string{"KIFF_PURCHASES_LIVE": "on"}[k] }); err != nil {
		t.Errorf("people's: %v", err)
	}
}
