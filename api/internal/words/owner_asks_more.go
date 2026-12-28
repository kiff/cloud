package words

import (
	"unicode"
	"unicode/utf8"
)

// A language beyond the eight takes English's Words and lays its own lines
// over them (emailWordsFor). Its owner-ask reasons (OwnerAsks), the "did this
// happen" reason (WhyProbation) and the invoice asks are laid over here, and
// only when they are whole: a held reason is never English in one code and
// the language in the next. The lines are in owner_asks_more_lines.go.

// OwnerAskLines are one language's owner-ask lines.
type OwnerAskLines struct {
	// Asks are the reasons by code, in the clause form the eight use (lower
	// case, no final stop). OwnerAskOther takes OwnerAskEachCall's line, and
	// OwnerAskUnknownMoney and OwnerAskRunRecord the language's own held line
	// (HeldUnknownMoney, HeldRunRecord) with its first letter lowered.
	Asks map[string]string
	// WhyProbation is the reason a call asks "did this happen?".
	WhyProbation string
	// The invoice asks, with indexed verbs: FinaliseNumber is %[1]s the
	// number, %[2]s the client, %[3]s the amount; Finalise %[1]s the client,
	// %[2]s the amount. SendNumber and Send add the recipients last. Subject
	// and Message take one %s.
	FinaliseNumber, Finalise, SendNumber, Send, Subject, Message, NoMessage string
}

// setOwnerAsks lays lang's owner-ask lines over w when they are whole, and
// reports whether it did. English's own map is never changed.
func setOwnerAsks(w *Words, lang string) bool {
	l, ok := ownerAsksMore[lang]
	if !ok {
		return false
	}
	asks, ok := ownerAsksOf(l, w)
	if !ok || l.WhyProbation == "" || l.FinaliseNumber == "" || l.Finalise == "" || l.SendNumber == "" || l.Send == "" ||
		l.Subject == "" || l.Message == "" || l.NoMessage == "" {
		return false
	}
	w.OwnerAsks = asks
	w.WhyProbation = l.WhyProbation
	w.InvoiceFinaliseAsk = func(v map[string]string) string { return invoiceFinalise(v, l.FinaliseNumber, l.Finalise) }
	w.InvoiceSendAsk = func(v map[string]string) string {
		return invoiceSend(v, l.SendNumber, l.Send, l.Subject, l.Message, l.NoMessage)
	}
	return true
}

// ownerAsksOf is a line for every code English has, from l and w's own held
// lines, or false when one is missing.
func ownerAsksOf(l OwnerAskLines, w *Words) (map[string]string, bool) {
	held := map[string]string{OwnerAskUnknownMoney: w.HeldUnknownMoney, OwnerAskRunRecord: w.HeldRunRecord}
	english := map[string]string{OwnerAskUnknownMoney: en.HeldUnknownMoney, OwnerAskRunRecord: en.HeldRunRecord}
	asks := make(map[string]string, len(en.OwnerAsks))
	for code := range en.OwnerAsks {
		line := l.Asks[code]
		switch {
		case line != "":
		case code == OwnerAskOther:
			line = l.Asks[OwnerAskEachCall]
		case held[code] != "" && held[code] != english[code]:
			line = lowered(held[code])
		}
		if line == "" {
			return nil, false
		}
		asks[code] = line
	}
	return asks, true
}

// lowered is line with its first letter lower case (capitalised's inverse),
// unless its first word is written in capitals, as a name is: "KIFF can't
// tell…" stays as it is, and never reads "kIFF".
func lowered(line string) string {
	if line == "" {
		return line
	}
	r, n := utf8.DecodeRuneInString(line)
	if next, _ := utf8.DecodeRuneInString(line[n:]); unicode.IsUpper(r) && unicode.IsUpper(next) {
		return line
	}
	return string(unicode.ToLower(r)) + line[n:]
}
