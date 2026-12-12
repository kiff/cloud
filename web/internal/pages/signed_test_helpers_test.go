package pages

import "github.com/kiff/cloud/web/internal/content/desktop"

// setWindowsSigned says Windows' installer is signed or not, both ways the
// pages read it: the deploy's switch (no release held) and the release's own
// release.json (a release held).
func setWindowsSigned(signed bool) {
	WindowsSigned = signed
	desktop.MarkSignedForTest("windows", signed, "Kiff Agents OÜ")
}
