package agentdrafts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"unicode"
)

// A draft may say what its taf is for, in one line, and its person signs that with the rest: a Card says what a taf may do, and
// not why. It's kept here and on no Card, whose readers refuse a key they don't know. No call is judged by it: what holds are the
// Cards. The words are an assistant's, written from what somebody said, and they stand on what KIFF asks a person to sign, so
// KIFF quotes them, and CheckJob keeps them from reading as anything else.

// MaxJob is the longest job, in characters.
const MaxJob = 140

var (
	jobAddress = regexp.MustCompile(`://|\S@\S|[\p{L}\p{N}-]{2,}\.\p{L}{2,}`)
	jobNumber  = regexp.MustCompile(`\+\s*\d(?:[\s\-.()]*\d){7,}`)
)

// CheckJob is why job can't stand, quoted, on what a person signs, or nil. Nothing is cut or cleaned in silence: what they read
// is what was sent. A quotation mark could close KIFF's quote and go on as KIFF's words, so there's none, in any script, but for
// an apostrophe between two letters ("a customer's mail").
func CheckJob(job string) error {
	rs := []rune(job)
	if len(rs) > MaxJob {
		return errors.New("job is at most 140 characters")
	}
	if strings.TrimSpace(job) != job || strings.Contains(job, "  ") {
		return errors.New("job has no space at its ends, and one between words")
	}
	inWord := func(i int) bool {
		return i >= 0 && i < len(rs) && (unicode.IsLetter(rs[i]) || unicode.IsMark(rs[i]))
	}
	for i, r := range rs {
		switch {
		case (r == '\'' || r == '’') && inWord(i-1) && inWord(i+1):
		case unicode.Is(unicode.Quotation_Mark, r):
			return errors.New("job has no quotation mark: KIFF quotes it")
		case r == '\u200c' || r == '\u200d': // letters are joined, or kept apart, by these in some scripts
			if !inWord(i-1) || !inWord(i+1) {
				return errors.New("job is plain text on one line")
			}
		case r == ' ' || unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r) || unicode.IsPunct(r) || unicode.Is(unicode.Sc, r) || unicode.Is(unicode.Sm, r):
		default:
			return errors.New("job is plain text on one line")
		}
	}
	if jobAddress.MatchString(job) || jobNumber.MatchString(job) {
		return errors.New("job names no address, link or phone number: say what the taf is for")
	}
	return nil
}

// VersionForJob is version for a draft that says what its taf is for, so its person signs that too.
func VersionForJob(version, job string) string {
	if job == "" {
		return version
	}
	sum := sha256.Sum256([]byte(version + "\x00job.v1\x00" + job))
	return hex.EncodeToString(sum[:])
}
