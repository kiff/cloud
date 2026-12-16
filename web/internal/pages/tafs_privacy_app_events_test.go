package pages

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// tafs Privacy says where an approved app event goes and how long each step keeps it, as tafs
// cloud and planque do: Composio delivers it to planque, which keeps it only until delivered
// (planque event_deliveries.go); the taf's run reads it and keeps it as a run; one that comes
// early waits up to 10 minutes (doors.ts EARLY_EVENT_KEPT_MS); one held for credits, AI consent or
// a halt (the taf's or the account's, kiff/tafs#3513) waits up to 48 hours, then is reported
// unanswered and deleted within a day (doors/hold.ts).
func TestTafsPrivacyNamesWhatAnAppEventKeeps(t *testing.T) {
	var b bytes.Buffer
	if err := TafsPrivacy().Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(b.String(), "&#39;", "'")
	for _, want := range []string{
		"the app tells Composio, the connection service, which tells planque",
		"keeping it only until it's delivered",
		"Composio may keep it in its logs for up to a year, in the United States",
		"it goes to the AI model with that run and is kept as the run is",
		"waits up to 10 minutes",
		"or while the taf waits for your consent to AI use, or while it or the account is halted, waits up to 48 hours",
		"then is reported unanswered and deleted within a day after",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("/tafs/privacy lacks %q", want)
		}
	}
}

// Every language has the item once, with the same services and the same figures.
func TestTafsPrivacyAppEventsInEveryLanguage(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(cardLimitsRefused) {
		t.Fatalf("%d tafs privacy pages, %d languages known", len(files), len(cardLimitsRefused))
	}
	item := regexp.MustCompile(`<li id="app-events">.*</li>`)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		got := item.FindAllString(string(raw), -1)
		if len(got) != 1 {
			t.Errorf("%s: %d app-events items, want 1", f, len(got))
			continue
		}
		for _, want := range []string{"Composio", "planque", "tafs", "10", "48"} {
			if !strings.Contains(got[0], want) {
				t.Errorf("%s: the app-events item lacks %q", f, want)
			}
		}
	}
}
