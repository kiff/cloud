package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/contract"
)

// Invariant: a call that a Card has to open says what its tool was before, and no other call says it
// Category: authority
// Attack: the agent sends the parameter itself, to have its tool read as harmless when the Card was signed
// Refused: the gateway's own is sent, and a tool that was nothing else sends none
func TestACallSaysWhatItsToolWas(t *testing.T) {
	was := []contract.ClassSpan{{Class: contract.ClassIrreversible, Until: time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)}}
	for name, c := range map[string]struct {
		tool string
		was  []contract.ClassSpan
		want int
	}{
		"a delete that was something else": {"TRELLO_DELETE_CARDS_BY_ID_CARD", was, 1},
		"one that never was":               {"TRELLO_DELETE_CARDS_BY_ID_CARD", nil, 0},
		"a plain change":                   {"TRELLO_ADD_CARDS", was, 0},
	} {
		params, err := Tool{Name: "x", UpstreamTool: c.tool, VendorTool: c.tool, App: strings.ToLower(strings.SplitN(c.tool, "_", 2)[0]), ClassWas: c.was}.params(map[string]any{"idCard": "1"})
		if err != nil {
			t.Fatal(err)
		}
		got, _ := params[contract.ParamClassWas].([]contract.ClassSpan)
		if len(got) != c.want {
			t.Errorf("%s (%v): %v", name, params[ClassParam], params[contract.ParamClassWas])
		}
	}
	if !contract.ReservedArg(contract.ParamClassWas) {
		t.Error("a tool's own argument could stand in for it")
	}
}
