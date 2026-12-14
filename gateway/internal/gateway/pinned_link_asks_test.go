package gateway

import (
	"encoding/json"
	"testing"
)

// pinnedLinkAsks: stripe_api_read pinned to op answers what its named twin
// answers, and KIFF's reviewed table marks that twin hands_out: link (a
// hosted invoice or checkout page, a public file link, a receipt): the
// pinned read asks on each call as the twin does, and is never below the
// twin's class.
func pinnedLinkAsks(t *testing.T, op, twin string) {
	t.Helper()
	pin := Tool{Name: "r_x1", App: "stripe", UpstreamTool: "stripe_api_read", ReadOnly: true, Universal: true,
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"` + op + `","livemode":false}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":false}`)}
	named := Tool{Name: twin, App: "stripe", ReadOnly: true, Universal: true}
	if named.ownerAsk() != OwnerAskEachCall {
		t.Fatalf("%s no longer asks each call: the case needs its twin", twin)
	}
	pc, _ := pin.ClassBy()
	tc, _ := named.ClassBy()
	if got := pin.ownerAsk(); got != OwnerAskEachCall {
		t.Errorf("stripe_api_read pinned to %s asks %q, its twin %s asks each call", op, got, twin)
	}
	if classRank[pc] < classRank[tc] {
		t.Errorf("stripe_api_read pinned to %s is %s, below its twin %s (%s)", op, pc, twin, tc)
	}
}

func TestPinnedStripeReadOfGetInvoicesAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetInvoices", "STRIPE_LIST_INVOICES")
}

func TestPinnedStripeReadOfGetInvoicesInvoiceAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetInvoicesInvoice", "STRIPE_GET_INVOICES_INVOICE")
}

func TestPinnedStripeReadOfGetInvoicesSearchAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetInvoicesSearch", "STRIPE_SEARCH_INVOICES")
}

func TestPinnedStripeReadOfGetCheckoutSessionsAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetCheckoutSessions", "STRIPE_LIST_CHECKOUT_SESSIONS")
}

func TestPinnedStripeReadOfGetCheckoutSessionsSessionAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetCheckoutSessionsSession", "STRIPE_RETRIEVE_CHECKOUT_SESSION")
}

func TestPinnedStripeReadOfGetFileLinksAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetFileLinks", "STRIPE_LIST_FILE_LINKS")
}

func TestPinnedStripeReadOfGetFileLinksLinkAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetFileLinksLink", "STRIPE_GET_FILE_LINKS_LINK")
}

func TestPinnedStripeReadOfGetFilesAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetFiles", "STRIPE_LIST_FILES")
}

func TestPinnedStripeReadOfGetFilesFileAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetFilesFile", "STRIPE_GET_FILES_FILE")
}

func TestPinnedStripeReadOfGetCreditNotesAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetCreditNotes", "STRIPE_LIST_CREDIT_NOTES")
}

func TestPinnedStripeReadOfGetCreditNotesIdAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetCreditNotesId", "STRIPE_GET_CREDIT_NOTES_ID")
}

func TestPinnedStripeReadOfGetChargesAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetCharges", "STRIPE_LIST_CHARGES")
}

func TestPinnedStripeReadOfGetChargesChargeAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetChargesCharge", "STRIPE_RETRIEVE_CHARGE")
}

func TestPinnedStripeReadOfGetChargesSearchAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetChargesSearch", "STRIPE_SEARCH_CHARGES")
}

func TestPinnedStripeReadOfGetQuotesQuotePdfAsksAsItsTwinDoes(t *testing.T) {
	pinnedLinkAsks(t, "GetQuotesQuotePdf", "STRIPE_DOWNLOAD_QUOTE_PDF")
}
