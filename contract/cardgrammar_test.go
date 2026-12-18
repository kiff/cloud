package contract

import (
	"bytes"
	"strings"
	"testing"
)

// The served grammar, pinned as literals: a change here is a change to what
// KIFF accepts, and needs the Security read (the file's own comment).
func TestCardGrammarPinsEveryBound(t *testing.T) {
	g := CardGrammar()
	b := g.Bounds
	ints := map[string][2]int64{
		"grants_min":                {int64(*b.GrantsMin), 1},
		"totals_min":                {int64(*b.TotalsMin), 1},
		"per_action_max_min":        {*b.PerActionMaxMin, 1},
		"hold_expiry_min_seconds":   {*b.HoldExpiryMinSeconds, 60},
		"hold_expiry_max_seconds":   {*b.HoldExpiryMaxSeconds, 7 * 24 * 3600},
		"title_max":                 {int64(*b.TitleMax), 60},
		"holders_max":               {int64(*b.HoldersMax), 20},
		"resource_values_max":       {int64(*b.ResourceValuesMax), 100},
		"resource_value_length_max": {int64(*b.ResourceValueLengthMax), 256},
		"opens_max":                 {int64(*b.OpensMax), 6},
		"opening_value_max":         {int64(*b.OpeningValueMax), 64},
	}
	for name, v := range ints {
		if v[0] != v[1] {
			t.Errorf("%s = %d, want %d", name, v[0], v[1])
		}
	}
	if !*b.ZeroCountAsksEveryCall {
		t.Error("a count of 0 asks every call")
	}
	gd := g.Guard
	if gd.Quantity != "count" || *gd.Limit != 10_000 || gd.Window != "calendar_day" || gd.Measure != "attempts" || *gd.PerCardMax != 1 {
		t.Errorf("guard = %+v, want count, 10000, calendar_day, attempts, one per Card", *gd)
	}
	var windows []string
	for _, w := range g.Windows {
		windows = append(windows, w.ID+":"+w.Resets)
	}
	if got := strings.Join(windows, ","); got != "calendar_day:midnight_local,rolling_1h:rolling,rolling_24h:rolling,rolling_7d:rolling,lifetime:never" {
		t.Errorf("windows = %s", got)
	}
	var qs, ms []string
	for _, q := range g.Quantities {
		qs = append(qs, q.ID)
	}
	for _, m := range g.Measures {
		ms = append(ms, m.ID+":"+m.DefaultFor)
	}
	if strings.Join(qs, ",") != "count,sum" || strings.Join(ms, ",") != "attempts:count,effects:sum" {
		t.Errorf("quantities %v, measures %v", qs, ms)
	}
}

// The loader fails closed: each broken copy of the file is refused.
func TestCardGrammarLoaderFailsClosed(t *testing.T) {
	good := string(cardGrammarJSON)
	if _, err := parseGrammar([]byte(good)); err != nil {
		t.Fatalf("the file itself: %v", err)
	}
	cases := map[string]string{
		"a bound removed":      strings.Replace(good, `  "opens_max": 6,`+"\n", "", 1),
		"a bound at zero":      strings.Replace(good, `"title_max": 60`, `"title_max": 0`, 1),
		"an unknown key":       strings.Replace(good, `"title_max": 60`, `"title_max": 60, "grants_max": 64`, 1),
		"a repeated key":       strings.Replace(good, `"title_max": 60`, `"title_max": 60, "title_max": 600`, 1),
		"a window, no length":  strings.Replace(good, `"resets": "rolling", "minutes": 60`, `"resets": "rolling"`, 1),
		"a window, no resets":  strings.Replace(good, `"resets": "rolling", "minutes": 60`, `"minutes": 60`, 1),
		"a window twice":       strings.Replace(good, `{"id": "rolling_1h"`, `{"id": "rolling_24h"`, 1),
		"the guard's window":   strings.Replace(good, `"window": "calendar_day", "measure"`, `"window": "monthly", "measure"`, 1),
		"the guard's limit":    strings.Replace(good, `"limit": 10000`, `"limit": 0`, 1),
		"no guard":             strings.Replace(good, `"guard":`, `"guard_off":`, 1),
		"trailing data":        good + "{}",
		"min above max":        strings.Replace(good, `"hold_expiry_min_seconds": 60`, `"hold_expiry_min_seconds": 700000`, 1),
		"a quantity, no shape": strings.Replace(good, `{"id": "count", "parameter": false, "per_action": false}`, `{"id": "count"}`, 1),
	}
	for name, broken := range cases {
		if broken == good {
			t.Errorf("%s: the case didn't change the file", name)
			continue
		}
		if _, err := parseGrammar([]byte(broken)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCardGrammarJSONIsTheEmbeddedBytes(t *testing.T) {
	b := CardGrammarJSON()
	if !bytes.Equal(b, cardGrammarJSON) {
		t.Fatal("served bytes differ from the file")
	}
	b[0] = 'x'
	if cardGrammarJSON[0] == 'x' {
		t.Fatal("a caller can change the embedded bytes")
	}
}
