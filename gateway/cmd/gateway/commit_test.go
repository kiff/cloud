package main

import "testing"

// The deploy's commit wins; without one, the commit is Go's build info's, or "".
func TestBuildCommit(t *testing.T) {
	was := commit
	t.Cleanup(func() { commit = was })
	commit = "0123456789abcdef0123456789abcdef01234567"
	if got := buildCommit(); got != commit {
		t.Fatalf("with the deploy's: %q", got)
	}
	commit = ""
	_ = buildCommit() // a test binary may carry no vcs settings: no panic, whatever it reads
}
