package contract

import "slices"

// PracticeKnown are how KIFF knows which vendor call a practice run's read makes,
// as the tool's reviewed row says: "stated", the tool's own page names the call;
// "matched", its description and inputs fit one call of the vendor's and no other;
// "seen", it was made once on a test account of ours and nothing there changed.
// The gateway says it on the call it asks KIFF to decide (practice), and KIFF keeps
// it on the decision.
var PracticeKnown = []string{"stated", "matched", "seen"}

// ValidPractice says whether s is one of PracticeKnown.
func ValidPractice(s string) bool { return slices.Contains(PracticeKnown, s) }
