package words

import "strings"

// billingChangeKeys are the lines every language of the billing change email has (billingChangeLines).
var billingChangeKeys = []string{
	"BillingRaiseSubject", "BillingRaise", "BillingRaiseWeb", "BillingRaiseNotExpected",
	"BillingVoiceSubject", "BillingVoice", "BillingVoiceWeb", "BillingVoiceNotExpected",
	"BillingPlanUsage", "BillingWhy",
}

// BillingChange is the billing change email's words in one language: to everyone who manages billing on the account,
// when the spend limit is raised or voice calls are let into it. Lowering it or turning voice off sends nothing.
type BillingChange struct {
	// Lang is the language the lines are in, for the email around them (AccountNotice).
	Lang  Lang
	lines map[string]string
}

// BillingChangeLangFor is the language of a billing change email: the person's, when it has the account notices' lines
// (NoticeLangFor) and this email's too, else English entirely, so the email is never English around another language's
// lines or the other way round.
func BillingChangeLangFor(l Lang) Lang {
	n := NoticeLangFor(l)
	if _, ok := billingChangeLinesOf(n); ok {
		return n
	}
	return EN
}

// OfBillingChange is the billing change email's words for a person whose language is l (BillingChangeLangFor).
func OfBillingChange(l Lang) BillingChange {
	n := BillingChangeLangFor(l)
	lines, _ := billingChangeLinesOf(n)
	return BillingChange{Lang: n, lines: lines}
}

func billingChangeLinesOf(l Lang) (map[string]string, bool) {
	if lines, ok := billingChangeLines[string(l)]; ok {
		return lines, true
	}
	primary, _, _ := strings.Cut(string(l), "-")
	lines, ok := billingChangeLines[strings.ToLower(primary)]
	return lines, ok
}

// RaiseSubject is the raise email's subject.
func (b BillingChange) RaiseSubject() string { return b.lines["BillingRaiseSubject"] }

// Raise says who raised the limit from what to what, and from which device; via empty is the web.
func (b BillingChange) Raise(who, from, to, via string) string {
	if strings.TrimSpace(via) == "" {
		return fill(b.lines["BillingRaiseWeb"], []string{who, from, to})
	}
	return fill(b.lines["BillingRaise"], []string{who, from, to, via})
}

// RaiseNotExpected is what a reader who didn't expect the raise can do: ask who raised it. It offers no undo, since
// nobody can lower the limit.
func (b BillingChange) RaiseNotExpected(who string) string {
	return fill(b.lines["BillingRaiseNotExpected"], []string{who})
}

// VoiceSubject is the voice email's subject.
func (b BillingChange) VoiceSubject() string { return b.lines["BillingVoiceSubject"] }

// Voice says who let voice calls into the limit, what the limit is, and from which device; via empty is the web.
func (b BillingChange) Voice(who, limit, via string) string {
	if strings.TrimSpace(via) == "" {
		return fill(b.lines["BillingVoiceWeb"], []string{who, limit})
	}
	return fill(b.lines["BillingVoice"], []string{who, limit, via})
}

// VoiceNotExpected is what a reader who didn't expect it can do: turn it back off in Plan & usage, which every reader
// may (each manages billing).
func (b BillingChange) VoiceNotExpected() string { return b.lines["BillingVoiceNotExpected"] }

// PlanUsage is the name of the page the voice email links to, as its button.
func (b BillingChange) PlanUsage() string { return b.lines["BillingPlanUsage"] }

// Why is why the reader gets it: they manage billing on the account.
func (b BillingChange) Why() string { return b.lines["BillingWhy"] }
