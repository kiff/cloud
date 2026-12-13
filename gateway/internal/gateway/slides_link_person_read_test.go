package gateway

import (
	"slices"
	"testing"
)

// Google Slides' presentations.get and presentations.pages.get answer each
// page whole, and a page's picture carries contentUrl, which Google's Slides
// reference says has "a default lifetime of 30 minutes" and is "tagged with
// the account of the requester. Anyone with the URL effectively accesses the
// picture as the original requester." planque takes those links out before the
// answer reaches the taf. The two gets' names don't start with a read verb, so
// the rules hold them as unknown, and a reviewed row only raises: they stay
// irreversible, known, answered by a Card's count, and no person may say they
// only read.
func TestAGoogleSuperPresentationGetGetsNoPersonRead(t *testing.T) {
	for _, name := range []string{"GOOGLESUPER_PRESENTATIONS_GET", "GOOGLESUPER_PRESENTATIONS_PAGES_GET"} {
		tool := realTool{"googlesuper", name, ""}.managed()
		tool.ReadOnly = true
		c, by := tool.ClassBy()
		if tool.PersonMaySayRead(c, by) {
			t.Errorf("%s (%s by %q): the person may say it only reads, but it's held as unknown by its name", name, c, by)
		}
	}
}

// The eight Google Docs and Slides structured reads are classed by their
// reviewed rows, not by a table's checksum alone: the six whose names read
// as reads are read from their row, and the two Slides gets are irreversible,
// held, known and handing out nothing, since planque takes their picture
// links out.
func TestTheDocsAndSlidesStructuredReadsAreClassedByTheirRows(t *testing.T) {
	reads := []struct{ app, name string }{
		{"googledocs", "GOOGLEDOCS_GET_DOCUMENT_BY_ID"},
		{"googledrive", "GOOGLEDRIVE_GET_DOCUMENT"},
		{"googledrive", "GOOGLEDRIVE_GET_PRESENTATION"},
		{"googlesuper", "GOOGLESUPER_GET_DOCUMENT"},
		{"googlesuper", "GOOGLESUPER_GET_DOCUMENT_BY_ID"},
		{"googlesuper", "GOOGLESUPER_GET_PRESENTATION"},
	}
	for _, r := range reads {
		if tc, ok := tableClass(r.app, r.name); !ok || tc != ClassRead {
			t.Errorf("%s %s: its reviewed row says %q (found %v), want read", r.app, r.name, tc, ok)
		}
		tool := Tool{Name: r.name, VendorTool: r.name, App: r.app, ReadOnly: true, Universal: true}
		if c, _ := tool.ClassBy(); c != ClassRead {
			t.Errorf("%s %s: %s, want read", r.app, r.name, c)
		}
	}
	for _, name := range []string{"GOOGLESUPER_PRESENTATIONS_GET", "GOOGLESUPER_PRESENTATIONS_PAGES_GET"} {
		if !slices.Contains(reviewedHeldReads, "googlesuper "+name) {
			t.Errorf("%s: not among the reviewed held reads", name)
		}
		tool := Tool{Name: name, VendorTool: name, App: "googlesuper", ReadOnly: true, Universal: true}
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from its reviewed row", name, c, by)
		}
		if !tool.ClassRecord().Known || tool.handsOut() {
			t.Errorf("%s: known %v, hands out %v; want known, handing out nothing", name, tool.ClassRecord().Known, tool.handsOut())
		}
	}
}
