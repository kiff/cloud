package contract

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Every checkout case's block is the contract's shape, with no field it
// doesn't know, and each id is one case or one pending entry, never both.
func TestEveryCheckoutCaseIsTheContractsShape(t *testing.T) {
	f, err := CheckoutVectors()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range f.Cases {
		if c.ID == "" || seen[c.ID] {
			t.Fatalf("case id %q empty or repeated", c.ID)
		}
		seen[c.ID] = true
		dec := json.NewDecoder(bytes.NewReader(c.Block))
		dec.DisallowUnknownFields()
		var b CheckoutBlock
		if err := dec.Decode(&b); err != nil {
			t.Fatalf("%s: %v", c.ID, err)
		}
		if b.V != CheckoutLabel && b.V != CheckoutLabelV2 {
			t.Fatalf("%s: label %q", c.ID, b.V)
		}
		switch c.Want.Outcome {
		case "opened":
			if c.Want.Total <= 0 || c.Want.Reason != "" {
				t.Fatalf("%s: an opened case names its total and no reason", c.ID)
			}
		case "refused":
			if c.Want.Reason == "" {
				t.Fatalf("%s: a refused case names its reason", c.ID)
			}
		default:
			t.Fatalf("%s: outcome %q", c.ID, c.Want.Outcome)
		}
	}
	for _, id := range f.Pending {
		if seen[id] {
			t.Fatalf("%s is both a case and pending", id)
		}
	}
}

// Every field of the block is either one a pay's checkout carries and
// compares (PayCheckoutFields) or the block's own (BlockOwnFields), never
// both, never neither: a field added to the block is placed on purpose.
func TestEveryBlockFieldIsThePaysOrTheBlocksOwn(t *testing.T) {
	pay, own := map[string]bool{}, map[string]bool{}
	for _, f := range PayCheckoutFields {
		pay[f] = true
	}
	for _, f := range BlockOwnFields {
		if pay[f] {
			t.Errorf("%q is both the pay's and the block's own", f)
		}
		own[f] = true
	}
	seen := map[string]bool{}
	bt := reflect.TypeOf(CheckoutBlock{})
	for i := range bt.NumField() {
		name, _, _ := strings.Cut(bt.Field(i).Tag.Get("json"), ",")
		seen[name] = true
		if !pay[name] && !own[name] {
			t.Errorf("the block's %q is neither the pay's checkout nor the block's own: place it", name)
		}
	}
	for f := range pay {
		if !seen[f] {
			t.Errorf("the pay's %q isn't a field of the block", f)
		}
	}
}
