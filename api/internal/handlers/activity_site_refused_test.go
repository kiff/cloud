package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/proposals"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// Invariant: a page whose site turned the browser away is told as the site's refusal, and whether the call still counts toward the
// day's limits is said as it stands: the site got the page's address at most
// Category: truth
// Attack: the row says that the connection refused it before sending, or that nothing was sent, where the site got the address; or a
// draw that still stands reads like one given back
// Refused: the line names the site, in the reader's language, and quotes nothing; every other code keeps the connection's line
func TestAPageItsSiteRefusedIsToldAsTheSites(t *testing.T) {
	no, yes := false, true
	for _, l := range words.All {
		w := wordsIn(string(l))
		if w.SiteRefused == w.SiteRefusedNotCounted {
			t.Errorf("%s: a call that counts and one that doesn't read alike", l)
		}
		for counted, want := range map[*bool]string{nil: w.SiteRefused, &yes: w.SiteRefused, &no: w.SiteRefusedNotCounted} {
			row := &proposals.CallRow{}
			row.Outcome = "allowed"
			row.ToolOutcome = &tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, RefusedBy: "connection", Code: contract.CodeSiteRefused, Message: "Nothing was sent.", Counted: counted}
			withCallWords(row, w)
			if row.Kind != "not_done" || row.Detail != want {
				t.Errorf("%s: %s %q, want %q", l, row.Kind, row.Detail, want)
			}
			if row.ToolOutcome.Message != "" || row.ToolOutcome.Code != contract.CodeSiteRefused {
				t.Errorf("%s: a reader gets %+v", l, row.ToolOutcome)
			}
			row.ToolOutcome.Code = "halted"
			if _, detail := callExecuted(row, w); detail == w.SiteRefused || detail == w.SiteRefusedNotCounted {
				t.Errorf("%s: a halt is told as the site's refusal", l)
			}
		}
	}
	const site = "The site turned the browser away, so it stopped there. At most, the site got the page's address, and nothing else. "
	en := words.Of(words.EN)
	if got := en.SiteRefused; got != site+"It still counts toward today's limits until KIFF can confirm it went no further." {
		t.Errorf("English, counted: %q", got)
	}
	if got := en.SiteRefusedNotCounted; got != site+"It doesn't count toward today's limits." {
		t.Errorf("English, given back: %q", got)
	}
}
