package gateway

import "testing"

// linkAnsweringReadIsReviewed fails for a tool, marked read-only, that KIFF
// classes as a plain read with no reviewed row, when its answer carries a link
// that opens a file with no sign-in. Such a read is either held by a
// hands_out row, or a reviewed read row records that the link is taken out
// before the answer reaches the taf (as Google Docs' and Slides' are).
func linkAnsweringReadIsReviewed(t *testing.T, app string, names ...string) {
	t.Helper()
	for _, name := range names {
		tool := realTool{app, name, ""}.managed()
		tool.ReadOnly = true
		if c, _ := tool.ClassBy(); c == ClassRead && !TableNames(app, name) {
			t.Errorf("%s: a plain read by its name, but its answer carries a link that opens a file with no sign-in, and no reviewed row says it's held or taken out", name)
		}
	}
}

// Notion answers every Notion-hosted file (an image, file or PDF block, a
// page's or database's cover and icon, a files property) as a file object
// whose url, in Notion's reference, is "a temporary public url valid for 1
// hour": anyone holding it opens the file with no sign-in.
func TestANotionReadAnsweringHostedFilesIsReviewed(t *testing.T) {
	linkAnsweringReadIsReviewed(t, "notion",
		"NOTION_FETCH_BLOCK_CONTENTS", "NOTION_FETCH_ALL_BLOCK_CONTENTS", "NOTION_FETCH_BLOCK_METADATA",
		"NOTION_RETRIEVE_PAGE", "NOTION_FETCH_DATABASE", "NOTION_QUERY_DATABASE",
		"NOTION_QUERY_DATABASE_WITH_FILTER", "NOTION_QUERY_DATA_SOURCE", "NOTION_GET_PAGE_PROPERTY_ACTION",
		"NOTION_GET_VIEW_QUERY_RESULTS", "NOTION_SEARCH_NOTION_PAGE")
}

// Airtable answers each attachment cell with its file's url and its
// thumbnails' urls, which "expire 2 hours after being returned from the API"
// and open the file with no sign-in while they last.
func TestAnAirtableRecordReadAnsweringAttachmentsIsReviewed(t *testing.T) {
	linkAnsweringReadIsReviewed(t, "airtable", "AIRTABLE_GET_RECORD", "AIRTABLE_LIST_RECORDS")
}

// Canva answers a design, its pages, a folder's items, an asset and a brand
// template each with a thumbnail url that "expires after 15 minutes" and
// carries the query string that opens it with no sign-in. planque takes every
// signed Canva link out of the answer, but only while KIFF doesn't mark the
// read as handing it out: a hands_out row would turn the strip off and pass
// the link to the taf. So each is a reviewed read row, never a hands_out one,
// and the export job's result, whose job is the link, stays a link.
func TestACanvaReadAnsweringThumbnailsIsAReviewedReadThatHandsOutNothing(t *testing.T) {
	names := []string{
		"CANVA_FETCH_DESIGN_METADATA_AND_ACCESS_INFORMATION", "CANVA_LIST_USER_DESIGNS",
		"CANVA_LIST_DESIGN_PAGES_WITH_PAGINATION", "CANVA_LIST_FOLDER_ITEMS_BY_TYPE_WITH_SORTING",
		"CANVA_RETRIEVE_ASSET_METADATA_BY_ID", "CANVA_RETRIEVE_CANVA_ENTERPRISE_BRAND_TEMPLATE_METADATA",
	}
	linkAnsweringReadIsReviewed(t, "canva", names...)
	for _, name := range names {
		tt, ok := tableEntry("canva", name)
		if !ok || tt.handsOut != "" {
			t.Errorf("%s: row %v, hands_out %q; want a read row with none, so planque keeps taking the link out", name, ok, tt.handsOut)
		}
		for _, ro := range []bool{true, false} {
			if got := appTool("canva", name, ro).HandsOutCalls(); got == HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on every call, want none", name, ro)
			}
		}
	}
	if tt, ok := tableEntry("canva", "CANVA_GET_DESIGN_EXPORT_JOB_RESULT"); !ok || tt.handsOut != HandsOutLink {
		t.Errorf("CANVA_GET_DESIGN_EXPORT_JOB_RESULT: hands_out %q, want %q", tt.handsOut, HandsOutLink)
	}
}

// Zoho's single-document reads take accept ("json/ pdf/ html") and print
// ("Print the exported pdf"). With accept pdf or print, the answer is the
// document as a PDF file, which the connection service hands out as a
// presigned link with no sign-in, as the bulk prints do: such a call asks its
// owner every time.
func TestAZohoDocumentReadAsAPDFAsksEveryCall(t *testing.T) {
	for _, c := range [][2]string{
		{"zoho-books", "ZOHO_BOOKS_GET_INVOICE"}, {"zoho-books", "ZOHO_BOOKS_GET_SALES_ORDER"}, {"zoho-books", "ZOHO_BOOKS_GET_CREDIT_NOTE"},
		{"zoho-invoice", "ZOHO_INVOICE_GET_INVOICE"}, {"zoho-invoice", "ZOHO_INVOICE_GET_CREDIT_NOTE"},
	} {
		for _, args := range []map[string]any{{"accept": "pdf"}, {"print": true}} {
			tool := realTool{c[0], c[1], ""}.managed()
			tool.ReadOnly = true
			p, err := tool.params(args)
			if err != nil {
				t.Fatal(err)
			}
			if !asksEveryCall(p) {
				t.Errorf("%s with %v: answers a PDF as a presigned link, but doesn't ask every call", c[1], args)
			}
		}
	}
}

// Notion's page-as-markdown read writes each Notion-hosted file into the text
// as its one-hour link. planque takes out file objects, not links inside text,
// so this read hands the link out and asks its owner every call.
func TestANotionPageReadAsMarkdownAsksEveryCall(t *testing.T) {
	tool := realTool{"notion", "NOTION_GET_PAGE_MARKDOWN", ""}.managed()
	tool.ReadOnly = true
	p, err := tool.params(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if !asksEveryCall(p) || p[ClassByParam] == ClassByUnknown {
		t.Errorf("NOTION_GET_PAGE_MARKDOWN: writes one-hour file links into its text, but isn't held by a reviewed hands_out row (%s=%v %s=%v)", OwnerAskParam, p[OwnerAskParam], ClassByParam, p[ClassByParam])
	}
}
