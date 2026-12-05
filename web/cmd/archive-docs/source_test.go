package main

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func TestCaptureSourceProvenance(t *testing.T) {
	root := t.TempDir()
	web := filepath.Join(root, "apps", "web")
	if err := os.MkdirAll(web, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		b, err := gitOutput(root, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	git("init")
	git("config", "user.name", "Archive test")
	git("config", "user.email", "archive-test@example.invalid")
	file := filepath.Join(web, "input.md")
	if err := os.WriteFile(file, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "capture input")
	commit := git("rev-parse", "HEAD")
	settings := []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: commit}, {Key: "vcs.modified", Value: "false"}}
	if err := validateSourceAt(web, commit, settings); err != nil {
		t.Fatal(err)
	}
	if err := validateSourceAt(web, strings.Repeat("0", 40), settings); err == nil {
		t.Fatal("mismatched source SHA accepted")
	}
	if err := validateSourceAt(web, commit, nil); err == nil {
		t.Fatal("unstamped binary accepted")
	}
	dirtyBuild := append([]debug.BuildSetting{}, settings...)
	dirtyBuild[2].Value = "true"
	if err := validateSourceAt(web, commit, dirtyBuild); err == nil {
		t.Fatal("dirty build accepted")
	}
	if err := os.WriteFile(file, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateSourceAt(web, commit, settings); err == nil {
		t.Fatal("changed input accepted")
	}
	git("add", ".")
	if err := validateSourceAt(web, commit, settings); err == nil {
		t.Fatal("staged input accepted")
	}
	git("commit", "-m", "new input")
	if err := validateSourceAt(web, commit, settings); err == nil {
		t.Fatal("different checkout HEAD accepted")
	}
	commit = git("rev-parse", "HEAD")
	settings[1].Value = commit
	if err := validateSourceAt(web, commit, settings); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "extra.md"), []byte("extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateSourceAt(web, commit, settings); err == nil {
		t.Fatal("untracked input accepted")
	}
	if err := os.Remove(filepath.Join(web, "extra.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "info", "exclude"), []byte("ignored.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "ignored.md"), []byte("extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateSourceAt(web, commit, settings); err == nil {
		t.Fatal("ignored input accepted")
	}
}

func TestCaptureImageMatchesCommit(t *testing.T) {
	root := t.TempDir()
	image := filepath.Join(root, "apps/web/internal/assets/static/img/test.jpg")
	if err := os.MkdirAll(filepath.Dir(image), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(image, []byte("committed image"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init"}, {"config", "user.name", "Archive test"}, {"config", "user.email", "archive-test@example.invalid"}, {"add", "."}, {"commit", "-m", "image"}} {
		if _, err := gitOutput(root, args...); err != nil {
			t.Fatal(err)
		}
	}
	head, err := gitOutput(root, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	commit := strings.TrimSpace(string(head))
	if _, err := captureImage(root, commit, "/static/img/test.jpg", image); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "test.jpg")
	if err := os.WriteFile(other, []byte("replacement image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := captureImage(root, commit, "/static/img/test.jpg", other); err == nil {
		t.Fatal("replacement image accepted")
	}
}
