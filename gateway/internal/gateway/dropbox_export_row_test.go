package gateway

import "testing"

// Dropbox's export row holds the tool in every mode: a hands_out_when rule
// would hold every Dropbox tool that sends a mode, and an upload's mode can
// be an object KIFF reads as naming the link. So an export in another mode
// asks every call too (the safe side), and an upload with a mode doesn't.
func TestADropboxExportInAnyModeAsksEveryCall(t *testing.T) {
	for _, args := range []map[string]any{
		{"path": "/a.paper"},
		{"path": "/a.paper", "mode": "return_text"},
		{"path": "/a.paper", "mode": map[string]any{".tag": "store_and_link"}},
	} {
		tool := realTool{"dropbox", "DROPBOX_EXPORT_FILE", "exports a file"}.managed()
		p, err := tool.params(args)
		if err != nil {
			t.Fatal(err)
		}
		if p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("DROPBOX_EXPORT_FILE %v: ask %v, want each call", args, p[OwnerAskParam])
		}
	}
}

func TestADropboxUploadWithAModeDoesntAskEveryCall(t *testing.T) {
	for _, args := range []map[string]any{
		{"path": "/a.txt", "content": "x", "mode": "add"},
		{"path": "/a.txt", "content": "x", "mode": map[string]any{".tag": "update", "update": "r1"}},
	} {
		tool := realTool{"dropbox", "DROPBOX_UPLOAD_FILE", "uploads a file"}.managed()
		p, err := tool.params(args)
		if err != nil {
			t.Fatal(err)
		}
		if p[OwnerAskParam] == OwnerAskEachCall {
			t.Errorf("DROPBOX_UPLOAD_FILE %v: asks every call; the export's row must not reach another Dropbox tool", args)
		}
	}
}
