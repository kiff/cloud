package contract

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
)

// Each case's request gives the case's answer through Check alone, the shape
// rules with no handler: a connector runs the same rules on what it builds.
func TestVectorsThroughCheck(t *testing.T) {
	cases, err := Vectors()
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if c.ID == "" || seen[c.ID] {
			t.Fatalf("case id %q is empty or repeated", c.ID)
		}
		seen[c.ID] = true
		var r Registration
		dec := json.NewDecoder(bytes.NewReader(c.Request))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&r); err != nil {
			t.Fatalf("%s: the request isn't a Registration: %v", c.ID, err)
		}
		var tool, lookup *Tool
		for i := range c.Tools {
			switch c.Tools[i].Name {
			case r.Tool:
				tool = &c.Tools[i]
			case r.OutcomeLookupTool:
				lookup = &c.Tools[i]
			}
		}
		if tool == nil {
			t.Fatalf("%s: the server lists no %s", c.ID, r.Tool)
		}
		status, msg := Check(r, *tool, lookup)
		switch {
		case c.Want.Status == http.StatusCreated && status != 0:
			t.Errorf("%s: want accepted, Check says %d %q", c.ID, status, msg)
		case c.Want.Status != http.StatusCreated && (status != c.Want.Status || msg != c.Want.Error):
			t.Errorf("%s: want %d %q, Check says %d %q", c.ID, c.Want.Status, c.Want.Error, status, msg)
		}
	}
}
