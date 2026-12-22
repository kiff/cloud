package gateway

import (
	"encoding/json"
	"os"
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

// A Stripe look is matched by what the tool takes in, against Stripe's own
// description of its API: the call its row names takes those inputs, and no
// call that isn't a GET does. So a tool that changes something can't have a
// row here, whatever it's called.
func TestNoStripeLookTakesWhatAWriteTakes(t *testing.T) {
	raw, err := os.ReadFile("testdata/stripe-calls.json")
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Calls []vendorCall `json:"calls"`
		Tools []struct {
			Name  string   `json:"name"`
			Needs []string `json:"needs"`
			Takes []string `json:"takes"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	table, err := classFiles.ReadFile("classes/stripe.json")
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
			if !strings.HasPrefix(c.Call, "GET ") && c.fits(needs, takes) {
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
		i := slices.IndexFunc(data.Tools, func(d struct {
			Name  string   `json:"name"`
			Needs []string `json:"needs"`
			Takes []string `json:"takes"`
		}) bool {
			return d.Name == row.Name
		})
		if i < 0 {
			t.Errorf("%s: a look with no inputs to check it by", row.Name)
			continue
		}
		seen++
		tool := data.Tools[i]
		if !slices.ContainsFunc(data.Calls, func(c vendorCall) bool {
			return c.Call == row.Looks.Call && c.fits(tool.Needs, tool.Takes)
		}) {
			t.Errorf("%s: %s doesn't take its inputs", row.Name, row.Looks.Call)
		}
		if fit := writes(tool.Needs, tool.Takes); len(fit) > 0 {
			t.Errorf("%s: a call that isn't a GET takes its inputs too: %v", row.Name, fit)
		}
		// expand can pull another record into the answer, an invoice's
		// payment page among them.
		if slices.Contains(tool.Needs, "expand") || slices.Contains(tool.Takes, "expand") {
			t.Errorf("%s: takes expand", row.Name)
		}
	}
	if seen == 0 {
		t.Fatal("no Stripe look was checked")
	}
	// The check can say no: a tool that takes one subscription's id could be
	// the one that cancels it.
	if fit := writes([]string{"subscription_id"}, nil); !slices.Contains(fit, "DELETE /v1/subscriptions/{subscription_exposed_id}") {
		t.Errorf("one subscription's id fits no cancel: %v", fit)
	}
}
