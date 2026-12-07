package words

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// The Cards pages' phone line is in every language /upgrade speaks, in that
// language's own words, naming the tafs app and the Card.
func TestCardPhoneInEveryUpgradeLanguage(t *testing.T) {
	if len(cardPhone) != len(UpgradeLanguages) {
		t.Errorf("%d lines for %d languages", len(cardPhone), len(UpgradeLanguages))
	}
	en := cardPhone["en"]
	for _, tag := range UpgradeLanguages {
		s, ok := cardPhone[tag]
		if !ok {
			t.Errorf("%s: no line", tag)
			continue
		}
		if tag != "en" && s == en {
			t.Errorf("%s: still English", tag)
		}
		if !strings.Contains(s, "tafs") || !strings.Contains(s, "Card") {
			t.Errorf("%s: %q names no tafs app or no Card", tag, s)
		}
	}
	if CardPhone("xx") != en || CardPhone(UpgradeFromHeader("de-AT,de;q=0.9")) != cardPhone["de"] {
		t.Error("CardPhone doesn't follow the /upgrade pick")
	}
}

// Card is masculine in European Portuguese (o Card), as KIFF's API words and
// the apps write it, so no Portuguese line of the web says "uma Card".
func TestPortugueseCardIsMasculineOnTheWeb(t *testing.T) {
	feminine := regexp.MustCompile(`\b(?i:a|da|na|pela|uma|sua|esta|essa|desta|nesta|dessa|nessa|nova) Card\b`)
	// %v writes every line of a language's struct, slices and maps included.
	var lines []string
	for _, tag := range []string{"pt", "pt-BR"} {
		lines = append(lines, cardPhone[tag], cardRoomPhone[tag], fmt.Sprintf("%v", coach[tag]), fmt.Sprintf("%v", upgrade[tag]), fmt.Sprintf("%v", buying[tag]))
	}
	for _, s := range lines {
		if m := feminine.FindString(s); m != "" {
			t.Errorf("a Portuguese line says %q", m)
		}
	}
}

// The refusal changes nothing and leaves no draft in the app, so no line
// sends the person to "finish" a change there: each says nothing was changed
// (English) and none keeps its language's old "finish" verb.
func TestCardPhoneLeavesNothingToFinish(t *testing.T) {
	if !strings.Contains(cardPhone["en"], "nothing was changed") {
		t.Errorf("en: %q doesn't say nothing was changed", cardPhone["en"])
	}
	finish := map[string]string{
		"en": "Finish", "de": "Schließ", "fr": "Terminez", "es": "Termínalo", "it": "Completala",
		"pt": "Conclua", "pt-BR": "Conclua", "nl": "Rond ", "pl": "Dokończ", "ko": "마무리",
		"ja": "完了", "et": "Lõpeta", "lt": "Užbaikite", "lv": "Pabeidz", "cs": "Dokončete",
		"sk": "Dokončite", "sl": "Dokončajte", "hu": "Fejezd be", "ro": "Finalizați", "bg": "Завършете",
		"hr": "Dovršite", "sr": "Dovršite", "tr": "tamamlayın", "az": "tamamlayın", "id": "Selesaikan",
		"vi": "hoàn tất", "th": "ทำให้เสร็จ", "zh": "完成", "ar": "أكمله", "sq": "Përfundojeni",
		"ka": "დაასრულეთ", "hy": "Ավարտեք", "bn": "শেষ করুন", "he": "משלימים", "ca": "Acaba",
		"mk": "Довршете", "mn": "дуусга", "ne": "पूरा गर्नुहोस्", "km": "បញ្ចប់", "lo": "ສຳເລັດ",
		"tk": "tamamlaň", "hi": "पूरा करें", "ur": "مکمل کریں",
	}
	if len(finish) != len(UpgradeLanguages) {
		t.Errorf("%d old verbs for %d languages", len(finish), len(UpgradeLanguages))
	}
	for tag, verb := range finish {
		if strings.Contains(cardPhone[tag], verb) {
			t.Errorf("%s: %q still says %q", tag, cardPhone[tag], verb)
		}
	}
}
