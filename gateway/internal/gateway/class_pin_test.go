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
// Refused: the list names it only while planque's own code leaves out the same places. It writes that file itself, from what
// it does and not from these rows, and testdata/planque-links-left-out.tsv is a copy, at the planque commit the record
// names. So the row goes first, then planque with its pin, then its file here with the list. The same for the operation on
// the vendor's own page that's the same call (pinned_twins)
func TestALookWaitsForPlanqueToLeaveItsLinkOut(t *testing.T) {
	raw, err := os.ReadFile("testdata/planque-links-left-out.tsv")
	if err != nil {
		t.Fatal(err)
	}
	pinned := map[string]string{} // app and tool → where planque takes it out
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 || f[2] == "" || pinned[f[0]+" "+f[1]] != "" {
			t.Fatalf("planque-links-left-out.tsv: %q isn't one tool and its places, once", line)
		}
		pinned[f[0]+" "+f[1]] = f[2]
	}
	var record struct {
		AwaitingPin []string `json:"awaiting_pin"`
		LeftOutAt   string   `json:"links_left_out_at"`
	}
	if raw, err = os.ReadFile("testdata/planque-pinned-classes.json"); err == nil {
		err = json.Unmarshal(raw, &record)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(record.LeftOutAt) != 40 {
		t.Errorf("planque-pinned-classes.json: links_left_out_at is %q, and has to name the planque commit the file is from", record.LeftOutAt)
	}
	entries, err := fs.ReadDir(classFiles, "classes")
	if err != nil {
		t.Fatal(err)
	}
	held, read, waiting := 0, map[string]bool{}, []string(nil)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		var table struct {
			App  string `json:"app"`
			Only struct {
				Tools []string `json:"tools"`
			} `json:"only_looks"`
			Tools []struct {
				Name   string   `json:"name"`
				Signed bool     `json:"link_signed"`
				In     []string `json:"link_in"`
				Kept   []string `json:"links_kept"`
			} `json:"tools"`
			Twins []struct {
				Operation string   `json:"operation"`
				Twin      string   `json:"twin"`
				Held      []string `json:"held_arguments"`
			} `json:"pinned_twins"`
		}
		b, err := fs.ReadFile(classFiles, "classes/"+e.Name())
		if err == nil {
			err = json.Unmarshal(b, &table)
		}
		if err != nil {
			t.Fatal(err)
		}
		app := strings.ReplaceAll(strings.ToLower(table.App), "-", "_") // as planque's file names it
		same := !slices.Contains(record.AwaitingPin, e.Name())          // planque holds this very table
		if !same {
			waiting = append(waiting, app)
		}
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
			now, listed := strings.Join(where, ", "), slices.Contains(table.Only.Tools, tool.Name)
			hold := func(name string, look bool) {
				key := app + " " + name
				read[key] = true
				switch {
				case look && pinned[key] != now:
					t.Errorf("%s runs with no question, and planque takes its way in out at %q where this row says %q: it goes on the list once planque does", key, pinned[key], now)
				case same && pinned[key] != now:
					t.Errorf("%s: planque-links-left-out.tsv says %q, and this table, the same as planque's copy, %q", key, pinned[key], now)
				case look:
					held++
				}
			}
			hold(tool.Name, listed)
			// The vendor's own operation that's the same call: a look too once its row says what it holds (sameLook).
			for _, w := range table.Twins {
				if w.Twin == tool.Name {
					hold(w.Operation, listed && len(w.Held) > 0)
				}
			}
		}
	}
	for key := range pinned {
		if app, _, _ := strings.Cut(key, " "); !read[key] && !slices.Contains(waiting, app) {
			t.Errorf("planque-links-left-out.tsv names %s, which says no such place", key)
		}
	}
	if held == 0 {
		t.Fatal("no look waits on planque, so this holds nothing")
	}
}
