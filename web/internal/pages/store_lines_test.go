package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/content/stores"
)

// "Get it"'s line says only the stores stores.json says are live: a store
// it says isn't drops out of the line, in every language, and until the file
// is read each part is as before.
func TestTheLineUnderGetItSaysOnlyLiveStores(t *testing.T) {
	t.Cleanup(stores.Reset)
	at := time.Now().UTC()
	hold := func(phone, iphone bool, countries int) {
		stores.Hold(stores.State{Version: 1, ReadAt: at,
			Play:     stores.Play{ReadAt: at, Phone: stores.App{Live: phone}, Countries: countries},
			AppStore: stores.AppStore{ReadAt: at, IPhone: stores.App{Live: iphone}}}, at)
	}
	for lang, p := range smallByLang {
		stores.Reset()
		if got := smallLine(lang); !strings.HasPrefix(got, p.playNoCount+" "+p.iphone+" "+p.computers+" ") {
			t.Errorf("%s, not read yet: %q", lang, got)
		}

		hold(true, true, 110)
		if got := smallLine(lang); !strings.Contains(got, strings.Replace(p.play, "%d", "110", 1)+" "+p.iphone+" ") {
			t.Errorf("%s, both live: %q", lang, got)
		}

		hold(false, true, 0)
		if got := smallLine(lang); strings.Contains(got, p.playNoCount) || strings.Contains(got, strings.SplitN(p.play, "%d", 2)[0]) || !strings.HasPrefix(got, p.iphone+" ") {
			t.Errorf("%s, Play not live: Android still said, or the line doesn't start with the iPhone: %q", lang, got)
		}

		hold(true, false, 110)
		if got := smallLine(lang); strings.Contains(got, p.iphone) {
			t.Errorf("%s, the App Store not live: still said: %q", lang, got)
		}

		hold(false, false, 0)
		if got := smallLine(lang); !strings.HasPrefix(got, p.computers+" ") {
			t.Errorf("%s, neither live: %q", lang, got)
		}
	}
}
