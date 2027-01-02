package tooloutcome

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// The evidence of a page its site refused never says that nothing was sent, since the site may have got the page's address.
func TestASitesRefusalIsKeptAsTheSites(t *testing.T) {
	if got := refusedReason(contract.CodeSiteRefused); !strings.Contains(got, "the site turned the browser away") || strings.Contains(got, "sending") {
		t.Errorf("a site's refusal: %q", got)
	}
	if got := refusedReason("halted"); got != "the connection refused it before sending anything (halted)" {
		t.Errorf("the connection's: %q", got)
	}
}
