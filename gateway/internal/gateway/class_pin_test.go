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

// Invariant: a look runs with no question only once planque takes the way in out of its answer
// Category: authority
// Attack: a row says where a download's signed link is and the tool goes on its app's list of looks, all in one change. KIFF
// goes live before planque has the row, and an agent is handed a link that opens the file for whoever holds it
// Refused: the list names it only while planque's own copy, at its pinned commit, says the same places
// (testdata/planque-leaves-out.tsv). So the row goes first, then planque's pin with this file, then the list
func TestALookWaitsForPlanqueToLeaveItsLinkOut(t *testing.T) {
	raw, err := os.ReadFile("testdata/planque-leaves-out.tsv")
	if err != nil {
		t.Fatal(err)
	}
	pinned := map[string]string{} // table and tool → where, at planque's commit
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 || f[2] == "" || pinned[f[0]+" "+f[1]] != "" {
			t.Fatalf("planque-leaves-out.tsv: %q isn't one tool and its places, once", line)
		}
		pinned[f[0]+" "+f[1]] = f[2]
	}
	var record struct {
		AwaitingPin []string `json:"awaiting_pin"`
	}
	if raw, err = os.ReadFile("testdata/planque-pinned-classes.json"); err == nil {
		err = json.Unmarshal(raw, &record)
	}
	if err != nil {
		t.Fatal(err)
	}
	entries, err := fs.ReadDir(classFiles, "classes")
	if err != nil {
		t.Fatal(err)
	}
	held, read := 0, map[string]bool{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		var table struct {
			Only struct {
				Tools []string `json:"tools"`
			} `json:"only_looks"`
			Tools []struct {
				Name   string   `json:"name"`
				Signed bool     `json:"link_signed"`
				In     []string `json:"link_in"`
				Kept   []string `json:"links_kept"`
			} `json:"tools"`
		}
		b, err := fs.ReadFile(classFiles, "classes/"+e.Name())
		if err == nil {
			err = json.Unmarshal(b, &table)
		}
		if err != nil {
			t.Fatal(err)
		}
		same := !slices.Contains(record.AwaitingPin, e.Name()) // planque holds this very table
		for _, tool := range table.Tools {
			var where []string
			if tool.Signed {
				where = append(where, "signed")
			}
			for _, f := range tool.In {
				where = append(where, "in "+f)
			}
			for _, f := range tool.Kept {
				where = append(where, "kept "+f)
			}
			if len(tool.In) == 0 && !tool.Signed {
				continue
			}
			key, now := e.Name()+" "+tool.Name, strings.Join(where, ", ")
			read[key] = true
			switch look := slices.Contains(table.Only.Tools, tool.Name); {
			case look && pinned[key] != now:
				t.Errorf("%s runs with no question, and planque's copy says its way in is %q where this row says %q: it goes on the list once planque's pin has the row", key, pinned[key], now)
			case same && pinned[key] != now:
				t.Errorf("%s: planque-leaves-out.tsv says %q, and planque's copy, the same as this table, %q", key, pinned[key], now)
			case look:
				held++
			}
		}
	}
	for key := range pinned {
		if table, _, _ := strings.Cut(key, " "); !read[key] && !slices.Contains(record.AwaitingPin, table) {
			t.Errorf("planque-leaves-out.tsv names %s, which says no such place", key)
		}
	}
	if held == 0 {
		t.Fatal("no look waits on planque, so this holds nothing")
	}
}
