package words

import (
	"reflect"
	"strings"
	"testing"
)

// Every language of the billing change email has each of its lines, with exactly the values that line is written
// from, and its voice email's undo names the page its button opens.
func TestTheBillingChangeEmailHasEveryLineInEveryLanguage(t *testing.T) {
	want := map[string][]string{
		"BillingRaiseSubject": nil, "BillingRaise": {"{0}", "{1}", "{2}", "{3}"},
		"BillingRaiseWeb": {"{0}", "{1}", "{2}"}, "BillingRaiseNotExpected": {"{0}"},
		"BillingVoiceSubject": nil, "BillingVoice": {"{0}", "{1}", "{2}"}, "BillingVoiceWeb": {"{0}", "{1}"},
		"BillingVoiceNotExpected": nil, "BillingPlanUsage": nil, "BillingWhy": nil,
	}
	if len(want) != len(billingChangeKeys) {
		t.Fatalf("the keys: %v", billingChangeKeys)
	}
	if len(billingChangeLines) < 47 {
		t.Fatalf("%d languages", len(billingChangeLines))
	}
	for lang, lines := range billingChangeLines {
		if len(lines) != len(billingChangeKeys) {
			t.Errorf("%s: %d lines", lang, len(lines))
		}
		for _, k := range billingChangeKeys {
			line := lines[k]
			if strings.TrimSpace(line) == "" {
				t.Errorf("%s: no %s", lang, k)
				continue
			}
			if got := placeholders(line); !reflect.DeepEqual(got, want[k]) {
				t.Errorf("%s %s: %v, want %v", lang, k, got, want[k])
			}
		}
		if !strings.Contains(lines["BillingVoiceNotExpected"], lines["BillingPlanUsage"]) {
			t.Errorf("%s: the voice email's undo doesn't name %q", lang, lines["BillingPlanUsage"])
		}
	}
}

// English reads as written, a language with the notices and this email's lines reads its own, and any other reads
// English entirely, its lines and the email around them alike.
func TestTheBillingChangeEmailsLanguage(t *testing.T) {
	en := OfBillingChange(EN)
	if got := en.Raise("ben@acme.example", "€50.00", "€100.00", "Ben's iPhone"); got != "ben@acme.example raised the monthly spend limit from €50.00 to €100.00, from Ben's iPhone." {
		t.Fatal(got)
	}
	if got := en.Raise("ben@acme.example", "€50.00", "€100.00", " "); got != "ben@acme.example raised the monthly spend limit from €50.00 to €100.00, from the web." {
		t.Fatal(got)
	}
	if got := en.Voice("ben@acme.example", "€100.00", ""); got != "ben@acme.example let voice calls use the monthly spend limit of €100.00 once the credits run out, from the web." {
		t.Fatal(got)
	}
	if got := en.RaiseNotExpected("ben@acme.example"); got != "If you didn't expect this, ask ben@acme.example about it." {
		t.Fatal(got)
	}
	// A value is put in as it is, never read as another line's place.
	if got := en.Raise("{1}", "a", "b", "{0}"); got != "{1} raised the monthly spend limit from a to b, from {0}." {
		t.Fatal(got)
	}
	if fr := OfBillingChange(FR); fr.Lang != FR || !strings.HasPrefix(fr.RaiseSubject(), "Le plafond") {
		t.Fatalf("fr: %+v", fr)
	}
	if x := OfBillingChange(Lang("xx")); x.Lang != EN || x.Why() != en.Why() {
		t.Fatalf("an unknown language: %+v", x)
	}
	for tag := range billingChangeLines {
		if l := BillingChangeLangFor(Lang(tag)); l != Lang(tag) && NoticeLangFor(Lang(tag)) == Lang(tag) {
			t.Errorf("%s has its notices and this email's lines but reads %s", tag, l)
		}
	}
}
