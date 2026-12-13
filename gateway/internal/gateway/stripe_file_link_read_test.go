package gateway

import "testing"

// A Stripe file link's url is "the publicly accessible URL to download the
// file" (Stripe's file link reference): anyone holding it reads the file,
// with no sign-in. The stripe table already holds a file link's create and
// update as hands_out link for that reason. Retrieving or listing file links
// answers the same url, so a Card's count must not answer those reads
// either: each asks on every call.
func TestAStripeFileLinkReadAsksEveryCall(t *testing.T) {
	// A file answers its links by default ("A list of file links that point at
	// this file"), so the file reads hand out the same urls whenever it has one.
	for _, name := range []string{"STRIPE_GET_FILE_LINKS_LINK", "STRIPE_LIST_FILE_LINKS", "STRIPE_GET_FILES_FILE", "STRIPE_LIST_FILES"} {
		tool := realTool{"stripe", name, "answers a file's public download link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall || p[ClassParam] != string(ClassIrreversible) {
			t.Errorf("%s: a Card's count answers it (%s=%v, ask %v)", name, ClassParam, p[ClassParam], p[OwnerAskParam])
		}
	}
}

// A file created with file_link_data can come with a public file link, so
// that create asks every call too; one without it stays as its row says,
// counted by a Card that opens it.
func TestAStripeFileCreatedWithALinkAsksEveryCall(t *testing.T) {
	tool := realTool{"stripe", "STRIPE_CREATE_FILE", "uploads a file"}.managed()
	for _, args := range []map[string]any{
		{"purpose": "dispute_evidence", "file_link_data": map[string]any{"create": true}},
		{"purpose": "dispute_evidence", "file_link_data": map[string]any{"create": true, "expires_at": float64(1999999999)}},
		{"purpose": "dispute_evidence", "file_link_data": "create"},
	} {
		p, err := tool.params(args)
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%v: a Card's count answers it (ask %v)", args, p[OwnerAskParam])
		}
	}
	p, err := tool.params(map[string]any{"purpose": "dispute_evidence"})
	if err != nil {
		t.Fatal(err)
	}
	if p[OwnerAskParam] != nil || p[ClassParam] != string(ClassIrreversible) {
		t.Errorf("a file with no link: ask %v, class %v", p[OwnerAskParam], p[ClassParam])
	}
}
