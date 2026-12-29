package gateway

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a tool that KIFF gives no app is never less than it was by what else its relay says of it
// Category: authority
// Attack: an update whose app is left out carries pins, or says its arguments are the vendor's own, and a call goes by that
// Refused: the tool's class stays, or goes up
func TestAToolWithNoAppIsNoLessByItsRelaysWord(t *testing.T) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil {
		t.Fatal(tablesErr)
	}
	pins := []VendorPin{{Path: "status", Value: json.RawMessage(`"draft"`)}}
	seen := 0
	for app, rows := range tables {
		for name := range rows {
			seen++
			bare := Tool{Name: name, VendorTool: name, UpstreamTool: name}
			said := bare
			said.VendorPins, said.VendorArgs = pins, true
			destroys := said
			destroys.DestructiveHint = true
			was := bare.ClassRecord().Class
			for how, now := range map[string]string{"its pins and arguments": said.ClassRecord().Class, "and its vendor's word that it destroys": destroys.ClassRecord().Class} {
				if contract.ClassRank(now) < contract.ClassRank(was) {
					t.Errorf("%s of %s, by %s: %s, was %s", name, app, how, now, was)
				}
			}
		}
	}
	if seen < 1000 {
		t.Fatalf("only %d tools were read", seen)
	}
}
