package words

import (
	"reflect"
	"strings"
	"testing"
)

// Every language /upgrade speaks has every Settings › Buying line, and words
// every code: tafs cloud's refusals, stale and forbidden.
func TestEveryBuyingLanguageHasEveryLine(t *testing.T) {
	if len(buying) != len(UpgradeLanguages) {
		t.Fatalf("Buying lines in %d languages, /upgrade in %d", len(buying), len(UpgradeLanguages))
	}
	for _, tag := range UpgradeLanguages {
		b, ok := buying[tag]
		if !ok {
			t.Errorf("%s: no Buying lines", tag)
			continue
		}
		v := reflect.ValueOf(b)
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if f.Type.Kind() != reflect.String {
				continue
			}
			if strings.TrimSpace(v.Field(i).String()) == "" {
				t.Errorf("%s: %s is empty", tag, f.Name)
			}
		}
		if len(b.Errors) != len(BuyingCodes) {
			t.Errorf("%s: %d refusal lines, want %d", tag, len(b.Errors), len(BuyingCodes))
		}
		for _, c := range BuyingCodes {
			if strings.TrimSpace(b.Errors[c]) == "" {
				t.Errorf("%s: no line for %s", tag, c)
			}
		}
	}
}

// A tag with no lines reads English's, and a code with no line reads
// not_a_profile's, never the code.
func TestBuyingFallsBack(t *testing.T) {
	if BuyingIn("xx").Title != buying["en"].Title {
		t.Fatal("BuyingIn doesn't fall back to English")
	}
	en := BuyingIn("en")
	if got := en.Refusal("made_up"); got != en.Errors["not_a_profile"] {
		t.Errorf("an unknown code reads %q", got)
	}
}
