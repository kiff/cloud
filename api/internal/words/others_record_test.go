package words

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Every language that has the line has each of its words, and one that has none reads English.
func TestWhoseRecordIsReadIsSaid(t *testing.T) {
	for l, m := range othersRecord {
		if len(m) != 5 || strings.Count(m["line"], "%s") != 1 {
			t.Errorf("%s: %v", l, m)
		}
		for _, a := range contract.Abouts() {
			if got := Of(l).OthersRecord(a); m[a] == "" || !strings.Contains(got, m[a]) || strings.Contains(got, "%") {
				t.Errorf("%s: %s: %q", l, a, got)
			}
		}
	}
	if got := Of(EN).OthersRecord("pay ids bank"); got != "Reads other people's pay, ID numbers, bank details" {
		t.Error(got)
	}
	for _, v := range []string{"", "salary", "bank pay"} {
		if got := Of(EN).OthersRecord(v); got != "" {
			t.Errorf("%q: %q", v, got)
		}
	}
}
