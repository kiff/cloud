package contract

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"testing"
)

// Each case's request gives the case's answer through Check alone, the shape
// rules with no handler: a connector runs the same rules on what it builds.
//
// With KIFF_CONTRACT_VECTORS naming a file, its cases run instead: a deploy runs the cases of the commit a connector is
// pinned to through this commit's rules (scripts/contract-pin.sh), and a case accepted there and refused here stops it.
func TestVectorsThroughCheck(t *testing.T) {
	cases, err := Vectors()
	if path := os.Getenv("KIFF_CONTRACT_VECTORS"); path != "" {
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			t.Fatal(rerr)
		}
		cases, err = VectorsFrom(b)
	}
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
		if u := c.Update; u != nil {
			var body RelayUpdate
			dec := json.NewDecoder(bytes.NewReader(u.Body))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&body); err != nil {
				t.Fatalf("%s: the update isn't a RelayUpdate: %v", c.ID, err)
			}
			status, msg := CheckRelayUpdate(body)
			switch {
			case u.Want.Status < 300 && status != 0:
				t.Errorf("%s's update: want accepted, CheckRelayUpdate says %d %q", c.ID, status, msg)
			case u.Want.Status >= 300 && (status != u.Want.Status || msg != u.Want.Error):
				t.Errorf("%s's update: want %d %q, CheckRelayUpdate says %d %q", c.ID, u.Want.Status, u.Want.Error, status, msg)
			}
		}
	}
}

// Every kind of registration KIFF accepts has a Card KIFF accepts over it, so a runtime's draft tool has a case for
// every kind it can be handed (the coverage rule): a kind with no Card case fails here, in kiff/cloud, before a
// runtime pins it.
func TestEveryAcceptedKindHasACard(t *testing.T) {
	regs, err := Vectors()
	if err != nil {
		t.Fatal(err)
	}
	cards, err := CardVectors()
	if err != nil {
		t.Fatal(err)
	}
	accepted := func(status int) bool { return status >= 200 && status < 300 }
	on := map[string]bool{}
	for _, c := range cards {
		if accepted(c.Want.Status) {
			for _, id := range c.On {
				on[id] = true
			}
		}
	}
	kinds := map[string]bool{}
	for _, r := range regs {
		if !accepted(r.Want.Status) {
			continue
		}
		if _, seen := kinds[r.Kind]; !seen {
			kinds[r.Kind] = false
		}
		kinds[r.Kind] = kinds[r.Kind] || on[r.ID]
	}
	for kind, carded := range kinds {
		if !carded {
			t.Errorf("registration kind %q is accepted, and no accepted Card case is on any of its cases", kind)
		}
	}
}
