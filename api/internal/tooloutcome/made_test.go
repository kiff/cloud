package tooloutcome

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a value is looked for as a record's id only where it can be one, beside the argument it's in
// Category: honesty
// Attack: "RAW", 50 or a sentence is taken for a record; or a call that names a thousand makes KIFF look for them all
func TestTheIdsAHeldCallNames(t *testing.T) {
	said := func(raw string) string {
		var out []string
		for _, n := range idsIn(json.RawMessage(raw)) {
			out = append(out, n.arg+"="+n.id)
		}
		return strings.Join(out, " ")
	}
	for raw, want := range map[string]string{
		`{"parameters":{"discounts":[{"coupon":"VqNeYlyu"}],"subscription":"sub_12345678"}}`: "coupon=VqNeYlyu subscription=sub_12345678",
		`{"a":"VqNeYlyu","b":["VqNeYlyu"]}`:                                                  "a=VqNeYlyu",
		`{"order":9007199254740993,"rate":0.1234567,"n":50,"mode":"RAW","ok":true}`:          "order=9007199254740993",
		`{"note":"Half price for two months"}`:                                               "",
		`{}`:                                                                                 "", ``: "", `not json`: "",
	} {
		if got := said(raw); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	many := []string{}
	for i := range madeNamed + 1 {
		many = append(many, strconv.Itoa(10000000+i))
	}
	if got := said(`{"ids":[` + strings.Join(many, ",") + `]}`); got != "" {
		t.Errorf("more than is looked for: %q", got)
	}
}

// Invariant: a record's hash is its account's own, and holds no id that can be read
// Category: privacy
func TestAMadeRecordsHashIsTheAccountsOwn(t *testing.T) {
	a, b := contract.MadeRecord("t1", "VqNeYlyu"), contract.MadeRecord("t2", "VqNeYlyu")
	if a == b || len(a) != 64 || strings.Contains(a, "VqNeYlyu") || a != contract.MadeRecord("t1", "VqNeYlyu") || contract.MadeRecord("t1V", "qNeYlyu") == contract.MadeRecord("t1", "VqNeYlyu") {
		t.Fatalf("%s, %s", a, b)
	}
}
