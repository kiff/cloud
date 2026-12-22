package contract

import "testing"

func TestAPermitSaysWhetherItsCallIsALook(t *testing.T) {
	vs, err := PermitVectors()
	if err != nil || len(vs) == 0 {
		t.Fatal(len(vs), err)
	}
	for _, v := range vs {
		if got := PermitLook(v.Detail.Class, v.Detail.Approval); got != v.Look {
			t.Errorf("%s: %s, want %s", v.ID, got, v.Look)
		}
	}
}
