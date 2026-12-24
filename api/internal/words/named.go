package words

import (
	"strings"
	"unicode"
)

// brackets are the marks a line writes an account between.
const brackets = "()（）[]［］"

// named is a name somebody else chose, as a line writes it between marks of its own: without any such mark, on one line. With
// one, it would close them and go on as KIFF's sentence, which a person signs. "" when nothing is left to read.
func named(name, marks string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if strings.ContainsRune(marks, r) {
			return -1
		}
		return r
	}, name)), " ")
	if !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
		return ""
	}
	return name
}
