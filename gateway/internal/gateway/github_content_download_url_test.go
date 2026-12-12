package gateway

import "testing"

// GitHub's contents read answers download_url beside a file's details. For a
// private repository that URL carries its own token and answers the file to
// anyone holding it, with no sign-in (checked on a private repository: two
// GETs with no credential both answered 200); GitHub's reference says only
// that "download URLs expire and are meant to be used just once". The README
// reads answer the same contents object, and so does a file's create or update. A read that answers it hands out a
// link, which a Card's count must not answer: such a call asks on every call.
func TestAGitHubContentsReadThatAnswersItsDownloadURLAsksEveryCall(t *testing.T) {
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"GITHUB_GET_REPOSITORY_CONTENT", map[string]any{"owner": "o", "repo": "r", "path": "README.md"}},
		{"GITHUB_GET_REPOSITORY_CONTENT", map[string]any{"owner": "o", "repo": "r", "path": "docs", "ref": "main"}},
		{"GITHUB_GET_A_REPOSITORY_README", map[string]any{"owner": "o", "repo": "r"}},
		{"GITHUB_GET_A_REPOSITORY_README_FOR_A_DIRECTORY", map[string]any{"owner": "o", "repo": "r", "dir": "docs"}},
		// A write answers the same object (content.download_url) for the file it wrote.
		{"GITHUB_CREATE_OR_UPDATE_FILE_CONTENTS", map[string]any{"owner": "o", "repo": "r", "path": "a.md", "message": "m", "content": "aGk="}},
	} {
		tool := realTool{"github", c.name, "answers a no-sign-in download link for a private file"}.managed()
		tool.ReadOnly = c.name != "GITHUB_CREATE_OR_UPDATE_FILE_CONTENTS"
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall || p[ClassParam] != string(ClassIrreversible) {
			t.Errorf("%s: a Card's count answers it (%s=%v, ask %v)", c.name, ClassParam, p[ClassParam], p[OwnerAskParam])
		}
	}
}

// GitHub's reads that answer a file's bytes or a tree, with no link, keep
// their class and their count.
func TestAGitHubReadWithNoLinkKeepsItsCount(t *testing.T) {
	for _, name := range []string{"GITHUB_GET_A_BLOB", "GITHUB_GET_A_TREE"} {
		tool := realTool{"github", name, "answers content or a tree, no link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{"owner": "o", "repo": "r"})
		if err != nil {
			t.Fatal(err)
		}
		if asksEveryCall(p) || p[OwnerAskParam] != nil || p[ClassParam] != string(ClassRead) {
			t.Errorf("%s: class %v, ask %v: want a read a Card counts", name, p[ClassParam], p[OwnerAskParam])
		}
	}
}
