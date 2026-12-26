package contract

import "testing"

// The two tools of a phone line, by name: a third one is a change somebody reads for Security, as this test is.
func TestAPhoneLineHasTwoToolsAndTheyArentCoachs(t *testing.T) {
	if len(phoneTools) != 2 || phoneTools[0].Name != "phone_number_claim" || phoneTools[1].Name != "phone_number_release" {
		t.Fatalf("the phone line's tools: %v", phoneTools)
	}
	for _, p := range phoneTools {
		if p.ResourceArg != "number" || p.OperationArg == "" {
			t.Errorf("%s: KIFF reads no number of its calls", p.Name)
		}
		if _, ok := CoachListed(p.Name); ok {
			t.Errorf("%s is on Coach's list, where nothing moves money", p.Name)
		}
	}
	if claim, _ := PhoneListed("phone_number_claim"); claim.AmountArg != "credits" || claim.AmountUnit != "credits" {
		t.Errorf("a claim's credits aren't read: %+v", claim)
	}
	for coach, want := range map[string]string{
		"https://cloud.example/v1/mcp":     "https://cloud.example/v1/doors/phone/mcp",
		"https://cloud.example/v1/mcp/":    "",
		"https://cloud.example/v1/mcp?x=1": "",
		"https://cloud.example":            "",
		"/v1/mcp":                          "",
		"":                                 "",
	} {
		if at, ok := PhoneAddress(coach); at != want || ok != (want != "") {
			t.Errorf("%q: %q %v", coach, at, ok)
		}
	}
}
