package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// What a connection's record keeps about its account matches planque: for a
// bank connected before planque refused every bank (kiff/planque#1034), the
// organisation's name, its country and the end of its id, read at sign-in, kept
// with that record and used to show the account and to finish a sign-in started
// again only with that same account. No invoice purpose is left, and the page
// says that tafs connects to no bank since that day.
func TestTafsPrivacyNamesWhatABankConnectionKeeps(t *testing.T) {
	var b bytes.Buffer
	if err := TafsPrivacy().Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(b.String(), "&#39;", "'")
	for _, want := range []string{
		"its name or email, and the id its provider, or Composio on a managed connection, gives it",
		"for a bank connected before 24 December 2026, the organisation's name, its country and the last characters of its id",
		"read from the provider when you sign in",
		"and so a sign-in started again finishes only with that same account. tafs connects to no bank since that day.",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("/tafs/privacy lacks %q", want)
		}
	}
	if strings.Contains(s, "so an invoice carries only the fields its country takes") {
		t.Error("/tafs/privacy still gives a bank connection's record an invoice purpose, which nothing uses since banks are refused")
	}
	if strings.Contains(s, "(its name or email), so the app") {
		t.Error("/tafs/privacy still has the account sentence without what a bank connection keeps")
	}
}
