package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Whoever adds a setting to KIFF says, once, whether the test stack's KIFF has it alike; one that's gone leaves the file too.
func TestEverySettingSaysWhetherBothServersHaveIt(t *testing.T) {
	b, err := os.ReadFile("../../../deploy/settings.tsv")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := append(strings.Split(line, "\t"), "", "")
		if kinds[f[0]] != "" || f[1] != "same" && (f[1] != "each" && f[1] != "own" || f[2] == "") {
			t.Errorf("%q: once, as same, or as each or own with why", line)
		}
		kinds[f[0]] = f[1]
	}
	read := map[string]string{}
	name := regexp.MustCompile(`"((?:KIFF|CLERK|RESEND|STRIPE)_[A-Z0-9_]+)"`)
	for _, dir := range []string{".", "../../internal/stack", "../../../contract", "../../../gateway/cmd/gateway", "../../../web/cmd/web"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %d files, %v", dir, len(files), err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range name.FindAllStringSubmatch(string(src), -1) {
				read[m[1]] = f
			}
		}
	}
	for n, f := range read {
		if kinds[n] == "" {
			t.Errorf("deploy/settings.tsv doesn't say whether both servers have %s (%s)", n, f)
		}
	}
	for n := range kinds {
		if read[n] == "" {
			t.Errorf("deploy/settings.tsv has %s, which KIFF doesn't read", n)
		}
	}
}
