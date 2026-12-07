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
// well as the email, and says what a web deletion does at tafs cloud and planque too (api
// tenant/deletion_steps.go): its tafs halt and its connections are signed out at once, a restore
// in the 30 days, asked by email from the account's address or by the link a Settings or API-key deletion emails, resumes them
// (each connection signed in again; its keys are made anew), and once the window ends the
// sweep erases them there before KIFF's own scrub.
func TestPrivacyNamesTheWebDeleteAndWhenItErases(t *testing.T) {
	var b bytes.Buffer
	if err := Privacy().Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(b.String(), "&#39;", "'")
	for _, want := range []string{
		"An account made on the web is deleted in Settings → Data &amp; deletion → <em>Delete account</em>, or by emailing",
		"an email is answered within the GDPR Article 12(3) one-month window",
		"then KIFF's daily sweep erases what KIFF keeps for it.",
		"Its tafs stop at once and its connections are signed out at once. To get it back within the 30 days, the owner emails <a href=\"mailto:privacy@kiff.dev\">privacy@kiff.dev</a> from the account's address; its tafs come back, and each connection needs a new sign-in. Deleted in Settings or with an API key, it can also be restored with the link KIFF emails to the account's address, which works once. Either way, its keys don't come back: new ones need to be made. After the 30 days, its tafs chats, notes and connections are erased too.",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("/privacy lacks %q", want)
		}
	}
	if strings.Contains(s, "being built") || strings.Contains(s, "aren't yet erased") {
		t.Error("/privacy still says a web deletion's erase at tafs is being built")
	}
}

// /security's deletion section says what a web deletion does with /privacy's own words, in each
// of its languages: the delete item's sentences after the grace window are found in it as written.
func TestSecurityDeletionWordsMatchPrivacy(t *testing.T) {
	files, err := filepath.Glob("*security.templ")
	if err != nil {
		t.Fatal(err)
	}
	space := regexp.MustCompile(`\s+`)
	item := regexp.MustCompile(`(?s)<li>(?:[^<]|<(?:[^/]|/[^l]))*?mailto:privacy@kiff\.dev.*?</li>`)
	deletion := regexp.MustCompile(`(?s)<h3 id="deletion">.*?<h3 `)
	for _, f := range files {
		priv := strings.TrimSuffix(f, "security.templ") + "privacy.templ"
		pb, err := os.ReadFile(priv)
		if err != nil {
			t.Fatal(err)
		}
		var li string
		for _, x := range item.FindAllString(string(pb), -1) {
			if strings.Contains(x, "Settings → Data &amp; deletion") {
				li = space.ReplaceAllString(x, " ")
			}
		}
		// The item's last three sentences: what halts at once, a restore, and the erase.
		li = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.TrimSuffix(li, "</li>")), " "))
		sb, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		d := space.ReplaceAllString(deletion.FindString(string(sb)), " ")
		tail := lastSentences(li, 3)
		if tail == "" || !strings.Contains(d, tail) {
			t.Errorf("%s: the deletion section doesn't say %s's words: %q", f, priv, tail)
		}
		if strings.Contains(d, "being built") || strings.Contains(d, "aren't yet erased") {
			t.Errorf("%s: the deletion section still says the erase is being built", f)
		}
	}
}

// lastSentences is the last n sentences of s, split after ". ", the line's own last stop kept.
func lastSentences(s string, n int) string {
	parts := strings.SplitAfter(s, ". ")
	if len(parts) < n {
		return ""
	}
	return strings.TrimSpace(strings.Join(parts[len(parts)-n:], ""))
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
