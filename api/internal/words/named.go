package words

import (
	"strings"
	"unicode"
)

// named is a name from outside KIFF as a line writes it: a name, on one line. It says what a name may hold, and leaves
// everything else out: letters with their marks, digits, spaces, an apostrophe and a few signs names have. "" when there's
// nothing to read in it.
func named(name string) string { return written(name, func(rune) bool { return false }) }

// written is text from outside KIFF as a line writes it, of what a name may hold and of the signs also takes.
func written(name string, also func(rune) bool) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(".,&-'/@+_", r):
			return r
		case strings.ContainsRune("’ʼʻ׳", r):
			return '\''
		case unicode.Is(unicode.Cf, r):
			return -1 // nobody sees it, so it's no gap
		case r >= 0x02B0 && r <= 0x02FF:
			return ' ' // letters by their kind, and signs to whoever reads
		case unicode.In(r, unicode.L, unicode.Mn, unicode.Mc, unicode.Nd) || also(r):
			return r
		}
		return ' '
	}, name)), " ")
	if !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return ""
	}
	return name
}

// quoted is a name between the marks a language writes one between.
var quoted = map[*Words]string{
	&en: "\"{name}\"",
	&de: "„{name}“",
	&es: "«{name}»",
	&fr: "«\u00a0{name}\u00a0»",
	&it: "«{name}»",
	&nl: "“{name}”",
	&pl: "„{name}”",
	&pt: "«{name}»",
}

var quotedVariant = map[Lang]string{
	"pt-BR": "\"{name}\"",
	"ar":    "«{name}»",
	"az":    "\"{name}\"",
	"bg":    "„{name}“",
	"bn":    "\"{name}\"",
	"ca":    "«{name}»",
	"cs":    "„{name}“",
	"dv":    "\"{name}\"",
	"el":    "«{name}»",
	"et":    "„{name}“",
	"he":    "\"{name}\"",
	"hi":    "\"{name}\"",
	"hr":    "„{name}“",
	"hu":    "„{name}”",
	"hy":    "«{name}»",
	"id":    "\"{name}\"",
	"ja":    "「{name}」",
	"ka":    "„{name}“",
	"km":    "\"{name}\"",
	"ko":    "\"{name}\"",
	"lo":    "\"{name}\"",
	"lt":    "„{name}“",
	"lv":    "„{name}“",
	"mk":    "„{name}“",
	"mn":    "«{name}»",
	"ne":    "\"{name}\"",
	"ro":    "„{name}”",
	"si":    "\"{name}\"",
	"dz":    "\"{name}\"",
	"sk":    "„{name}“",
	"sl":    "»{name}«",
	"sq":    "\"{name}\"",
	"sr":    "„{name}“",
	"ta":    "\"{name}\"",
	"tg":    "«{name}»",
	"th":    "\"{name}\"",
	"tk":    "\"{name}\"",
	"tr":    "\"{name}\"",
	"ur":    "\"{name}\"",
	"vi":    "\"{name}\"",
	"zh":    "「{name}」",
}

// inMarks is named between w's own marks, so what's a name and what KIFF says are told apart; "" where either is missing.
func (w *Words) inMarks(name string) string { return w.between(named(name)) }

// between is text KIFF may write, between w's own marks.
func (w *Words) between(name string) string {
	line := heldLine(quoted, quotedVariant, w)
	if line == "" || name == "" {
		return ""
	}
	return strings.Replace(line, "{name}", name, 1)
}

// SaidInWords is term, whose figure its owner gave in words, beside those words. They're the owner's text and stand as a name
// does, between the language's own marks and with none of theirs, so they read as a quote and as no part of what KIFF says.
// They keep a currency's sign, which no name has: "never more than €410" said back as "410" isn't what they typed.
// "" when there's nothing to read in them.
func (w *Words) SaidInWords(words, term string) string {
	quote := w.between(written(words, func(r rune) bool { return unicode.Is(unicode.Sc, r) }))
	if quote == "" {
		return ""
	}
	return w.FromWords(quote, term)
}

// Named is a name from outside KIFF as a line writes one, at most max characters; "" when there's nothing to read in it.
func Named(name string, max int) string {
	r := []rune(named(name))
	if len(r) > max {
		return strings.TrimSpace(string(r[:max-1])) + "…"
	}
	return string(r)
}
