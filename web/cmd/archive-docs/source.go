package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
)

func gitOutput(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return b, nil
}

func validateSource(commit string) error {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return fmt.Errorf("capture requires VCS build information; build with -buildvcs=true")
	}
	return validateSourceAt(".", commit, info.Settings)
}

// Both the compiled renderer and the files read at capture time must come
// from the declared commit. Reject unstamped/stale binaries and dirty trees.
func validateSourceAt(dir, commit string, settings []debug.BuildSetting) error {
	vcs := map[string]string{}
	for _, s := range settings {
		vcs[s.Key] = s.Value
	}
	if vcs["vcs"] != "git" || vcs["vcs.revision"] != commit || vcs["vcs.modified"] != "false" {
		return fmt.Errorf("capture binary must be built from clean commit %s with -buildvcs=true", commit)
	}
	prefix, err := gitOutput(dir, "rev-parse", "--show-prefix")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(prefix)) != "apps/web/" {
		return fmt.Errorf("run archive-docs from apps/web in the source checkout")
	}
	head, err := gitOutput(dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(head)) != commit {
		return fmt.Errorf("checkout HEAD does not match source commit %s", commit)
	}
	status, err := gitOutput(dir, "status", "--porcelain", "--untracked-files=all", "--ignored", "--", ":/")
	if err != nil {
		return err
	}
	if len(status) != 0 {
		return fmt.Errorf("capture requires a clean checkout (including untracked and ignored files)")
	}
	return nil
}

func captureImage(dir, commit, src, filename string) ([]byte, error) {
	b, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("image %s: %w", src, err)
	}
	want, err := gitOutput(dir, "show", commit+":apps/web/internal/assets/"+strings.TrimPrefix(src, "/"))
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(b, want) {
		return nil, fmt.Errorf("image %s does not match source commit %s", src, commit)
	}
	return b, nil
}
