package contract

import (
	"encoding/json"
	"testing"
)

func TestOnlyAPayRefusedBeforeItLeftSentNothing(t *testing.T) {
	vs, err := PayRefusedVectors()
	if err != nil || len(vs) == 0 {
		t.Fatal(len(vs), err)
	}
	said := map[string]bool{}
	for _, v := range vs {
		var r PayRefused
		if err := json.Unmarshal(v.Refused, &r); err != nil {
			t.Fatal(v.ID, err)
		}
		if step, ok := r.NothingLeft(); ok != v.NothingLeft || step != v.Ended {
			t.Errorf("%s: %q %v, want %q %v", v.ID, step, ok, v.Ended, v.NothingLeft)
		} else if ok {
			said[r.Code] = true
		}
	}
	for code, step := range refusedPays {
		if !said[code] || (step != "" && PayEndedStep(step) == "") {
			t.Errorf("%s: in no shared case, or its step %q isn't on the list", code, step)
		}
	}
}
