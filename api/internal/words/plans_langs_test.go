package words

import (
	"strings"
	"testing"
	"time"
)

// Every app language has whole plan words of its own: not English's, no {placeholder}
// left, and the tier's name and the renewal date in the downgrade line.
func TestPlanWordsInEveryAppLanguage(t *testing.T) {
	at := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	en := PlanWordsFor("en")
	tags := []string{"de", "fr", "es", "it", "pt", "nl", "pl", "pt-BR", "zh-Hant", "sr-Latn"}
	for tag := range planLangsMore {
		if tag != "pt-BR" && tag != "zh" && tag != "sr" {
			tags = append(tags, tag)
		}
	}
	if len(tags) != 43 {
		t.Fatalf("%d app languages beyond English, want 43", len(tags))
	}
	for _, tag := range tags {
		w := PlanWordsFor(tag)
		lines := []string{w.Line(3000), w.Line(12000), w.NoRollover, w.Upgrade, w.Downgrade("Solo", at), w.BilledBy("google"), w.BilledBy("apple"), w.ManagedBy("google"), w.ManagedBy("apple")}
		for i, s := range lines {
			if s == "" || strings.ContainsAny(s, "{}") {
				t.Errorf("%s: line %d is %q", tag, i, s)
			}
		}
		if w.ManagedBy("google") == en.ManagedBy("google") || w.ManagedBy("apple") == en.ManagedBy("apple") || w.NoRollover == en.NoRollover || w.Line(3000) == en.Line(3000) {
			t.Errorf("%s: reads English", tag)
		}
		for i, s := range []string{w.SoloInApp, w.NotOnSale, w.CancelFirst, w.StoreFirst("google"), w.StoreFirst("apple")} {
			if en := []string{en.SoloInApp, en.NotOnSale, en.CancelFirst, en.StoreFirst("google"), en.StoreFirst("apple")}[i]; s == "" || s == en {
				t.Errorf("%s: checkout refusal %d reads %q", tag, i, s)
			}
		}
		if !strings.Contains(w.StoreFirst("google"), "Google Play") || !strings.Contains(w.StoreFirst("apple"), "Apple") || !strings.Contains(w.NotOnSale, "Solo Plus") {
			t.Errorf("%s: a checkout refusal lost a name", tag)
		}
		if !strings.Contains(w.Downgrade("Solo", at), "Solo") || !strings.Contains(w.BilledBy("google"), "Google Play") || !strings.Contains(w.BilledBy("apple"), "App Store") {
			t.Errorf("%s: a name is missing", tag)
		}
		if strings.Contains(w.Downgrade("Solo", at), " Jan ") && tag != "id" { // Indonesian writes "Jan" too
			t.Errorf("%s: the date is in English: %q", tag, w.Downgrade("Solo", at))
		}
	}
	for tag, want := range map[string]string{"de": "12.000 Credits im Monat", "fr": "12 000 crédits par mois", "es": "3000 créditos al mes", "pl": "3000 kredytów miesięcznie", "ja": "毎月3,000クレジット", "bn": "মাসে ৩,০০০ ক্রেডিট"} {
		if got := PlanWordsFor(tag).Line(map[bool]int64{true: 12000, false: 3000}[strings.HasPrefix(want, "12")]); got != want {
			t.Errorf("%s: line %q, want %q", tag, got, want)
		}
	}
	if got := PlanWordsFor("ja").Downgrade("Solo", at); !strings.Contains(got, "2027年1月2日") {
		t.Errorf("ja date: %q", got)
	}
}
