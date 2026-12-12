package gateway

import "testing"

// A read whose name ends in a link that lets its holder in, or a credential,
// is never a read on the managed route, whatever the read-only mark: it's
// irreversible (finalise, send or share) and asks. A read that goes by a link
// someone gave it, and makes none, stays a read. Planted: without
// handsOutAccess in nameClass, the first set reads.
func TestANameThatHandsOutAccessIsNeverARead(t *testing.T) {
	tool := func(app, name string) Tool {
		return realTool{app, name, ""}.managed()
	}
	for _, tl := range []Tool{
		tool("dropbox", "DROPBOX_GET_TEMPORARY_LINK"),
		tool("hubspot", "HUBSPOT_GET_FILE_SIGNED_URL"),
		tool("agent_mail", "AGENT_MAIL_GET_DOMAIN_SETUP_LINK"),
		tool("dropbox", "DROPBOX_LIST_SHARED_LINKS"),
		tool("shopify", "SHOPIFY_GET_STOREFRONT_ACCESS_TOKENS"),
		tool("whatsapp", "WHATSAPP_GET_SOLUTION_ACCESS_TOKEN"),
		tool("acme", "ACME_GET_PRESIGNED_UPLOAD"),
	} {
		tl.ReadOnly = true
		if c, by := tl.ClassBy(); !c.Gated() || classRank[c] < classRank[ClassIrreversible] {
			t.Errorf("%s: %s by %q, want irreversible at least", tl.Name, c, by)
		}
	}
	// A read through a link it's given makes none (the catalog's own, such as
	// DROPBOX_GET_SHARED_LINK_FILE, are irreversible already by "_share").
	for _, tl := range []Tool{
		tool("acme", "ACME_GET_FILE_BY_TEMPORARY_LINK"),
		tool("acme", "ACME_GET_ITEM_FROM_SIGNED_URL"),
		tool("gmail", "GMAIL_LIST_LABELS"),
	} {
		tl.ReadOnly = true
		if c, by := tl.ClassBy(); c != ClassRead {
			t.Errorf("%s: %s by %q, want read", tl.Name, c, by)
		}
	}
}

// Where a reviewed catalog profile proves a tool writes, a write the rules
// know is a plain write; one whose name hands out access is irreversible: the
// name raises it there, as it does out of read.
func TestANameThatHandsOutAccessIsIrreversibleWhereReviewProvesAWrite(t *testing.T) {
	for _, name := range []string{"get_temporary_link", "get_file_signed_url", "fetch_provider_access_token"} {
		tl := Tool{Name: name, Universal: true, Mode: ModeRelay, ReviewedEffect: true}
		if c, by := tl.ClassBy(); classRank[c] < classRank[ClassIrreversible] {
			t.Errorf("%s: %s by %q, want irreversible at least", name, c, by)
		}
	}
	// The same profile's plain write stays one.
	if c, _ := (Tool{Name: "pipedrive_add_note", Universal: true, Mode: ModeRelay, ReviewedEffect: true}).ClassBy(); c != ClassWrite {
		t.Errorf("pipedrive_add_note: %s, want write", c)
	}
}
