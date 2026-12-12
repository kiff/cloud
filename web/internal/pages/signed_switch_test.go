package pages

import (
	"strings"
	"testing"
)

// The page never says Windows is signed on its own: once a Windows release is
// held, only its release.json can say signed. A release held with no
// release.json reads not yet signed everywhere, under Get it, on the card and
// in the note, even with the deploy's switch (KIFF_WINDOWS_SIGNED) on.
func TestAHeldWindowsReleaseWithNoSignedFileIsNotSignedWhateverTheSwitch(t *testing.T) {
	releasedAll(t) // Windows offered, with no release.json
	WindowsSigned = true
	t.Cleanup(func() { WindowsSigned = false })

	if windowsSigned() {
		t.Fatal("the switch alone says signed for a held release")
	}
	if got := smallLine("en"); !strings.Contains(got, smallByLang["en"].winUnsigned) || strings.Contains(got, smallByLang["en"].winSigned) {
		t.Errorf("the line under Get it: %q", got)
	}
	for _, a := range DesktopApps() {
		if a.OS == "windows" && !(beta(a) && unsignedWindows(a)) {
			t.Errorf("the card has no beta tag: %+v", a)
		}
	}
	if got := downloadEN.note("windows", ""); got != downloadEN.UnsignedWindows {
		t.Errorf("the note: %q", got)
	}
	if html := renderDownload(t, downloadEN); !strings.Contains(html, "isn&#39;t signed yet") {
		t.Error("the download page doesn't say the beta isn't signed yet")
	}
}
