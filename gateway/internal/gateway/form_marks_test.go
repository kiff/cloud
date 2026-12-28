package gateway

import (
	"encoding/json"
	"os"
	"testing"
)

// What a page's form sends is marked by the connection and read here, so both keep one file: there each page is read in a real
// browser and gives its mark, and here each of those marks gets its answer. A form with a file, a password or somebody's address
// in it says its site alone, so it's neither a look nor a part of a purchase.
func TestEachMarkThatTheConnectionGives(t *testing.T) {
	raw, err := os.ReadFile("testdata/form-marks.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Name string
			Form map[string]any
			Buy  bool `json:"a_purchase_may_need_it"`
			Look bool `json:"only_looks"`
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil || len(file.Cases) == 0 {
		t.Fatalf("%d cases, %v", len(file.Cases), err)
	}
	for _, c := range file.Cases {
		if got := sendsNothingWritten(c.Form); got != c.Buy {
			t.Errorf("%s: may be part of a purchase: %t, want %t", c.Name, got, c.Buy)
		}
		if got := getForm(c.Form); got != c.Look {
			t.Errorf("%s: only looks: %t, want %t", c.Name, got, c.Look)
		}
	}
}
