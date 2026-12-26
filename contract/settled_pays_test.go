package contract

import (
	"slices"
	"testing"
)

func TestOnlyAPersonsWordThatNothingWasOrderedLiftsAPaysHold(t *testing.T) {
	vs, err := SettledPaysVectors()
	if err != nil || len(vs) == 0 {
		t.Fatal(len(vs), err)
	}
	for _, v := range vs {
		if got := PaysNotOrdered(v.Claim); !slices.Equal(got, v.Lifts) {
			t.Errorf("%s: lifts %v, want %v", v.ID, got, v.Lifts)
		}
	}
}
