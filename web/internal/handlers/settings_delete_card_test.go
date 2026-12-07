package handlers_test

import (
	"strings"
	"testing"
)

// TestSettings_DeleteCardOnlyForWhoMayDelete: Settings → Data & deletion
// shows Delete account only to someone who may delete the account
// (account.delete), and says what stops at once and what a restore
// gives back, in /privacy's words.
func TestSettings_DeleteCardOnlyForWhoMayDelete(t *testing.T) {
	t.Parallel()
	v := freshDashboardView()
	v.Me.Capabilities = []string{"account.export", "account.delete"}
	body := renderSettingsTab(t, v, "data")
	for _, want := range []string{
		`<h2>Danger zone</h2>`,
		"its tafs stop, its connections are signed out and its keys stop working",
		"mailto:privacy@kiff.dev",
		"each connection needs a new sign-in",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the delete card should say %q", want)
		}
	}
	if strings.Contains(body, "after a 30-day grace window") {
		t.Error("the delete card still reads as if nothing happens for 30 days")
	}

	v.Me.Capabilities = []string{"account.export"}
	body = renderSettingsTab(t, v, "data")
	for _, gone := range []string{`<h2>Danger zone</h2>`, `/dashboard/account/delete`} {
		if strings.Contains(body, gone) {
			t.Errorf("someone who may not delete the account sees %q", gone)
		}
	}
}
