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
		lines := []string{w.Line(3000), w.Line(12000), w.NoRollover, w.Upgrade, w.Downgrade("Solo", at), w.BilledBy("google"), w.BilledBy("apple")}
		for i, s := range lines {
			if s == "" || strings.ContainsAny(s, "{}") {
				t.Errorf("%s: line %d is %q", tag, i, s)
			}
		}
		if w.NoRollover == en.NoRollover || w.Line(3000) == en.Line(3000) {
			t.Errorf("%s: reads English", tag)
		}
		if !strings.Contains(w.Downgrade("Solo", at), "Solo") || !strings.Contains(w.BilledBy("google"), "Google Play") || !strings.Contains(w.BilledBy("apple"), "App Store") {
			t.Errorf("%s: a name is missing", tag)
		}
		// Until an app on the store can change a tier: managed in the store's own subscriptions, in the language's own words.
		for _, store := range []string{"google", "apple"} {
			if m := w.ManagedBy(store); m == "" || strings.ContainsAny(m, "{}") || m == en.ManagedBy(store) || m == w.BilledBy(store) {
				t.Errorf("%s: ManagedBy(%s) is %q", tag, store, m)
			}
		}
		if !strings.Contains(w.ManagedBy("google"), "Google Play") || !strings.Contains(w.ManagedBy("apple"), "App") {
			t.Errorf("%s: ManagedBy names no store", tag)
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
