package tenant

import (
	"os"
	"testing"

	"github.com/kiff/cloud/api/internal/profile"
)

// A shown name and the values a vendor's profile quotes on the owner's Card
// (its vendor, titles and nouns) are both read by people who can't see a
// hidden character, so both refuse the same characters: ParseShownName here,
// plainText in profile. They are two copies of one rule. Every code point of
// planes 0, 1 and 14 is tried, alone and inside a name, in each, so a change to
// one copy that the other doesn't make fails here. Those planes hold every
// control, format, ignorable, separator, joiner and variation selector Unicode
// has; planes 2, 3, 15 and 16 hold only ideographs and private use, which
// neither rule tells apart, and trying them too costs a minute under -race.
func TestAShownNameAndAProfilesQuotedValuesRefuseTheSameCharacters(t *testing.T) {
	raw, err := os.ReadFile("../profile/testdata/valid/stripe-refunds.json")
	if err != nil {
		t.Fatal(err)
	}
	base, err := profile.Parse(raw)
	if err != nil {
		t.Fatalf("the base profile is refused: %v", err)
	}
	quoted := func(s string) bool {
		p := base
		p.Vendor = s
		return p.Validate() == nil
	}
	shown := func(s string) bool {
		_, ok := ParseShownName(s)
		return ok
	}
	differ := 0
	planes := [][2]rune{{0, 0xFFFF}, {0x10000, 0x1FFFF}, {0xE0000, 0xEFFFF}}
	for _, pl := range planes {
		for r := pl[0]; r <= pl[1]; r++ {
			for _, s := range []string{string(r), "a" + string(r) + "b"} {
				if q, n := quoted(s), shown(s); q != n {
					if differ++; differ <= 10 {
						t.Errorf("U+%04X in %q: a profile's vendor takes it %v, a shown name %v", r, s, q, n)
					}
				}
			}
		}
	}
	if differ > 10 {
		t.Errorf("and %d more", differ-10)
	}
}
