package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// /privacy §11 says who KIFF tells about a personal-data breach, in every language: customers as
// their processor (Article 33(2), the DPA's Section 13), and, for the data KIFF decides on itself,
// the Estonian Data Protection Inspectorate (Article 33(1), linked as in §16) and the people
// affected when the risk to them is high (Article 34).
func TestPrivacyBreachNamesTheAuthorityAndThePeople(t *testing.T) {
	files, err := filepath.Glob("*privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		if strings.Contains(f, "tafs_") {
			continue
		}
		n++
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		i := strings.Index(s, "templ privacySecurity")
		if i < 0 {
			t.Fatalf("%s: no privacySecurity", f)
		}
		j := strings.Index(s[i:], "</section>")
		sec := s[i : i+j]
		if strings.Count(sec, `href="https://www.aki.ee/en"`) != 1 {
			t.Errorf("%s: §11 should link the Estonian Data Protection Inspectorate once", f)
		}
		for _, want := range []string{"33", "34", "72"} {
			if !strings.Contains(sec, want) {
				t.Errorf("%s: §11 lacks %q", f, want)
			}
		}
	}
	if n != 49 {
		t.Fatalf("got %d privacy files, want 49", n)
	}
}
