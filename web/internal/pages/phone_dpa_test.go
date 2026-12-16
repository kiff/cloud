package pages

import (
	"os"
	"strings"
	"testing"
)

// Annex 4's phone-line row is drawn once in each DPA language, behind the
// switch, and every language says the same facts the served retention line
// does: the 30 days, the last 4 digits, the region of KIFF's phone service,
// us-east-1 for Amazon Web Services' own record, and its 24 months. A line
// takes voicemail alone, so no live voice service is named.
func TestDPAHasThePhoneLineRow(t *testing.T) {
	if len(phoneDPAText) != len(phoneAWSLangs) {
		t.Fatalf("phone_dpa.json has %d languages, want %d", len(phoneDPAText), len(phoneAWSLangs))
	}
	for _, lang := range phoneAWSLangs {
		page := lang + "_dpa.templ"
		if lang == "en" {
			page = "dpa.templ"
		}
		b, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, k := range []string{"Data", "Where", "Contains", "Kept"} {
			w := `<td>{ phoneDPAWords("` + lang + `").` + k + ` }</td>`
			if got := strings.Count(s, w); got != 1 {
				t.Errorf("%s: %d of %s, want 1", page, got, w)
			}
		}
		at := strings.Index(s, `phoneDPAWords("`+lang+`")`)
		if gate := strings.LastIndex(s[:at], "if PhoneLinesForCustomers {"); gate < 0 || strings.Contains(s[gate:at], "}\n") {
			t.Errorf("%s: the phone row isn't inside if PhoneLinesForCustomers", page)
		}
		it, ok := phoneDPAText[lang]
		if !ok {
			t.Errorf("no phone DPA row for %q", lang)
			continue
		}
		if !strings.Contains(it.Where, "eu-west-1") || !strings.Contains(it.Where, "us-east-1") || strings.Contains(it.Where+it.Contains, "Microsoft") {
			t.Errorf("%s: where names eu-west-1 and us-east-1, and no live voice service (a line takes voicemail alone): %q", lang, it.Where)
		}
		if !strings.Contains(it.Contains, "4") {
			t.Errorf("%s: contains keeps only the last 4 digits with the text: %q", lang, it.Contains)
		}
		for _, n := range []string{"30", "24", "us-east-1"} {
			if !strings.Contains(it.Kept, n) {
				t.Errorf("%s: kept says %s: %q", lang, n, it.Kept)
			}
		}
	}
}
