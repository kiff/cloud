package contract

import "strings"

// The two tools of a taf's phone line (docs/phone-holds.md), which KIFF
// connects with no new signature once the account's first consent gave Coach
// its tools. They're apart from Coach's list (coach.json), where nothing moves
// money: a claim does, and a release ends what was paid for. Connecting them
// allows nothing. KIFF refuses both until the taf's person has signed a Card
// that names the number, and that one signature is the only one.
//
// Each is connected exactly as it's written here and nowhere but at tafs
// cloud's phone address (PhoneAddress), so a request brings nothing of its
// own. A tool goes on it only by a pull request to this file with the Security
// read.

// PhoneTool is one of them, with the arguments KIFF reads of a call.
type PhoneTool struct {
	Name                      string
	OperationArg, ResourceArg string
	AmountArg, AmountUnit     string // the month's credits
}

var phoneTools = []PhoneTool{
	{Name: "phone_number_claim", OperationArg: "op", ResourceArg: "number", AmountArg: "credits", AmountUnit: "credits"},
	{Name: "phone_number_release", OperationArg: "op", ResourceArg: "number"},
}

// PhoneApp is the app KIFF's reviewed table holds the two tools under
// (classes/phone.json), where both are money.
const PhoneApp = "phone"

// PhoneListed is the phone line's tool named name, if it's one of the two.
func PhoneListed(name string) (PhoneTool, bool) {
	for _, t := range phoneTools {
		if t.Name == name {
			return t, true
		}
	}
	return PhoneTool{}, false
}

// Where tafs cloud serves Coach's tools and the phone line's, on one host.
const (
	coachPath = "/v1/mcp"
	phonePath = "/v1/doors/phone/mcp"
)

// PhoneAddress is where the phone line's tools are, for an account whose Coach
// tools are at coach: the same host, at the phone's own path. false where coach
// isn't tafs cloud's address for them.
func PhoneAddress(coach string) (string, bool) {
	host, ok := strings.CutSuffix(coach, coachPath)
	if !ok || host == "" {
		return "", false
	}
	return host + phonePath, true
}
