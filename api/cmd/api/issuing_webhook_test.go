package main

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/purchase"
)

// The issuer's webhook is served only with both endpoints' secrets: half configured, it isn't served and says which is
// missing, so purchases never run with authorizations answered and nothing ever settled; with neither, it's off.
func TestTheIssuingWebhookNeedsBothSecrets(t *testing.T) {
	env := func(vars map[string]string) func(string) string { return func(k string) string { return vars[k] } }
	store := &purchase.Store{}
	for name, c := range map[string]struct {
		vars  map[string]string
		serve bool
		why   string
	}{
		"neither":          {map[string]string{}, false, ""},
		"the live alone":   {map[string]string{envIssuingWebhookSecret: "whsec_test_live"}, false, envIssuingEventsSecret + " is unset"},
		"the events alone": {map[string]string{envIssuingEventsSecret: "whsec_test_events"}, false, envIssuingWebhookSecret + " is unset"},
		"a blank events":   {map[string]string{envIssuingWebhookSecret: "whsec_test_live", envIssuingEventsSecret: "  "}, false, envIssuingEventsSecret + " is unset"},
		"both":             {map[string]string{envIssuingWebhookSecret: "whsec_test_live", envIssuingEventsSecret: "whsec_test_events", envStripeAPIVersion: "2026-11-18.endive"}, true, ""},
	} {
		hook, why := issuingWebhook(store, nil, env(c.vars))
		if (hook != nil) != c.serve || !strings.HasPrefix(why, c.why) || (c.why == "" && why != "") {
			t.Errorf("%s: served %v, why %q", name, hook != nil, why)
		}
		if hook != nil && (hook.Secret != "whsec_test_live" || hook.EventsSecret != "whsec_test_events" || hook.StripeVersion != "2026-11-18.endive") {
			t.Errorf("%s: %+v", name, hook)
		}
	}
}
