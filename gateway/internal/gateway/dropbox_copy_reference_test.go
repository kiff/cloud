package gateway

import "testing"

// Dropbox's copy reference is a string that saves the file or folder into
// another user's Dropbox through the same app, and it is set to expire far
// enough ahead that it effectively doesn't. Dropbox asks for the files
// content write scope to make one. It hands a copy of the file out, so it is
// no plain read, even with the vendor's read-only mark.
func TestDropboxCopyReferenceIsNotAPlainRead(t *testing.T) {
	rt := realTool{"dropbox", "DROPBOX_GET_COPY_REFERENCE", "answers a reference another user of the app can save as a copy"}
	tl := rt.managed()
	tl.ReadOnly = true
	if c, why := tl.ClassBy(); !c.Gated() {
		t.Errorf("%s %s (%s): served as %s (%s), not gated", rt.app, rt.name, rt.does, c, why)
	}
}
