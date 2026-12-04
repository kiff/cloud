package words

import (
	"reflect"
	"strings"
	"testing"
)

// Every language /upgrade speaks has every line, with the placeholders
// English's has, and its own words for the page.
func TestEveryUpgradeLanguageHasEveryLine(t *testing.T) {
	if len(UpgradeLanguages) != 43 || len(upgrade) != 43 {
		t.Fatalf("languages: %d listed, %d with lines; want 43", len(UpgradeLanguages), len(upgrade))
	}
	en := UpgradeIn("en")
	holders := map[string][]string{
		"SignedInF": {"{name}"}, "ChooseF": {"{plan}"}, "PaidTitleF": {"{plan}"},
		"CompanyPriceF": {"{price}", "{credits}", "{credit_price}"}, "PaidBodyF": {"{credits}", "{date}"},
		"PackPaidF": {"{credits}"}, "PerThousandF": {"{price}", "{n}"}, "ChangeChargeF": {"{amount}"},
	}
	for _, tag := range UpgradeLanguages {
		u, ok := upgrade[tag]
		if !ok {
			t.Errorf("%s: listed with no lines", tag)
			continue
		}
		v := reflect.ValueOf(u)
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			s := v.Field(i).String()
			if strings.TrimSpace(s) == "" {
				t.Errorf("%s: %s is empty", tag, f.Name)
			}
			for _, h := range holders[f.Name] {
				if !strings.Contains(s, h) {
					t.Errorf("%s: %s %q has no %s", tag, f.Name, s, h)
				}
			}
		}
		if UpgradeTag(tag) != tag {
			t.Errorf("UpgradeTag(%q) = %q", tag, UpgradeTag(tag))
		}
		if tag != "en" && (u.Heading == en.Heading || u.Choose("Solo") == en.Choose("Solo") || u.OpenTafs == en.OpenTafs) {
			t.Errorf("%s: a line is still English (%q)", tag, u.Heading)
		}
	}
}

func TestUpgradeTagsAndHeader(t *testing.T) {
	for tag, want := range map[string]string{
		"de": "de", "DE": "de", "zh-Hant": "zh", "sr-Latn": "sr", "pt-BR": "pt-BR", "pt_br": "pt-BR", "pt": "pt",
		"en-GB": "", "xx": "", "": "", "zh-Hans": "", "../de": "", "de\n": "de",
	} {
		if got := UpgradeTag(tag); got != want {
			t.Errorf("UpgradeTag(%q) = %q, want %q", tag, got, want)
		}
	}
	for header, want := range map[string]string{
		"ja-JP,ja;q=0.9,en;q=0.5": "ja", "pt-BR,pt;q=0.9": "pt-BR", "pt-PT": "pt", "zh-TW": "zh", "zh-CN,en;q=0.4": "en",
		"sr-Cyrl,de;q=0.5": "de", "xx,yy": "en", "": "en", "ko;q=0,fr;q=0.1": "fr", "de;q=2,it;q=0.9": "it",
	} {
		if got := UpgradeFromHeader(header); got != want {
			t.Errorf("UpgradeFromHeader(%q) = %q, want %q", header, got, want)
		}
	}
}

// Numbers read as KIFF's own plan lines write them in each language.
func TestUpgradeNumbers(t *testing.T) {
	for _, c := range []struct {
		lang string
		n    int64
		want string
	}{
		{"en", 1500, "1,500"}, {"en", 500, "500"}, {"de", 12000, "12.000"}, {"fr", 3000, "3 000"},
		{"es", 5000, "5000"}, {"es", 12000, "12.000"}, {"bn", 1500, "১,৫০০"}, {"ja", 1000, "1,000"},
	} {
		if got := UpgradeIn(c.lang).Number(c.n); got != c.want {
			t.Errorf("%s %d = %q, want %q", c.lang, c.n, got, c.want)
		}
	}
	if got := UpgradeIn("de").PackPaid(1500); got != "1.500 Credits hinzugefügt. Pakete verfallen nie." {
		t.Errorf("de pack paid: %q", got)
	}
	if got := UpgradeIn("en").PerThousand("€24.98"); got != "€24.98 per 1,000 credits" {
		t.Errorf("en per thousand: %q", got)
	}
	if got := UpgradeIn("de").PerThousand("12,49 €"); got != "12,49 € je 1.000 Credits" {
		t.Errorf("de per thousand: %q", got)
	}
	if got := UpgradeIn("tr").PerThousand("12,49 €"); got != "1.000 kredi başına 12,49 €" {
		t.Errorf("tr per thousand: %q", got)
	}
	if got := UpgradeIn("xx").Heading; got != UpgradeIn("en").Heading {
		t.Errorf("unknown language: %q", got)
	}
}
