package pages

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The account pages, the dashboard's delete card and the English /privacy and
// /security say the grace window in days the store keeps a deleted account:
// tenant.GracePeriodDays in the api, a module this one can't import. A
// change to the store's days without the words fails here. Plant:
// GracePeriodDays set to 14 fails every sentence.
func TestThePagesSayTheStoresGraceWindow(t *testing.T) {
	src, err := os.ReadFile("../../../api/internal/tenant/tenant.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^const GracePeriodDays = (\d+)$`).FindSubmatch(src)
	if m == nil {
		t.Fatal("tenant.go no longer says const GracePeriodDays = N")
	}
	days := string(m[1])
	for file, sentences := range map[string][]string{
		"account_deleted.templ":    {"We keep its data for {n} days"},
		"account_restore.templ":    {"An account is kept for {n} days after its deletion"},
		"dashboard_settings.templ": {"We keep its data for {n} days", "within the {n} days"},
		"privacy.templ":            {"grace window of {n} days", "within the {n} days", "After the {n} days"},
		"security.templ":           {"grace window of {n} days", "within the {n} days", "After the {n} days"},
	} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		page := strings.Join(strings.Fields(string(raw)), " ")
		for _, s := range sentences {
			if want := strings.ReplaceAll(s, "{n}", days); !strings.Contains(page, want) {
				t.Errorf("%s doesn't say %q, the store's %s days", file, want, days)
			}
		}
	}
}
