package auth

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A request counts as signed only when the route policy has verified its
// signature: outside tests, the policy is the one caller of WithSignedWith.
// A handler that set it would stand for a fingerprint no one gave.
func TestOnlyTheRoutePolicySaysARequestIsSigned(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{
		filepath.Join(root, "internal", "auth", "context.go"): true, // where it's defined
		filepath.Join(root, "internal", "auth", "policy.go"):  true, // RoutePolicy.Wrap
	}
	calls := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "WithSignedWith(") {
			if !allowed[path] {
				t.Errorf("%s sets a request's signature; only the route policy does, once it has verified one", path)
			}
			calls++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != len(allowed) {
		t.Errorf("WithSignedWith found in %d files, want the policy and its definition (%d): the walk missed them", calls, len(allowed))
	}
}
