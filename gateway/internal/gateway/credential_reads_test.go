package gateway

import "testing"

// Google Analytics' own app answers the same measurement protocol secrets as
// googlesuper's list. planque keeps the app's name google_analytics as
// google-analytics, and the gateway keeps that slug, so its table is named
// with the hyphen.
func TestTheAnalyticsAppsMeasurementSecretIsNotAPlainRead(t *testing.T) {
	rt := realTool{"google-analytics", "GOOGLE_ANALYTICS_LIST_MEASUREMENT_PROTOCOL_SECRETS", "answers each measurement protocol secret's value"}
	tl := rt.managed()
	tl.ReadOnly = true
	if c, why := tl.ClassBy(); !c.Gated() {
		t.Errorf("%s %s (%s): served as %s (%s), not gated", rt.app, rt.name, rt.does, c, why)
	}
}

// The credential rows hold only their own tools: a read beside them that
// answers no secret stays a read.
func TestTheCredentialRowsHoldOnlyTheirOwnTools(t *testing.T) {
	for _, rt := range []realTool{
		{"supabase", "SUPABASE_LIST_ALL_PROJECTS", "lists projects"},
		{"supabase", "SUPABASE_GET_PROJECT_SIGNING_KEYS", "answers public keys only"},
		{"googlesuper", "GOOGLESUPER_LIST_PROPERTIES", "lists properties"},
		{"google-analytics", "GOOGLE_ANALYTICS_LIST_PROPERTIES", "lists properties"},
	} {
		tl := rt.managed()
		tl.ReadOnly = true
		if c, why := tl.ClassBy(); c != ClassRead {
			t.Errorf("%s %s (%s): served as %s (%s), not a read", rt.app, rt.name, rt.does, c, why)
		}
	}
}
