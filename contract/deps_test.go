package contract

import (
	"os/exec"
	"strings"
	"testing"
)

// A connector imports this module at a pinned commit: it pulls in nothing but
// the standard library, so a pin never brings KIFF's database driver or the
// gateway's internals along.
func TestStandardLibraryOnly(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, p := range strings.Fields(string(out)) {
		if p != "github.com/kiff/cloud/contract" {
			t.Errorf("the contract depends on %s; it may use the standard library only", p)
		}
	}
}
