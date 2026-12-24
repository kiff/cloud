package words

import "strings"

// BoughtEmail is the lines of the email that tells an account a purchase was made by its Card alone. English is the source;
// BoughtEmails holds the other languages, and one with no entry reads English whole.
type BoughtEmail struct {
	// Subject and Body say {amount}, {shop} and, in Body, {agent}.
	Subject, Body string
	// Test is said of a purchase on test money.
	Test string
	// Stop is what the button does, and StopButton its label.
	Stop, StopButton string
	// Start is how it buys by itself again.
	Start string
}

var boughtEmailEN = BoughtEmail{
	Subject:    "Bought without asking: {amount} at {shop}",
	Body:       "{agent} paid {amount} at {shop} without asking you, as its Card allows.",
	Test:       "This was test money: nobody was charged.",
	Stop:       "You can have it ask you before every purchase, from now on.",
	StopButton: "Ask me every time",
	Start:      "To let it buy without asking again, sign its Card again.",
}

// BoughtEmails are the other languages' lines, by primary language tag.
var BoughtEmails = map[string]BoughtEmail{}

// BoughtEmailFor is the lines in lang and the language they're in: English for one that has none.
func BoughtEmailFor(lang Lang) (BoughtEmail, Lang) {
	if e, ok := BoughtEmails[string(lang)]; ok {
		return e, lang
	}
	return boughtEmailEN, EN
}

// Said is line with what was bought in it. Each value is written as a name from outside is: a shop or an agent called
// "{amount}" fills nothing.
func (BoughtEmail) Said(line, agent, amount, shop string) string {
	return strings.NewReplacer("{agent}", agent, "{amount}", amount, "{shop}", shop).Replace(line)
}
