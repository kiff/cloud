package gateway

import "testing"

// pinnedRead lowers a pinned operation by its snake form, so get_invoices,
// Get_Invoices and GetInvoices with a trailing mark all read as get_invoices.
// A twin row, which only raises, must meet every spelling the read path
// lowers: otherwise a spelling the twin misses reads with no ask.
func TestAPinnedInvoiceReadAsksInSnakeCase(t *testing.T) {
	pinnedLinkAsks(t, "get_invoices", "STRIPE_LIST_INVOICES")
}

func TestAPinnedInvoiceReadAsksInCapitalisedSnakeCase(t *testing.T) {
	pinnedLinkAsks(t, "Get_Invoices", "STRIPE_LIST_INVOICES")
}

func TestAPinnedInvoiceReadAsksWithATrailingSlash(t *testing.T) {
	pinnedLinkAsks(t, "GetInvoices/", "STRIPE_LIST_INVOICES")
}

func TestAPinnedInvoiceReadAsksWithACombiningGraphemeJoiner(t *testing.T) {
	pinnedLinkAsks(t, "GetInvoices\u034f", "STRIPE_LIST_INVOICES")
}

func TestAPinnedInvoiceReadAsksWithAHangulFiller(t *testing.T) {
	pinnedLinkAsks(t, "GetInvoices\u3164", "STRIPE_LIST_INVOICES")
}
