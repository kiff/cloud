package contract

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestPayEndedIsTheVectorsList(t *testing.T) {
	raw, err := os.ReadFile("testdata/pay-ended.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Steps   []string `json:"steps"`
		Dropped []string `json:"dropped"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	got := PayEndedSteps()
	slices.Sort(got)
	want := slices.Clone(v.Steps)
	slices.Sort(want)
	if !slices.Equal(got, want) || len(want) != 27 {
		t.Fatalf("the list is %v, the vector's %v. If the change is meant, write testdata/pay-ended.json again and copy it to kiff/tafs's contracts/pay-ended.json, which tafs cloud, planque and kiff/agents hold their lists to", got, want)
	}
	for _, s := range v.Steps {
		if PayEndedStep(s) != s {
			t.Errorf("%q is a step and is kept", s)
		}
	}
	for _, s := range append(v.Dropped, strings.Repeat("a", 10<<10), strings.Repeat("checkout_changed", 640)) {
		if got := PayEndedStep(s); got != "" {
			t.Errorf("%.40q is dropped whole, got %q", s, got)
		}
	}
}
