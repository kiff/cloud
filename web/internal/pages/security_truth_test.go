package pages

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// /security says two things as they are today, in every language.
//
// The signing key: that the application can't extract it holds only once signing moves behind
// a key service, which is still on the roadmap ("KMS-backed signing"). So the current-practices
// row says it isn't done yet and points to the roadmap, and claims no more.
//
// Deletion: the dashboard's own Delete account exists (Settings → Data & deletion), so deletion
// is out of the roadmap and described in the deletion section with the same words as /privacy:
// the 30-day grace window, then the daily sweep for KIFF's side, and what it does at tafs cloud and
// planque (TestSecurityDeletionWordsMatchPrivacy).
func TestSecurityKeyAndDeletionAsTheyAreToday(t *testing.T) {
	files, err := filepath.Glob("*security.templ")
	if err != nil {
		t.Fatal(err)
	}
	keyRow := regexp.MustCompile(`(?s)<div class="security-row">\s*<dt>[^<]*</dt>\s*<dd>(.*?)</dd>`)
	deletion := regexp.MustCompile(`(?s)<h3 id="deletion">.*?<h3 `)
	roadmap := regexp.MustCompile(`(?s)id="roadmap".*?</ul>`)
	n := 0
	for _, f := range files {
		n++
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		m := keyRow.FindStringSubmatch(s)
		if m == nil {
			t.Fatalf("%s: no signing-wallet row", f)
		}
		if !strings.Contains(m[1], `<a href="#roadmap">`) || !strings.Contains(m[1], "KMS") {
			t.Errorf("%s: the signing-wallet row doesn't point to the roadmap's KMS item: %q", f, m[1])
		}
		if strings.Contains(m[1], "interface") {
			t.Errorf("%s: the signing-wallet row still claims the service interface: %q", f, m[1])
		}
		d := deletion.FindString(s)
		for _, want := range []string{"Settings → Data &amp; deletion → <em>Delete account</em>", "mailto:privacy@kiff.dev", "30"} {
			if !strings.Contains(d, want) {
				t.Errorf("%s: the deletion section lacks %q", f, want)
			}
		}
		r := roadmap.FindString(s)
		if r == "" || !strings.Contains(r, "KMS") {
			t.Errorf("%s: the roadmap lost its KMS item", f)
		}
		if strings.Contains(s, "kiff-tenant delete") || strings.Contains(r, "privacy@kiff.dev") {
			t.Errorf("%s: self-serve deletion is still on the roadmap", f)
		}
	}
	if n != 8 {
		t.Errorf("checked %d /security pages, want 8", n)
	}
}
