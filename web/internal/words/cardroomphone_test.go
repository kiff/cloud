package words

import (
	"strings"
	"testing"
)

// The extra-room form's phone line is in every language /upgrade speaks, in
// that language's own words, names the tafs app and the Card, and isn't the
// other Card forms' line: the apps give extra room only for a held call.
func TestCardRoomPhoneInEveryUpgradeLanguage(t *testing.T) {
	if len(cardRoomPhone) != len(UpgradeLanguages) {
		t.Errorf("%d lines for %d languages", len(cardRoomPhone), len(UpgradeLanguages))
	}
	en := cardRoomPhone["en"]
	for _, phrase := range []string{"nothing was changed", "holds a call", "offers extra room"} {
		if !strings.Contains(en, phrase) {
			t.Errorf("en: %q doesn't say %q", en, phrase)
		}
	}
	for _, tag := range UpgradeLanguages {
		s, ok := cardRoomPhone[tag]
		if !ok {
			t.Errorf("%s: no line", tag)
			continue
		}
		if tag != "en" && s == en {
			t.Errorf("%s: still English", tag)
		}
		if s == cardPhone[tag] {
			t.Errorf("%s: the other Card forms' line", tag)
		}
		if !strings.Contains(s, "tafs") || !strings.Contains(s, "Card") {
			t.Errorf("%s: %q names no tafs app or no Card", tag, s)
		}
	}
	if CardRoomPhone("xx") != en || CardRoomPhone(UpgradeFromHeader("ar-EG,ar;q=0.9")) != cardRoomPhone["ar"] {
		t.Error("CardRoomPhone doesn't follow the /upgrade pick")
	}
}
