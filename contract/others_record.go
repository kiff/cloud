package contract

import (
	"slices"
	"strings"
)

// A look can answer somebody else's record: an employee's pay, their id numbers, their bank or their health. That person never
// met the agent, so the look starts closed. It asks, until its owner opens it on their Card by a line that says what it reads;
// then it runs like any look. KIFF's reviewed row of the tool says so (kind others_record), from what the vendor's answer
// carries, and never a word in a name.

// ClassArgAbout is the argument that a call's class goes with (ParamClassArgs), and that an opening of such a look names:
// what the answer is about, whole (AboutValue). KIFF derives it from the row, and never reads it from a call.
const ClassArgAbout = "about"

// Abouts are what such an answer can be about, in the one order they're written and said in.
func Abouts() []string { return []string{"pay", "ids", "bank", "health", AboutPayer} }

// AboutPayer is who paid a payment: their name, contact details, and their card's brand, last four digits and expiry date. It's
// said in a sentence of its own, so it's never one of several.
const AboutPayer = "payer"

// AboutValue is words as an opening and a call name them, in Abouts' order, and "" for none, one twice, or one that isn't
// there. An opening holds for the same words and no others: one signed for pay never opens an answer with health in it.
func AboutValue(words []string) string {
	var out []string
	for _, a := range Abouts() {
		if slices.Contains(words, a) {
			out = append(out, a)
		}
	}
	if len(out) != len(words) || len(out) > 1 && slices.Contains(out, AboutPayer) {
		return ""
	}
	return strings.Join(out, " ")
}

// AboutWords are the words of v, or none where v isn't what AboutValue writes.
func AboutWords(v string) []string {
	if words := strings.Fields(v); v != "" && AboutValue(words) == v {
		return words
	}
	return nil
}
