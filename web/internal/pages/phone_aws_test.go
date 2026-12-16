package pages

import (
	"os"
	"strings"
	"testing"
)

var phoneAWSLangs = []string{"en", "de", "es", "fr", "it", "nl", "pl", "pt"}

// AWS's row on /subprocessors and in the DPA draws the phone line's words in
// its own language, once each, and every language has every part, so the
// switch can't turn on with a row left saying only CloudFront is in the
// United States.
func TestAWSRowsHaveThePhoneLine(t *testing.T) {
	if len(phoneAWSText) != len(phoneAWSLangs) {
		t.Fatalf("phone_aws.json has %d languages, want %d", len(phoneAWSText), len(phoneAWSLangs))
	}
	for _, lang := range phoneAWSLangs {
		pre := lang + "_"
		if lang == "en" {
			pre = ""
		}
		for page, want := range map[string]map[string]int{
			pre + "subprocessors.templ": {`phoneAWSWords("` + lang + `").Purpose }</td>`: 1, `phoneAWSWords("` + lang + `").Data }</td>`: 1, `{ awsUSWords("` + lang + `") }</td>`: 1},
			pre + "dpa.templ":           {`phoneAWSWords("` + lang + `").Purpose }</td>`: 1, `{ awsUSWords("` + lang + `") }</td>`: 1},
		} {
			b, err := os.ReadFile(page)
			if err != nil {
				t.Fatal(err)
			}
			for w, n := range want {
				if got := strings.Count(string(b), w); got != n {
					t.Errorf("%s: %d of %s, want %d", page, got, w, n)
				}
			}
		}
		it, ok := phoneAWSText[lang]
		if !ok {
			t.Errorf("no phone AWS words for %q", lang)
			continue
		}
		if !strings.Contains(it.USOff, "CloudFront") || !strings.Contains(it.USOn, "CloudFront") {
			t.Errorf("%s: both region sentences keep CloudFront's certificates", lang)
		}
		for _, part := range []string{it.USOn, it.Purpose} {
			for _, name := range []string{"Amazon Connect", "Amazon Nova Sonic", "Amazon Transcribe"} {
				if !strings.Contains(part, name) {
					t.Errorf("%s: %q doesn't name %s", lang, part, name)
				}
			}
		}
		if !strings.Contains(it.Data, "24") || !strings.Contains(it.USOn, "us-east-1") {
			t.Errorf("%s: the data names Connect's 24 months and the region us-east-1", lang)
		}
	}
}

// While phone lines are off, the rows say what they said before.
func TestAWSRowsUnchangedWhileThePhoneLineIsOff(t *testing.T) {
	if PhoneLinesForCustomers {
		t.Skip("phone lines are on")
	}
	for _, lang := range phoneAWSLangs {
		if phoneAWSWords(lang) != (phoneAWSItem{}) {
			t.Errorf("%s: phone words drawn while off", lang)
		}
		if awsUSWords(lang) != phoneAWSText[lang].USOff {
			t.Errorf("%s: region sentence changed while off", lang)
		}
	}
}
