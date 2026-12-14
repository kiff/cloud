package tenant

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MetadataKeyShownName is the name the account's tafs write on behalf of,
// set by its owner or an admin: on a Solo account, often the person's own
// name or a trading name. Absent, a Solo taf names no one (an account's
// display name can hold an email address, which never goes to strangers).
const MetadataKeyShownName = "shown_name"

// MaxShownNameLen is the longest shown name, in characters.
const MaxShownNameLen = 80

// MaxShownNameBytes is the longest shown name in UTF-8 bytes: the most a
// taf's AI line can quote in every language and still fit the 300 bytes
// kiff/agents takes (kiff/tafs WRITES_FOR_MAX_BYTES, 195: 300 less its
// longest line's own words). 80 Latin, Greek, Cyrillic, Arabic or Hebrew
// characters fit; a name in Chinese, Japanese, Korean, Thai or an Indian
// script fits 65, and emoji take four bytes each. tafs drops a longer name,
// so it's refused here, where the owner can see why.
const MaxShownNameBytes = 195

// ParseShownName trims a shown name and accepts it if it has 1 to 80
// characters, at most MaxShownNameBytes bytes, and nothing a reader can't see. It's quoted at the top of
// messages to people outside the account, so a hidden character is
// refused, not cleaned: what the owner typed is what is sent.
func ParseShownName(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || !utf8.ValidString(value) || utf8.RuneCountInString(value) > MaxShownNameLen || len(value) > MaxShownNameBytes {
		return "", false
	}
	seen := false
	for _, r := range value {
		if HiddenRune(r) {
			return "", false
		}
		seen = seen || VisibleRune(r)
	}
	// Joiners, selectors and combining marks are kept inside a name, but a
	// name made only of them is a blank one.
	if !seen {
		return "", false
	}
	return value, true
}

// VisibleRune is a character that shows on its own: a letter, number,
// symbol or punctuation, other than the Braille blank, which draws nothing.
func VisibleRune(r rune) bool {
	return unicode.In(r, unicode.L, unicode.N, unicode.S, unicode.P) && r != '\u2800'
}

// HiddenRune is a character a person reading the name can't see, from
// Unicode's own properties: a control, a line or paragraph separator, a
// format character (direction marks, zero-width spaces, tag characters)
// other than the joiners scripts and emoji need, or another default
// ignorable code point (the Hangul fillers). The zero-width non-joiner and
// joiner and the variation selectors are kept. A group's name
// (access.NormalizeName) is held to the same two checks.
func HiddenRune(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' ||
		(unicode.Is(unicode.Cf, r) && !unicode.Is(unicode.Join_Control, r)) ||
		unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r)
}

// ShownNameFor is the account's shown name, or "" when none is set or the
// one kept no longer parses.
func ShownNameFor(t Tenant) string {
	v, _ := t.Metadata[MetadataKeyShownName].(string)
	if n, ok := ParseShownName(v); ok {
		return n
	}
	return ""
}
