package pages

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Privacy names the dashboard's own Delete account (Settings → Data & deletion, the
// settingsDangerCard in dashboard_settings.templ, which posts to /dashboard/account/delete) as
// well as the email, and says the erase lands within a day after the 30-day grace window: the
// sweep runs daily and erases each account whose window has ended (api tenant/sweep.go).
func TestPrivacyNamesTheWebDeleteAndWhenItErases(t *testing.T) {
	var b bytes.Buffer
	if err := Privacy().Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(b.String(), "&#39;", "'")
	for _, want := range []string{
		"An account made on the web is deleted in Settings → Data &amp; deletion → <em>Delete account</em>, or by emailing",
		"an email is answered within the GDPR Article 12(3) one-month window",
		"then erase it within a day after the window ends",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("/privacy lacks %q", want)
		}
	}
}

// Every language names the dashboard's path as the screen shows it (the dashboard is in
// English) and keeps the email, in the account item that says how an account is deleted.
func TestPrivacyWebDeleteInEveryLanguage(t *testing.T) {
	files, err := filepath.Glob("*privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	item := regexp.MustCompile(`(?s)<li>(?:[^<]|<(?:[^/]|/[^l]))*?mailto:privacy@kiff\.dev.*?</li>`)
	n := 0
	for _, f := range files {
		if strings.Contains(f, "tafs_") {
			continue
		}
		n++
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, li := range item.FindAllString(string(raw), -1) {
			if strings.Contains(li, "Settings → Data &amp; deletion → <em>Delete account</em>") {
				found++
				if !strings.Contains(li, "30") {
					t.Errorf("%s: the delete item lost its 30 days", f)
				}
			}
		}
		if found != 1 {
			t.Errorf("%s: %d items name Settings → Data & deletion → Delete account with the email, want 1", f, found)
		}
	}
	if n != len(cardLimitsRefused) {
		t.Fatalf("%d privacy pages, %d languages known", n, len(cardLimitsRefused))
	}
}
