package gateway

import "testing"

// Canva answers a design, a design's pages, a folder's items, an asset and a
// brand template each with a thumbnail whose url carries the query string
// that opens it, with no sign-in, for 15 minutes. Whoever holds the url sees
// a picture of the private design, so each of these reads hands out access
// and asks on every call, marked read-only or not. A design's edit and view
// urls open only for the person who asked, and don't make a read a hand-out.
func TestCanvaReadsThatAnswerThumbnailsAskEveryCall(t *testing.T) {
	for _, name := range []string{
		"CANVA_FETCH_DESIGN_METADATA_AND_ACCESS_INFORMATION",
		"CANVA_LIST_USER_DESIGNS",
		"CANVA_LIST_DESIGN_PAGES_WITH_PAGINATION",
		"CANVA_LIST_FOLDER_ITEMS_BY_TYPE_WITH_SORTING",
		"CANVA_RETRIEVE_ASSET_METADATA_BY_ID",
		"CANVA_RETRIEVE_CANVA_ENTERPRISE_BRAND_TEMPLATE_METADATA",
	} {
		for _, ro := range []bool{true, false} {
			tool := appTool("canva", name, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", name, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", name, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry("canva", name); !ok || tt.handsOut != HandsOutLink {
			t.Errorf("%s: hands_out %q, want %q", name, tt.handsOut, HandsOutLink)
		}
	}
}
