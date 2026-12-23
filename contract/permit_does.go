package contract

import "encoding/json"

// PermitDoes is the claim, in an execution permit's authorization detail, that
// says what KIFF decided the call does: DoesLook, DoesPlain, DoesChange or DoesHandOver. It isn't how
// strictly the call was decided, nor whether its person was asked: a mail they
// agreed to have read still holds what somebody else wrote. KIFF signs it, and a
// relay goes by it, never by what a tool was the day it was connected.
const (
	PermitDoes = "does"

	DoesLook   = "look"
	DoesChange = "change"
	// DoesPlain is a change that reaches nobody and lets nobody in, by what the call
	// itself sends (an event with no guest). It ran without its person being asked
	// for what comes back, so its answer is held as a look's is: any way in that it
	// holds is left out.
	DoesPlain = "plain"
	// DoesHandOver is a call whose answer hands out access (a link, a code), which
	// KIFF let through as one: its person said yes to it. Its answer goes to the taf
	// whole. No other word lets a way in through.
	DoesHandOver = "hand_over"
)

// PermitLooks says whether a permit's call is to be treated as a look: whatever
// KIFF didn't sign as a change is, a permit that doesn't say and a word unknown
// here included, since a look's answer is the one held to more.
func PermitLooks(does string) bool { return does != DoesChange }

// PermitHandsOver says whether the answer to a permit's call goes to the taf with
// the ways in it holds: on KIFF's own word alone, and never a word unknown here.
func PermitHandsOver(does string) bool { return does == DoesHandOver }

// PermitVector is one case both sides test: the claim KIFF signs, and how a relay
// treats it.
type PermitVector struct {
	ID    string `json:"id"`
	Does  string `json:"does"`
	Looks bool   `json:"looks"`
	// HandsOver: its answer is passed on whole (PermitHandsOver).
	HandsOver bool `json:"hands_over"`
}

// PermitVectors is the permit cases.
func PermitVectors() ([]PermitVector, error) {
	b, err := vectorFiles.ReadFile("testdata/permits.json")
	if err != nil {
		return nil, err
	}
	var out []PermitVector
	return out, json.Unmarshal(b, &out)
}
