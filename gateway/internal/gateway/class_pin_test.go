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
// sha256 at that commit. A table changed, added or removed here without the
// record moving fails this test: move planque's pin to the commit that carries
// the change, then write the record again from it. So a row added here never
// sits unread by planque unnoticed.
func TestTheClassTablesMatchWhatPlanquePins(t *testing.T) {
	raw, err := os.ReadFile("testdata/planque-pinned-classes.json")
	if err != nil {
		t.Fatal(err)
	}
	var pin struct {
		Commit string            `json:"commit"`
		Tables map[string]string `json:"tables"`
	}
	if err := json.Unmarshal(raw, &pin); err != nil {
		t.Fatal(err)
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
}
