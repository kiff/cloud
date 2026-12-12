package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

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
		tool("dropbox", "DROPBOX_GET_COPY_REFERENCE"),
		tool("hubspot", "HUBSPOT_GET_FILE_SIGNED_URL"),
		tool("agent_mail", "AGENT_MAIL_GET_DOMAIN_SETUP_LINK"),
		tool("dropbox", "DROPBOX_LIST_SHARED_LINKS"),
		tool("shopify", "SHOPIFY_GET_STOREFRONT_ACCESS_TOKENS"),
		tool("whatsapp", "WHATSAPP_GET_SOLUTION_ACCESS_TOKEN"),
		tool("acme", "ACME_GET_PRESIGNED_UPLOAD"),
		tool("acme", "ACME_GET_ACCESS_TOKEN_FROM_REFRESH_TOKEN"),
		tool("acme", "ACME_GET_SIGNED_URL_FOR_UPLOAD"),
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
		tool("acme", "ACME_LIST_ITEMS_FOR_PROJECT"),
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

// responsesSHA256 pins testdata/access-responses.json: planque keeps the
// same file under the same hash, and classes each response by it.
const responsesSHA256 = "589c35d598782d1d50952726231083c9eea4a1422b6f7d938687f6727f2ebd58"

// What a call returns is read where the response schema is, in planque, by the
// shared contract's shapes: a response that hands out access is listed
// without the read-only mark, and one that doesn't keeps it. On the managed
// route, the first is a write no review proves, so it asks; the second is a
// read. The tool's name says nothing here (ACME_GET_RECORD), so only the mark
// planque sends decides: the name rule plays no part.
func TestAResponseThatHandsOutAccessAsksOnTheManagedRoute(t *testing.T) {
	b, err := os.ReadFile("testdata/access-responses.json")
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != responsesSHA256 {
		t.Fatal("access-responses.json isn't the pinned contract: change it in both repositories, and both hashes")
	}
	var f struct {
		Cases []struct {
			Case   string `json:"case"`
			Tool   string `json:"tool"`
			Access bool   `json:"access"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(b, &f); err != nil || len(f.Cases) == 0 {
		t.Fatalf("contract: %v", err)
	}
	// The tools planque holds by their reviewed guide rows, whatever their
	// response says.
	reviewed := map[string]bool{"DROPBOX_GET_TEMPORARY_LINK": true, "QUICKBOOKS_GET_ATTACHABLE": true}
	for _, c := range f.Cases {
		tl := realTool{"acme", "ACME_GET_RECORD", ""}.managed()
		tl.ReadOnly = !c.Access && !reviewed[c.Tool]
		cl, by := tl.ClassBy()
		if tl.ReadOnly && cl != ClassRead {
			t.Errorf("%s: %s by %q, want read", c.Case, cl, by)
		}
		if !tl.ReadOnly && (!cl.Gated() || classRank[cl] < classRank[ClassIrreversible]) {
			t.Errorf("%s: %s by %q, want irreversible at least", c.Case, cl, by)
		}
	}
	// The real tools, as planque lists them (no read-only mark), under their
	// own names and under a plain one: gated either way.
	for _, name := range []string{"HUBSPOT_GET_FILE_SIGNED_URL", "DROPBOX_GET_TEMPORARY_LINK", "QUICKBOOKS_GET_ATTACHABLE", "ACME_GET_RECORD"} {
		tl := realTool{"acme", name, ""}.managed()
		if c, by := tl.ClassBy(); !c.Gated() || classRank[c] < classRank[ClassIrreversible] {
			t.Errorf("%s with no read-only mark: %s by %q", name, c, by)
		}
	}
}
