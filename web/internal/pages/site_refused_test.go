package pages

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/web/internal/apiclient"
)

// A page whose site turned the browser away reads as the site's refusal in a row, on its detail and on a receipt: the site may
// have got the page's address, so none says "before sending", and the connection's own text is never quoted.
func TestAPageItsSiteRefusedReadsAsTheSites(t *testing.T) {
	o := &apiclient.ToolOutcome{Status: "refused_by_tool", RefusedBy: "connection", Code: contract.CodeSiteRefused, Message: "Nothing was sent."}
	label, line := toolOutcomeLabel(o), toolOutcomeLine(o)
	if label != "refused by the site" || !strings.HasPrefix(line, "The site turned the browser away") || !strings.Contains(line, "At most, the site got the page's address") {
		t.Errorf("label %q, line %q", label, line)
	}
	if got := toolOutcomeDetail(o); got != "" {
		t.Errorf("the detail quotes %q", got)
	}
	o.Code = "halted"
	if label, line := toolOutcomeLabel(o), toolOutcomeLine(o); label != "refused by the connection before sending" || strings.Contains(line, "The site") {
		t.Errorf("a halt reads %q, %q", label, line)
	}
}
