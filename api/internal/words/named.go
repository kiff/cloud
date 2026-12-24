package words

import (
	"strings"
	"unicode"
)

// named is a name from outside KIFF as a line writes it: a name, on one line, and nothing that reads as the line's own. Marks
// that open or close and characters nobody sees are told by their kind in Unicode, never by a list. An apostrophe stays one.
// "" when there's nothing to read in it.
func named(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case r == '’':
			return '\''
		case r == '"' || r == '＂' || unicode.In(r, unicode.Ps, unicode.Pe, unicode.Pi, unicode.Pf, unicode.Cf):
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, name)), " ")
	if !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
		return ""
	}
	return name
}
