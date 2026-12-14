package gateway

import "testing"

// Dropbox's sharing/create_shared_link_with_settings makes a link to a file or
// folder, public unless the settings or the team's policy say otherwise, and
// answers it: whoever holds the link opens the file with no sign-in. Its
// deprecated twin DROPBOX_CREATE_SHARED_LINK_SIMPLE (sharing/create_shared_link)
// does the same and is asked on each call (hands_out: link). The current
// endpoint is held at the irreversible floor by its access name but asks
// nothing per call, so a Card that opens irreversible for Dropbox lets every
// new public link go out with no ask. It asks as its twin does, at either
// ReadOnly value.
func TestADropboxSharedLinkAsksAsItsSimpleTwinDoes(t *testing.T) {
	twin := realTool{"dropbox", "DROPBOX_CREATE_SHARED_LINK_SIMPLE", "creates a shared link"}.managed()
	for _, readOnly := range []bool{false, true} {
		tool := realTool{"dropbox", "DROPBOX_CREATE_SHARED_LINK", "creates a shared link"}.managed()
		tool.ReadOnly = readOnly
		if got, want := tool.ownerAsk(), twin.ownerAsk(); got != want || want != "each_call" {
			t.Errorf("DROPBOX_CREATE_SHARED_LINK (readOnly %v): ask %q, its twin's %q (want each_call)", readOnly, got, want)
		}
	}
}
