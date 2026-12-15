package gateway

import "testing"

func phoneTool(name string) Tool {
	return Tool{Name: name + "_p1", UpstreamTool: name, VendorTool: name, App: "phone", Universal: true}
}

// Invariant: a phone line's claim and its release are money: a claim starts a monthly charge in credits and a release
// ends a number that can't be got back, so each is refused until the Card opens it and asked every call
// Category: money
// Attack: a taf claims numbers, or releases a door's number, under a Card that opened only reads or writes
// Refused: both are money, whatever their arguments
func TestAPhoneLinesClaimAndReleaseAreMoney(t *testing.T) {
	for _, name := range []string{"phone_number_claim", "phone_number_release"} {
		for _, args := range []map[string]any{
			{},
			{"country": "CO", "type": "local", "number": "+576015550000"},
			{"number": "+576015550000"},
		} {
			if c, _ := phoneTool(name).CallClass(args); c != ClassMoney {
				t.Errorf("%s %v: %s, want money", name, args, c)
			}
		}
		if w := phoneTool(name).WorstClass(); w != ClassMoney {
			t.Errorf("%s's worst class: %s, want money", name, w)
		}
	}
}

// Invariant: a tool the phone table doesn't list is never a read: a tool tafs cloud's relay adds later is never approved
// automatically
// Category: authority
// Attack: the relay lists a new tool named like a read (phone_number_list) to run it under a read-only Card
// Refused: it's classed by the rules, never read by default
func TestAPhoneToolTheTableDoesntListIsNeverARead(t *testing.T) {
	if c, _ := phoneTool("phone_number_transfer").CallClass(map[string]any{"number": "+576015550000"}); c == ClassRead {
		t.Errorf("an unlisted phone tool read as %s", c)
	}
}
