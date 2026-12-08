package e2e

import "testing"

// Each binary a test starts gets its own port: freeAddr never gives one
// address twice, however many it hands out. Without that, the system can
// offer a just-closed port again, and the gateway's calls reach the API.
func TestFreeAddrNeverRepeats(t *testing.T) {
	seen := map[string]bool{}
	for range 2000 {
		a := freeAddr(t)
		if seen[a] {
			t.Fatalf("freeAddr gave %s twice", a)
		}
		seen[a] = true
	}
}
