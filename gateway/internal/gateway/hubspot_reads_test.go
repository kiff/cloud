package gateway

import "testing"

// hubspotHeldReads answer no token, no file and no link that opens without
// HubSpot's sign-in: a pipeline's audit log, company records, workflow
// definitions (whose auth settings name a secret, never its value), id
// mappings, and a timeline event rendered from its template. Their names have
// no verb a rule knows, so without a row each is held as unknown and asked on
// every call; held by review, a Card's count answers it.
var hubspotHeldReads = []string{
	"HUBSPOT_AUDIT_PIPELINE_CHANGES", "HUBSPOT_BATCH_READ_COMPANIES_BY_PROPERTIES", "HUBSPOT_BATCH_READ_WORKFLOWS",
	"HUBSPOT_BATCH_READ_WORKFLOW_ID_MAPPINGS", "HUBSPOT_MAP_LEGACY_LIST_ID",
	"HUBSPOT_RENDER_EVENT_DETAIL_TEMPLATE", "HUBSPOT_RENDER_EVENT_HEADER_OR_DETAIL_AS_HTML",
}

func hubspotTool(name string, readOnly bool) Tool {
	return Tool{Name: name, VendorTool: name, App: "hubspot", ReadOnly: readOnly, Universal: true}
}

func TestEachHeldHubSpotReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	if len(hubspotHeldReads) != 7 {
		t.Fatalf("%d held reads, want 7", len(hubspotHeldReads))
	}
	for _, n := range hubspotHeldReads {
		tool := hubspotTool(n, true)
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", n, got)
		}
		if c, _ := hubspotTool(n, false).ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", n, c)
		}
	}
}
