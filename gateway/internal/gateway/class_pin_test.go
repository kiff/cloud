package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// planque holds a read by KIFF's reviewed hands_out rows, read from a pinned
// copy of these tables (planque's internal/connector/kiffclasses, whose SOURCE
// names the commit). testdata/planque-pinned-classes.json records each table's
// sha256 as planque must hold it. A table changed, added or removed here
// without the record moving fails this test. The change writes the table's new
// hash in the record in the same pull request and lists the table under
// awaiting_pin, which says planque still holds the older rows at the record's
// commit; planque's pin then moves to the commit that carries the change, and
// the record names that commit and empties the list. So a row added here never
// sits unread by planque unnoticed.
func TestTheClassTablesMatchWhatPlanquePins(t *testing.T) {
	raw, err := os.ReadFile("testdata/planque-pinned-classes.json")
	if err != nil {
		t.Fatal(err)
	}
	// The record lists each table and its hash on lines of their own, so no
	// line holds an app's name beside 64 hex characters, which secret
	// scanners read as that app's token.
	var record struct {
		Commit      string   `json:"commit"`
		AwaitingPin []string `json:"awaiting_pin"`
		Tables      []struct {
			File   string `json:"file"`
			SHA256 string `json:"sha256"`
		} `json:"tables"`
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	pin := struct {
		Commit string
		Tables map[string]string
	}{record.Commit, map[string]string{}}
	for _, r := range record.Tables {
		pin.Tables[r.File] = r.SHA256
	}
	if len(pin.Commit) != 40 || len(pin.Tables) == 0 {
		t.Fatalf("the record names no full commit or no tables: %q, %d", pin.Commit, len(pin.Tables))
	}
	got := map[string]string{}
	entries, err := fs.ReadDir(classFiles, "classes")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := fs.ReadFile(classFiles, "classes/"+e.Name())
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		got[e.Name()] = hex.EncodeToString(sum[:])
	}
	for _, name := range slices.Sorted(maps.Keys(got)) {
		if want, ok := pin.Tables[name]; !ok {
			t.Errorf("%s is new since %s: planque doesn't read it until its pin moves", name, pin.Commit[:7])
		} else if want != got[name] {
			t.Errorf("%s changed since %s: planque reads the old rows until its pin moves", name, pin.Commit[:7])
		}
	}
	for _, name := range slices.Sorted(maps.Keys(pin.Tables)) {
		if _, ok := got[name]; !ok {
			t.Errorf("%s is gone since %s: planque still reads it until its pin moves", name, pin.Commit[:7])
		}
	}
	// A table awaiting planque's pin is one the record holds, named once.
	seen := map[string]bool{}
	for _, name := range record.AwaitingPin {
		if _, ok := pin.Tables[name]; !ok || seen[name] {
			t.Errorf("awaiting_pin names %q, which the record doesn't hold once", name)
		}
		seen[name] = true
	}
	if len(record.AwaitingPin) > 0 {
		t.Logf("awaiting planque's pin past %s: %s", pin.Commit[:7], strings.Join(record.AwaitingPin, ", "))
	}
}
