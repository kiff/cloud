package cardwords

import (
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// The two tools of a taf's phone line (contract.PhoneListed).
const (
	PhoneClaim   = "phone_number_claim"
	PhoneRelease = "phone_number_release"
)

// PhoneNoticeVersion is which words of the callers' notice (Cards.PhoneNotice)
// a Card that can claim a number is signed under. New words are a new version,
// and a draft kept under another is read again, never signed over words its
// person didn't see.
const PhoneNoticeVersion = 2

// phoneLines are the lines of g, a grant of a phone line's tool on c: what a
// claim or a release of its one number is, in place of the tool's name and its
// figures, and under every grant that can claim one, whatever else it says,
// what callers must be told. ok is false where the Card isn't the one those
// words are true of, a claim that would ask again after its yes among them, and
// the grant is then said as any other is.
func phoneLines(c Card, g Grant, w *words.Words) (line, notice string, ok bool) {
	number := ""
	if r := g.Resources; r != nil && r.Parameter == "number" && len(r.Values) == 1 {
		number = Escaped(r.Values[0])
	}
	switch strings.ToLower(g.Action) {
	case PhoneClaim:
		notice = w.PhoneNotice
		if len(g.PerAction) != 1 || !strings.EqualFold(sumParameter(g.PerAction[0].Quantity), "credits") || !g.Runs || !claimsOnce(c) {
			return "", notice, false
		}
		line = w.PhoneClaim(number, w.Count(g.PerAction[0].Max))
	case PhoneRelease:
		if !eachCallAsks(c, g.Action) && !g.EveryCallAsks {
			return "", "", false
		}
		line = w.PhoneRelease(number)
	}
	return line, notice, line != "" && number != ""
}

// phoneName is the name of the one tool a line is about, a phone line's in the
// reader's own words: KIFF knows the two, and nobody else names them.
func phoneName(l cardlines.Line, w *words.Words) string {
	if l.Tool != "" && len(l.Actions) == 1 {
		if name := phoneTool(l.Actions[0], w); name != "" {
			return name
		}
	}
	return l.Tool
}

// phoneTool is the name of one of the two tools of a phone line, or "".
func phoneTool(action string, w *words.Words) string {
	switch strings.ToLower(action) {
	case PhoneClaim:
		return w.PhoneClaimName
	case PhoneRelease:
		return w.PhoneReleaseName
	}
	return ""
}

// claimsOnce is whether c allows one call in its whole life, and asks past it.
func claimsOnce(c Card) bool {
	return c.OnExceed == mandate.OnExceedOwner && slices.ContainsFunc(c.Aggregates, func(a Aggregate) bool {
		return a.allCalls() && !IsSum(a.Quantity) && a.Limit == 1 && a.Window == string(mandate.WindowLifetime) && !a.Room
	})
}
