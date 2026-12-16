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
		// A line takes voicemail alone: Connect records it and Transcribe writes it down. No live voice is passed on.
		for _, part := range []string{it.USOn, it.Purpose} {
			for _, name := range []string{"Amazon Connect", "Amazon Transcribe"} {
				if !strings.Contains(part, name) {
					t.Errorf("%s: %q doesn't name %s", lang, part, name)
				}
			}
		}
		for _, part := range []string{it.USOn, it.Purpose, it.Data} {
			for _, name := range []string{"Chime", "Microsoft"} {
				if strings.Contains(part, name) {
					t.Errorf("%s: %q names %s, which isn't on a voicemail's path", lang, part, name)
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

// Each language's sentence while the switch is off is the one the pages carry
// today, word for word, so phone_aws.json can't change live legal text with
// no test failing.
func TestAWSRegionSentenceWhileOffIsTodays(t *testing.T) {
	today := map[string]string{
		"en": "The only thing in the United States (us-east-1) is the certificates CloudFront requires there, which hold no customer data",
		"de": "In den Vereinigten Staaten (us-east-1) liegen nur die Zertifikate, die CloudFront dort verlangt; sie enthalten keine Kundendaten",
		"es": "Lo único que hay en Estados Unidos (us-east-1) son los certificados que CloudFront exige allí, que no contienen datos de clientes",
		"fr": "La seule chose située aux États-Unis (us-east-1), ce sont les certificats que CloudFront exige là-bas, et ils ne contiennent aucune donnée de client",
		"it": "L'unica cosa negli Stati Uniti (us-east-1) sono i certificati che CloudFront richiede lì, che non contengono dati dei clienti",
		"nl": "Het enige in de Verenigde Staten (us-east-1) zijn de certificaten die CloudFront daar vereist; die bevatten geen klantgegevens",
		"pl": "Jedyne, co znajduje się w Stanach Zjednoczonych (us-east-1), to certyfikaty, których CloudFront tam wymaga i które nie zawierają danych klientów",
		"pt": "A única coisa nos Estados Unidos (us-east-1) são os certificados que o CloudFront exige nessa região, que não contêm dados de clientes",
	}
	for _, lang := range phoneAWSLangs {
		if got := phoneAWSText[lang].USOff; got != today[lang] {
			t.Errorf("%s: us_off is %q, want today's %q", lang, got, today[lang])
		}
	}
}

// Microsoft's speech row draws the phone line's words once on each page, in
// its own language, and nothing while phone lines are off.
func TestAzureSpeechRowsHaveThePhoneLine(t *testing.T) {
	for _, lang := range phoneAWSLangs {
		pre := lang + "_"
		if lang == "en" {
			pre = ""
		}
		for page, n := range map[string]int{pre + "subprocessors.templ": 2, pre + "dpa.templ": 1} {
			b, err := os.ReadFile(page)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(b), `phoneAzureWords("`+lang+`")`); got != n {
				t.Errorf("%s: %d phone lines on Microsoft's row, want %d", page, got, n)
			}
		}
		it, ok := phoneAzureText[lang]
		if !ok || !strings.Contains(it.Purpose, "Amazon Web Services") {
			t.Errorf("%s: Microsoft's phone line names where the call comes from", lang)
		}
		if !PhoneLinesForCustomers && phoneAzureWords(lang) != (phoneAzureItem{}) {
			t.Errorf("%s: phone words drawn while off", lang)
		}
		// Offered to customers but voicemail alone: Microsoft's row still says nothing of phone lines.
		saved, live := PhoneLinesForCustomers, PhoneLiveCalls
		PhoneLinesForCustomers, PhoneLiveCalls = true, false
		if phoneAzureWords(lang) != (phoneAzureItem{}) {
			t.Errorf("%s: Microsoft's row names phone lines while they take voicemail alone", lang)
		}
		PhoneLinesForCustomers, PhoneLiveCalls = saved, live
	}
}
