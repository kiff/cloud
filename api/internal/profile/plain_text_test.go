package profile

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The values the Card's words quote carry no direction mark, no control
// character and no line break: each is refused at Parse, naming its field,
// so no words digest the owner signs ever covers a line such a mark reorders.
func TestQuotedValuesCarryNoDirectionMarks(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/stripe-refunds.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(raw); err != nil {
		t.Fatalf("the base profile is refused: %v", err)
	}
	// Listed here by code point, not taken from the code's own test.
	marks := map[string]rune{
		"ALM U+061C": 0x061C, "LRM U+200E": 0x200E, "RLM U+200F": 0x200F,
		"LRE U+202A": 0x202A, "RLE U+202B": 0x202B, "PDF U+202C": 0x202C,
		"LRO U+202D": 0x202D, "RLO U+202E": 0x202E,
		"LRI U+2066": 0x2066, "RLI U+2067": 0x2067, "FSI U+2068": 0x2068, "PDI U+2069": 0x2069,
		"NUL": 0x00, "LF": 0x0A, "CR": 0x0D, "DEL": 0x7F, "NEL U+0085": 0x85,
		"LS U+2028": 0x2028, "PS U+2029": 0x2029,
		"ZWSP U+200B": 0x200B, "BOM U+FEFF": 0xFEFF, "WJ U+2060": 0x2060, "SHY U+00AD": 0x00AD,
		"MVS U+180E": 0x180E, "INVISIBLE TIMES U+2062": 0x2062, "HANGUL FILLER U+3164": 0x3164,
		"TAG LATIN A U+E0041": 0xE0041, "LANGUAGE TAG U+E0001": 0xE0001, "CANCEL TAG U+E007F": 0xE007F,
	}
	fields := map[string]struct {
		set  func(p map[string]any, v string)
		want string
	}{
		"vendor": {func(p map[string]any, v string) { p["vendor"] = v }, "profile: vendor "},
		"title": {func(p map[string]any, v string) {
			opAt(p, 2)["title"] = v
		}, "operation create_refund: title "},
		"resource.noun": {func(p map[string]any, v string) {
			opAt(p, 2)["resource"].(map[string]any)["noun"] = v
		}, "operation create_refund: resource.noun "},
	}
	for name, f := range fields {
		for mark, r := range marks {
			for _, at := range []string{"start", "middle", "end"} {
				t.Run(name+"/"+mark+"/"+at, func(t *testing.T) {
					v := "Refund" + string(r) + " 05"
					switch at {
					case "start":
						v = string(r) + "Refund 05"
					case "end":
						v = "Refund 05" + string(r)
					}
					_, err := Parse(withValues(t, raw, func(p map[string]any) { f.set(p, v) }))
					if err == nil {
						t.Fatalf("%s holding %s was accepted", name, mark)
					}
					if !strings.Contains(err.Error(), f.want) || !strings.Contains(err.Error(), "a direction mark, a control or an invisible character") {
						t.Fatalf("%s holding %s: refused as %q, want it to name %q", name, mark, err, f.want)
					}
				})
			}
		}
	}
}

// Right-to-left names, the joiners some scripts and emoji are written with,
// and a variation selector are text, not marks: they're kept.
func TestRightToLeftNamesAreKept(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/stripe-refunds.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"سترايب", "סטרייפ", "می" + string(rune(0x200C)) + "خواهم", "Stripe (EU)", string([]rune{0x1F469, 0x200D, 0x1F4BB}), "Caf" + string(rune(0xE9)) + " " + string([]rune{0x2615, 0xFE0F})} {
		_, err := Parse(withValues(t, raw, func(p map[string]any) {
			p["vendor"] = v
			opAt(p, 2)["title"] = v
			opAt(p, 2)["resource"].(map[string]any)["noun"] = v
		}))
		if err != nil {
			t.Fatalf("%q refused: %v", v, err)
		}
	}
}

// A value with nothing a reader sees is refused, though each of its
// characters may be kept inside a name: joiners alone, a variation selector
// alone, combining marks alone, the Braille blank.
func TestQuotedValuesHaveSomethingVisible(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/stripe-refunds.json")
	if err != nil {
		t.Fatal(err)
	}
	blanks := map[string]string{
		"ZWJ":            string(rune(0x200D)),
		"ZWNJ":           string(rune(0x200C)),
		"VS16":           string(rune(0xFE0F)),
		"combining only": string([]rune{0x0301, 0x0301, 0x0301}),
		"Braille blank":  string(rune(0x2800)),
	}
	fields := map[string]func(p map[string]any, v string){
		"vendor":        func(p map[string]any, v string) { p["vendor"] = v },
		"title":         func(p map[string]any, v string) { opAt(p, 2)["title"] = v },
		"resource.noun": func(p map[string]any, v string) { opAt(p, 2)["resource"].(map[string]any)["noun"] = v },
	}
	for name, set := range fields {
		for blank, v := range blanks {
			if _, err := Parse(withValues(t, raw, func(p map[string]any) { set(p, v) })); err == nil {
				t.Errorf("%s made of %s alone was accepted", name, blank)
			}
		}
	}
}

func opAt(p map[string]any, i int) map[string]any {
	return p["operations"].([]any)[i].(map[string]any)
}

func withValues(t *testing.T, raw []byte, change func(map[string]any)) []byte {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	change(p)
	out, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
