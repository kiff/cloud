package tenant_test

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/tenant"
)

func TestParseShownName(t *testing.T) {
	ok := map[string]string{
		"  Maria Lopez ":        "Maria Lopez",
		"Stripe (EU)":           "Stripe (EU)",
		"מריה לופז":             "מריה לופז",
		"ماريا لوبيز":           "ماريا لوبيز",
		"می\u200cخواهم":         "می\u200cخواهم", // a Persian word keeps its zero-width non-joiner
		strings.Repeat("a", 80): strings.Repeat("a", 80),
	}
	for in, want := range ok {
		if got, valid := tenant.ParseShownName(in); !valid || got != want {
			t.Errorf("ParseShownName(%q) = %q, %v; want %q", in, got, valid, want)
		}
	}
	// Listed by code point, not taken from the code.
	marks := []rune{0x061C, 0x200E, 0x200F, 0x202A, 0x202B, 0x202C, 0x202D, 0x202E,
		0x2066, 0x2067, 0x2068, 0x2069, 0x2028, 0x2029, 0x0000, 0x0009, 0x000A, 0x001B, 0x007F, 0x0085}
	for _, m := range marks {
		for _, v := range []string{string(m) + "Maria", "Ma" + string(m) + "ria", "Maria" + string(m)} {
			// A space-like mark at either end is trimmed off, never kept;
			// anywhere it would be kept, the name is refused.
			if got, valid := tenant.ParseShownName(v); valid && strings.ContainsRune(got, m) {
				t.Errorf("ParseShownName with U+%04X = %q, kept", m, got)
			}
		}
		if got, valid := tenant.ParseShownName("Ma" + string(m) + "ria"); valid {
			t.Errorf("ParseShownName with U+%04X inside = %q, accepted", m, got)
		}
	}
	// One of each hidden class, by code point: zero-width space, BOM, word
	// joiner, soft hyphen, Mongolian vowel separator, the deprecated format
	// controls, interlinear annotation, tag characters, Hangul fillers and
	// the combining grapheme joiner.
	hidden := []rune{0x200B, 0xFEFF, 0x2060, 0x00AD, 0x180E, 0x206A, 0x206F, 0xFFF9, 0xFFFB,
		0xE0001, 0xE0041, 0xE007F, 0x115F, 0x3164, 0xFFA0, 0x034F}
	for _, h := range hidden {
		if got, valid := tenant.ParseShownName("Acme" + string(h) + "Ltd"); valid {
			t.Errorf("ParseShownName with U+%04X = %q, accepted", h, got)
		}
	}
	// What scripts and emoji need stays: the joiners and variation selectors.
	for _, v := range []string{"\u0915\u094D\u200D\u0937", "\U0001F469\u200D\U0001F4BB", "\u2764\uFE0F", "\u845B\U000E0100"} {
		if got, valid := tenant.ParseShownName(v); !valid || got != v {
			t.Errorf("ParseShownName(%q) = %q, %v; want it kept", v, got, valid)
		}
	}
	// Nothing visible on its own: only a joiner, a non-joiner, a variation
	// selector, combining marks, or the Braille blank.
	for _, v := range []string{"\u200D", "\u200C", "\uFE0F", "\u0301\u0301\u0301", "\u2800", "\u2800\u200D"} {
		if got, valid := tenant.ParseShownName(v); valid {
			t.Errorf("ParseShownName(%q) = %q, accepted with nothing visible", v, got)
		}
	}
	for _, v := range []string{"", "   ", strings.Repeat("a", 81), "\xff"} {
		if _, valid := tenant.ParseShownName(v); valid {
			t.Errorf("ParseShownName(%q) accepted", v)
		}
	}
}

func TestShownNameFor(t *testing.T) {
	if got := tenant.ShownNameFor(tenant.Tenant{}); got != "" {
		t.Errorf("no metadata: %q", got)
	}
	tt := tenant.Tenant{Metadata: map[string]any{tenant.MetadataKeyShownName: "Maria Lopez"}}
	if got := tenant.ShownNameFor(tt); got != "Maria Lopez" {
		t.Errorf("set: %q", got)
	}
	tt.Metadata[tenant.MetadataKeyShownName] = "Maria\u202eLopez"
	if got := tenant.ShownNameFor(tt); got != "" {
		t.Errorf("a kept value that no longer parses is served: %q", got)
	}
}

// A shown name is quoted in a taf's AI line, which must fit kiff/agents' 300
// bytes in every language: so it has at most MaxShownNameBytes (195) bytes
// as well as 80 characters. 80 two-byte characters fit, 65 three-byte ones
// do and 66 don't, and a name kept before the cap reads as none, so the line
// goes on to the company rather than naming no one.
func TestShownNameFitsATafsLineInBytes(t *testing.T) {
	emoji := "\U0001F600" // four bytes
	for in, valid := range map[string]bool{
		strings.Repeat("ж", 80):            true,  // 160 bytes
		strings.Repeat("ماريا", 16):        true,  // 80 characters, 160 bytes
		strings.Repeat("名", 65):            true,  // 195
		strings.Repeat("名", 66):            false, // 198
		strings.Repeat("ह", 80):            false, // 240
		strings.Repeat(emoji, 48) + "abc":  true,  // 195
		strings.Repeat(emoji, 48) + "abcd": false, // 196
		strings.Repeat(emoji, 80):          false, // 320
		strings.Repeat("\U00020000", 49):   false, // CJK Extension B, 196
	} {
		if _, ok := tenant.ParseShownName(in); ok != valid {
			t.Errorf("ParseShownName(%d bytes, %d characters) = %v, want %v", len(in), len([]rune(in)), ok, valid)
		}
	}
	if got := tenant.ShownNameFor(tenant.Tenant{Metadata: map[string]any{tenant.MetadataKeyShownName: strings.Repeat("名", 80)}}); got != "" {
		t.Errorf("a kept name past the cap reads %q, want none", got)
	}
}
