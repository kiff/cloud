package contract

import "testing"

func TestAPermitSaysWhetherItsCallIsALook(t *testing.T) {
	vs, err := PermitVectors()
	if err != nil || len(vs) == 0 {
		t.Fatal(len(vs), err)
	}
	for _, v := range vs {
		if got := PermitLooks(v.Does); got != v.Looks {
			t.Errorf("%s: %v, want %v", v.ID, got, v.Looks)
		}
	}
}
