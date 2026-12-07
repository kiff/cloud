package words

import "strings"

// RestoreEmail is the lines of the two emails about restoring an account
// deleted from the dashboard: the one sent at the deletion, with the link that
// restores it inside its grace window, and the one sent once it's restored.
// They say "account", never "workspace" or "KIFF Cloud".
//
// English is the source. RestoreEmails holds the other languages, keyed by the
// primary language tag; a language with no entry reads English. A test fails on
// an entry with an empty line, or one that loses {until} where the English
// has it.
type RestoreEmail struct {
	LinkSubject string
	// LinkBody says {until}: the grace window's last day, written for the
	// person (RestoreLinkBody).
	LinkBody        string
	LinkOnce        string
	LinkButton      string
	LinkNotYou      string
	RestoredSubject string
	RestoredBody    string
	RestoredNotYou  string
}

var restoreEmailEN = RestoreEmail{
	LinkSubject: "Your KIFF account is deleted. You can restore it for 30 days",
	LinkBody: "Your KIFF account was deleted from the dashboard. Its tafs have stopped, its connections are signed out and its keys no longer work. " +
		"We keep its data until {until}, then erase it.",
	LinkOnce:        "To restore it before then, use the button below. It works once, and only until then. Its tafs come back, and each connection needs a new sign-in.",
	LinkButton:      "Restore my account",
	LinkNotYou:      "If you didn't delete it, restore it, then sign in and check who can manage it.",
	RestoredSubject: "Your KIFF account is restored",
	RestoredBody:    "Your KIFF account is restored. Sign in to use it again. Each connection needs a new sign-in, and new keys need to be made.",
	RestoredNotYou:  "If you didn't restore it, sign in and delete it again, or reply to this email.",
}

// RestoreEmails are the other languages' lines, by primary language tag.
var RestoreEmails = map[string]RestoreEmail{}

// RestoreEmailFor is the restore emails' lines in lang, or English for a
// language that has none yet.
func RestoreEmailFor(lang Lang) RestoreEmail {
	if lang != EN {
		if e, ok := RestoreEmails[string(lang)]; ok {
			return e
		}
	}
	return restoreEmailEN
}

// RestoreLinkBody is e's LinkBody with the grace window's last day in it.
func (e RestoreEmail) RestoreLinkBody(until string) string {
	return strings.ReplaceAll(e.LinkBody, "{until}", until)
}

// RestoreEmailLang is the language the restore emails are really in for l:
// l when RestoreEmails has it, else English, so the page's language and
// direction match its words.
func RestoreEmailLang(l Lang) Lang {
	if _, ok := RestoreEmails[string(l)]; ok && l != EN {
		return l
	}
	return EN
}
