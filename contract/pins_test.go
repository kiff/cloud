package contract

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func pinsOf(t *testing.T, raw string) []Pin {
	t.Helper()
	var pins []Pin
	if err := json.Unmarshal([]byte(raw), &pins); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return pins
}

// A connection can fix a value of any kind, at the vendor's own path, and it's
// kept and written again exactly as it came: nothing turns it into a float.
func TestAFixedValueIsAnyJSONAndKeptAsItsWritten(t *testing.T) {
	for _, raw := range []string{
		`[{"path":"parameters.percent_off","value":50,"fixed":true}]`,
		`[{"path":"parameters.rate","value":0.10,"fixed":true}]`,
		`[{"path":"Account.Ref-1","value":"a text longer than any value the relay sets by itself, which is still what the person fixed","fixed":true}]`,
		`[{"path":"livemode","value":false,"fixed":true}]`,
		`[{"path":"parameters.expand","value":["data.evidence"],"fixed":true}]`,
		`[{"path":"parameters","value":{"limit":9007199254740991,"status":"open"},"fixed":true}]`,
	} {
		pins := pinsOf(t, raw)
		if why := VendorPinsRefusal(pins); why != "" || !AnyFixed(pins) {
			t.Errorf("%s: %q", raw, why)
		}
		if b, _ := json.Marshal(pins); string(b) != raw {
			t.Errorf("written again: %s, came as %s", b, raw)
		}
	}
}

func TestWhatNoPermitCanSignIsNotFixed(t *testing.T) {
	long := strings.Repeat("a", MaxPinsBytes)
	for name, raw := range map[string]string{
		"no value":                    `[{"path":"a","fixed":true}]`,
		"null":                        `[{"path":"a","value":null,"fixed":true}]`,
		"a marker":                    `[{"path":"a","marker":true,"fixed":true}]`,
		"a whole number past 2^53-1":  `[{"path":"a","value":9007199254740992,"fixed":true}]`,
		"that number in a list":       `[{"path":"a","value":[{"b":9007199254740993}],"fixed":true}]`,
		"that number as a power":      `[{"path":"a","value":1e20,"fixed":true}]`,
		"more digits than are kept":   `[{"path":"a","value":0.1000000000000000055,"fixed":true}]`,
		"a number too small to keep":  `[{"path":"a","value":1e-999999999,"fixed":true}]`,
		"a space in the path":         `[{"path":"a b","value":1,"fixed":true}]`,
		"a path that draws backwards": `[{"path":"a\u202eb","value":1,"fixed":true}]`,
		"an empty name":               `[{"path":"a..b","value":1,"fixed":true}]`,
		"too deep":                    `[{"path":"a.b.c.d.e","value":1,"fixed":true}]`,
		"twice":                       `[{"path":"a","value":1,"fixed":true},{"path":"a","value":1,"fixed":true}]`,
		"too much for a header":       `[{"path":"a","value":"` + long + `","fixed":true}]`,
		"a number nobody fixed":       `[{"path":"a","value":5}]`,
		"a list nobody fixed":         `[{"path":"a","value":["b"]}]`,
	} {
		if VendorPinsRefusal(pinsOf(t, raw)) == "" {
			t.Errorf("%s: kept", name)
		}
	}
	// The bound is for all of a tool's pins, its relay's own among them.
	part := strings.Repeat("a", 60)
	var own []Pin
	for i := range MaxVendorPins {
		own = append(own, Pin{Path: strings.Join([]string{part, part, strconv.Itoa(i) + "x"}, "."), Value: part})
	}
	if why := VendorPinsRefusal(own); !strings.Contains(why, "bytes together") {
		t.Errorf("%d of a relay's own, past the bound together: %q", len(own), why)
	}
	// One read as a float can't say how it was written.
	if VendorPinsRefusal([]Pin{{Path: "a", Value: 0.5, Fixed: true}}) == "" {
		t.Error("a float: kept")
	}
	var p Pin
	if json.Unmarshal([]byte(`{"path":"a","value":1,"fixed":true,"note":"x"}`), &p) == nil {
		t.Error("a pin that says something KIFF doesn't know was read")
	}
}
