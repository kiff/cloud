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

// A spelling with a letter outside ASCII is no read the gateway knows, so the
// read path never lowers it: a vendor that folds Unicode case (dotless i, long
// s) or compatibility forms (fullwidth letters) may run it as GetInvoices, and
// a look-alike (Cyrillic e) may be another operation altogether.
func TestAPinnedInvoiceReadAsksWithADotlessI(t *testing.T) {
	pinnedLinkAsks(t, "GetInvo\u0131ces", "STRIPE_LIST_INVOICES")
}

func TestAPinnedInvoiceReadAsksWithALongS(t *testing.T) {
	pinnedLinkAsks(t, "GetInvoice\u017f", "STRIPE_LIST_INVOICES")
}

func TestAPinnedInvoiceReadAsksWithAFullwidthLetter(t *testing.T) {
	pinnedLinkAsks(t, "Get\uff29nvoices", "STRIPE_LIST_INVOICES")
}

func TestAPinnedInvoiceReadAsksWithACyrillicLetter(t *testing.T) {
	pinnedLinkAsks(t, "GetInvoic\u0435s", "STRIPE_LIST_INVOICES")
}
