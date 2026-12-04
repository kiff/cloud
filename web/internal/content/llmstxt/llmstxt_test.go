package llmstxt

import (
	"strings"
	"testing"
)

// Where Solo, Solo Plus, Solo Max and packs are sold, as the credits page says: kiff.dev and the app's stores, with
// Solo Plus and Solo Max on the App Store (on the Mac from tafs 1.1, which is still in review). The file once said the App Store would come later and packs
// weren't on the web.
func TestWhereThePlansAreSold(t *testing.T) {
	t.Parallel()
	body := Content()
	for _, want := range []string{"Solo Plus", "Solo Max", "Solo Plus and Solo Max on the Mac from tafs 1.1", "on kiff.dev or in the app"} {
		if !strings.Contains(body, want) {
			t.Errorf("llms.txt missing %q", want)
		}
	}
	for _, stale := range []string{"Google Play today", "not on the web", "once tafs for iPhone", "from tafs 1.1 for iPhone and iPad"} {
		if strings.Contains(body, stale) {
			t.Errorf("llms.txt still says %q", stale)
		}
	}
}
