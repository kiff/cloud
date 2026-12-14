package gateway

import "testing"

// A pinned operation is the owner's or planque's text ("Always send"), and a
// vendor may read it case-blind or trimmed. Whatever case, edge spaces or
// invisible characters it carries, a pinned read of a link-handing operation
// asks on each call as its twin does: the twin's row never rests on one exact
// spelling.
func pinnedLinkAsksSpelled(t *testing.T, spelled string) {
	t.Helper()
	pinnedLinkAsks(t, spelled, "STRIPE_LIST_INVOICES")
}

func TestAPinnedInvoiceReadAsksInLowerCamelCase(t *testing.T) {
	pinnedLinkAsksSpelled(t, "getInvoices")
}

func TestAPinnedInvoiceReadAsksInCapitals(t *testing.T) {
	pinnedLinkAsksSpelled(t, "GETINVOICES")
}

func TestAPinnedInvoiceReadAsksWithALeadingSpace(t *testing.T) {
	pinnedLinkAsksSpelled(t, " GetInvoices")
}

func TestAPinnedInvoiceReadAsksWithATrailingSpace(t *testing.T) {
	pinnedLinkAsksSpelled(t, "GetInvoices ")
}

func TestAPinnedInvoiceReadAsksWithAZeroWidthSpace(t *testing.T) {
	pinnedLinkAsksSpelled(t, "GetInvoices​")
}
