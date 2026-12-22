package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// vendorCall is one call of a vendor's own published API: what it takes, and
// what it can't do without. Its path's ids are in the call itself.
type vendorCall struct {
	Call  string   `json:"call"`
	Takes []string `json:"takes"`
	Needs []string `json:"needs"`
}

// fits says whether the call can take exactly these inputs: each is one of its
// parameters or stands for one id in its path, and nothing it needs is missing.
// An input's name counts only against the vendor's own parameters, never the
// tool's name.
func (c vendorCall) fits(needs, takes []string) bool {
	ids := strings.Count(c.Call, "{")
	given := slices.Concat(needs, takes)
	for _, in := range given {
		if slices.Contains(c.Takes, in) {
			continue
		}
		if ids--; ids < 0 || !slices.Contains(needs, in) {
			return false
		}
	}
	for _, n := range c.Needs {
		if !slices.Contains(given, n) {
			return false
		}
	}
	return ids == 0
}

// A look is matched by what its tool takes in, against the vendor's own
// description of its API: the call its row names takes those inputs, and no call
// that isn't a GET does, but one of postsThatOnlyRead. So a tool that changes
// something can't have a row in these apps, whatever it's called. Every app whose
// vendor publishes its description has its file here, testdata/<app>-calls.json.
func TestNoLookTakesWhatAWriteTakes(t *testing.T) {
	files, err := filepath.Glob("testdata/*-calls.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no published calls to check by: %v", err)
	}
	for _, file := range files {
		app := strings.TrimSuffix(filepath.Base(file), "-calls.json")
		t.Run(app, func(t *testing.T) { looksByInputs(t, app, file) })
	}
}

// toolInputs are a tool's inputs as the connector publishes them. Adds are the
// ones it gives the tool that the vendor's call doesn't have, each read in the
// tool's own description.
type toolInputs struct {
	Name  string   `json:"name"`
	Needs []string `json:"needs"`
	Takes []string `json:"takes"`
	Adds  []string `json:"adds"`
}

func (i toolInputs) hash() string {
	list := func(in []string) string { return strings.Join(slices.Sorted(slices.Values(in)), ",") }
	sum := sha256.Sum256([]byte("needs:" + list(i.Needs) + "|takes:" + list(i.Takes) + "|adds:" + list(i.Adds)))
	return hex.EncodeToString(sum[:8])
}

func looksByInputs(t *testing.T, app, file string) {
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Calls []vendorCall `json:"calls"`
		Tools []toolInputs `json:"tools"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	table, err := classFiles.ReadFile("classes/" + app + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var rows struct {
		Tools []struct {
			Name  string `json:"name"`
			Looks *looks `json:"looks"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(table, &rows); err != nil {
		t.Fatal(err)
	}
	writes := func(needs, takes []string) (fit []string) {
		for _, c := range data.Calls {
			if _, reads := postsThatOnlyRead[c.Call]; !reads && !strings.HasPrefix(c.Call, "GET ") && c.fits(needs, takes) {
				fit = append(fit, c.Call)
			}
		}
		return fit
	}
	seen := 0
	for _, row := range rows.Tools {
		if row.Looks == nil {
			continue
		}
		i := slices.IndexFunc(data.Tools, func(d toolInputs) bool { return d.Name == row.Name })
		if i < 0 {
			t.Errorf("%s: a look with no inputs to check it by", row.Name)
			continue
		}
		seen++
		tool := data.Tools[i]
		if row.Looks.Published == "" {
			t.Errorf("%s: names no version of the vendor's description", row.Name)
		}
		if got := tool.hash(); row.Looks.Inputs != got {
			t.Errorf("%s: its inputs are %s and its row was read at %q: read the tool and its call again", row.Name, got, row.Looks.Inputs)
		}
		if !slices.ContainsFunc(data.Calls, func(c vendorCall) bool {
			return c.Call == row.Looks.Call && c.fits(tool.Needs, tool.Takes)
		}) {
			t.Errorf("%s: %s doesn't take its inputs", row.Name, row.Looks.Call)
		}
		if fit := writes(tool.Needs, tool.Takes); len(fit) > 0 {
			t.Errorf("%s: a call that changes something takes its inputs too: %v", row.Name, fit)
		}
		// Stripe's expand can pull another record into the answer, an
		// invoice's payment page among them.
		if app == "stripe" && slices.Contains(slices.Concat(tool.Needs, tool.Takes), "expand") {
			t.Errorf("%s: takes expand", row.Name)
		}
	}
	if seen == 0 {
		t.Fatal("no look was checked")
	}
	// The check can say no: a tool that takes one record's id alone could be
	// the one that deletes it.
	if fit := writes([]string{"one_id"}, nil); !slices.ContainsFunc(fit, func(c string) bool { return strings.HasPrefix(c, "DELETE ") }) {
		t.Errorf("one id fits no delete: %v", fit)
	}
}
