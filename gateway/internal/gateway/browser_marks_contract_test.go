package gateway

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Every browser tool's registration case in the connection contract marks it
// as KIFF classes it: a tool in browseWrites is registered without
// read_only and listed without readOnlyHint, and one in browseReads with
// both. The connection builds its registrations from these cases, and Card
// drafting reads the mark: a write marked read was drafted as a read, which
// KIFF then refused at the call. And every browser tool KIFF names has a
// case, so a new one can't be added on one side only.
func TestTheContractsBrowserCasesMarkEachToolAsKIFFClassesIt(t *testing.T) {
	vectors, err := contract.Vectors()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, v := range vectors {
		if v.Want.Status != 201 {
			continue
		}
		var r struct {
			Tool       string `json:"tool"`
			VendorTool string `json:"vendor_tool"`
			ReadOnly   bool   `json:"read_only"`
		}
		if err := json.Unmarshal(v.Request, &r); err != nil {
			t.Fatalf("case %s: %v", v.ID, err)
		}
		write, read := slices.Contains(browseWrites, r.VendorTool), slices.Contains(browseReads, r.VendorTool)
		if !write && !read {
			continue
		}
		seen[r.VendorTool] = true
		if write && r.ReadOnly {
			t.Errorf("case %s: %s is registered read_only, and KIFF classes it a write (browseWrites)", v.ID, r.VendorTool)
		}
		if read && !r.ReadOnly {
			t.Errorf("case %s: %s is registered as a write, and KIFF classes it a read (browseReads)", v.ID, r.VendorTool)
		}
		for _, tool := range v.Tools {
			if tool.Name == r.Tool && tool.ReadOnlyHint != read {
				t.Errorf("case %s: %s is listed with readOnlyHint %v, and KIFF classes it a read: %v", v.ID, r.VendorTool, tool.ReadOnlyHint, read)
			}
		}
	}
	for _, name := range append(slices.Clone(browseWrites), browseReads...) {
		if !seen[name] {
			t.Errorf("%s: KIFF classes it, and the contract has no registration case for it", name)
		}
	}
}
