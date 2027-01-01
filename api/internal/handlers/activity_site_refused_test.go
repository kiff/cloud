package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/proposals"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// Invariant: a page whose site turned the browser away is told as the site's refusal, whatever the Card counts of it: the site got
// the page's address at most
// Category: truth
// Attack: the row says that the connection refused it before sending, or that nothing was sent, where the site got the address
// Refused: the line names the site, in the reader's language, and quotes nothing; every other code keeps the connection's line
func TestAPageItsSiteRefusedIsToldAsTheSites(t *testing.T) {
	no := false
	for _, l := range words.All {
		w := wordsIn(string(l))
		for _, counted := range []*bool{nil, &no} {
			row := &proposals.CallRow{}
			row.Outcome = "allowed"
			row.ToolOutcome = &tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, RefusedBy: "connection", Code: contract.CodeSiteRefused, Message: "Nothing was sent.", Counted: counted}
			withCallWords(row, w)
			if row.Kind != "not_done" || row.Detail != w.SiteRefused {
				t.Errorf("%s: %s %q", l, row.Kind, row.Detail)
			}
			if row.ToolOutcome.Message != "" || row.ToolOutcome.Code != contract.CodeSiteRefused {
				t.Errorf("%s: a reader gets %+v", l, row.ToolOutcome)
			}
			row.ToolOutcome.Code = "halted"
			if _, detail := callExecuted(row, w); detail == w.SiteRefused {
				t.Errorf("%s: a halt is told as the site's refusal", l)
			}
		}
	}
	if got := words.Of(words.EN).SiteRefused; got != "The site turned the browser away, so it stopped there. At most, the site got the page's address, and nothing else." {
		t.Errorf("English: %q", got)
	}
}
