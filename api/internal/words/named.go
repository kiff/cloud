package words

import (
	"strings"
	"unicode"
)

// named is a name from outside KIFF as a line writes it: a name, on one line. It says what a name may hold, and leaves
// everything else out: letters with their marks, digits, spaces, an apostrophe and a few signs names have. "" when there's
// nothing to read in it.
func named(name string) string { return written(name, func(rune) bool { return false }) }

// timesColon stands for a time's colon while a quote is written. It reads as one, and no person's own is taken for it.
const timesColon = '\u2236'

// asTyped is what a person typed, or what a step does (Titled), as a line writes it: a name's signs and a figure's, which are a currency's and a
// percent's; every dash as the one a name has; and a colon only between two digits, as in a time.
func asTyped(said string) string {
	typed := []rune(said)
	digit := func(i int) bool { return i >= 0 && i < len(typed) && unicode.IsDigit(typed[i]) }
	for i, r := range typed {
		switch {
		case unicode.Is(unicode.Pd, r) || r == '\u2212':
			typed[i] = '-'
		case strings.ContainsRune(":：\u2236", r):
			typed[i] = ' '
			if digit(i-1) && digit(i+1) {
				typed[i] = timesColon
			}
		}
	}
	figures := func(r rune) bool {
		return unicode.Is(unicode.Sc, r) || strings.ContainsRune("%％﹪٪‰", r) || r == timesColon
	}
	return strings.ReplaceAll(written(string(typed), figures), string(timesColon), ":")
}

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
// They keep the signs of a figure, which no name has: "never more than 10%" said back as "10" says another thing.
// "" when there's nothing to read in them.
func (w *Words) SaidInWords(words, term string) string {
	quote := w.between(asTyped(words))
	if quote == "" {
		return ""
	}
	return w.FromWords(quote, term)
}

// Named is a name from outside KIFF as a line writes one, at most max characters; "" when there's nothing to read in it.
func Named(name string, max int) string { return cut(named(name), max) }

// Titled is what a step does, as whoever named it wrote it, as a line writes one, at most max characters. It isn't a name: it
// holds figures, and keeps their signs as a person's own words do ("Make a 50% off coupon", "Refund up to €50"), since a
// figure without its sign says another thing. Any other sign goes, as from a name. "" when there's nothing to read in it.
func Titled(title string, max int) string { return cut(asTyped(title), max) }

// cut is text KIFF may write, at most max characters.
func cut(text string, max int) string {
	r := []rune(text)
	if len(r) > max {
		return strings.TrimSpace(string(r[:max-1])) + "…"
	}
	return string(r)
}
