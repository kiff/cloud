package words

import "strings"

// PasskeyBrowser is what KIFF says about a passkey added in a browser on
// kiff.dev (the Account page's "Add a passkey"): the code email, the email
// that tells the person and every other owner and admin of the add, and the
// API's refusals, which the page shows as they are sent.
//
// English is the source. PasskeyBrowsers holds the other languages, keyed by
// the primary language tag; a language with no entry reads English. A test
// fails on an entry with an empty line, or one that loses a {name} the
// English has.
type PasskeyBrowser struct {
	// The code email (the email path).
	CodeSubject string
	// CodeBody says {code}.
	CodeBody   string
	CodeNotYou string
	// The email at the add, to the person and every other owner and admin.
	AddedSubject string
	AddedLine    string
	// AddedHold says {time}: when an email-path passkey starts to approve.
	AddedHold   string
	AddedWhen   string
	AddedBy     string
	AddedHow    string
	HowSignIn   string
	HowCode     string
	HowPasskey  string
	AddedWasYou string
	AddedNotYou string
	AddedCancel string
	AddedRemove string
	AddedWhy    string
	// The email after an add the person was told of didn't happen after all
	// (an insert that failed after the email path's first email).
	AddedUndoneSubject string
	AddedUndone        string
	// Refusals, as the API sends them.
	SignInAgain  string
	AdminsOnly   string
	UsePhone     string
	AskAdmin     string
	DayLimit     string
	AccountLimit string
	CodeWrong    string
	CodeSpent    string
	CodeLimit    string
	NotTold      string
	NotRecorded  string
	// NotRemoved: an unrecorded passkey that couldn't be taken off again, so it stands.
	NotRemoved     string
	NotAccepted    string
	AlreadyAdded   string
	FlowGone       string
	ApproveWithOne string
}

var passkeyBrowserEN = PasskeyBrowser{
	CodeSubject:  "Your code to add a passkey to KIFF",
	CodeBody:     "Enter this code on kiff.dev to add a passkey: {code}. It works once, for 10 minutes.",
	CodeNotYou:   "If you didn't ask for it, don't share it: nobody can use it without signing in to your account.",
	AddedSubject: "A passkey was added to your KIFF account",
	AddedLine:    "A passkey was added to your KIFF account in a browser.",
	AddedHold:    "It approves nothing until {time}.",
	AddedWhen:    "When",
	AddedBy:      "Added by",
	AddedHow:     "How it was confirmed",
	HowSignIn:    "a recent sign-in",
	HowCode:      "an email code",
	HowPasskey:   "a passkey already on the account",
	AddedWasYou:  "If this was you, there's nothing to do.",
	AddedNotYou:  "If it wasn't, remove it now:",
	AddedCancel:  "Cancel this passkey",
	AddedRemove:  "Open the Account page",
	AddedWhy:     "KIFF sends this to every owner and admin of the account each time a passkey is added.",

	AddedUndoneSubject: "The passkey wasn't added to your KIFF account",
	AddedUndone:        "The passkey in KIFF's last email wasn't added after all. Nothing changed on your account.",

	SignInAgain:    "To add a passkey, sign in again first: it's been more than 10 minutes.",
	AdminsOnly:     "Only the account's owners and admins can add a passkey here.",
	UsePhone:       "Add it from the tafs app, or approve with a passkey you already have.",
	AskAdmin:       "Another owner or admin of this account can approve, so KIFF can't add a passkey here with an email code. Add it from the tafs app.",
	DayLimit:       "You can add one passkey in a browser every 24 hours. Try again 24 hours after the last one.",
	AccountLimit:   "Three passkeys were added to this account in a browser in the last 24 hours. Try again later.",
	CodeWrong:      "This code is wrong or has expired.",
	CodeSpent:      "Too many tries. Ask for a new code.",
	CodeLimit:      "You've asked for three codes in the last 24 hours, the most KIFF sends. Try again later.",
	NotTold:        "KIFF couldn't send you the email about this passkey, so it wasn't added. Try again later.",
	NotRecorded:    "KIFF couldn't record this passkey in your account's history, so it wasn't added. Try again later.",
	NotRemoved:     "KIFF couldn't record this passkey in your account's history or remove it again, so it was added.",
	NotAccepted:    "This browser or key can't make a passkey KIFF accepts.",
	AlreadyAdded:   "This passkey is already on a KIFF account.",
	FlowGone:       "This has expired or was used. Start again.",
	ApproveWithOne: "Approve adding this passkey with a passkey you already have.",
}

// PasskeyBrowsers are the other languages' lines, by primary language tag.
var PasskeyBrowsers = map[string]PasskeyBrowser{}

// PasskeyBrowserFor is the lines in lang, or English for a language that has
// none yet.
func PasskeyBrowserFor(lang Lang) PasskeyBrowser {
	if lang != EN {
		if p, ok := PasskeyBrowsers[string(lang)]; ok {
			return p
		}
	}
	return passkeyBrowserEN
}

// PasskeyBrowserLang is the language the lines are really in for l.
func PasskeyBrowserLang(l Lang) Lang {
	if _, ok := PasskeyBrowsers[string(l)]; ok {
		return l
	}
	return EN
}

// PasskeyBrowserPageLang is the passkey language an Accept-Language header
// names, chosen as PlanWordsFor chooses (English when it names none of
// them); ok is false only for an empty header, so the caller keeps its own.
func PasskeyBrowserPageLang(header string) (Lang, bool) {
	if strings.TrimSpace(header) == "" {
		return "", false
	}
	return PasskeyBrowserLang(Lang(planTagFor(header, func(tag string) bool {
		_, ok := PasskeyBrowsers[tag]
		return ok
	}))), true
}

// Code is CodeBody with the code in it.
func (p PasskeyBrowser) Code(code string) string {
	return strings.ReplaceAll(p.CodeBody, "{code}", code)
}

// Hold is AddedHold with the hold's end in it.
func (p PasskeyBrowser) Hold(at string) string {
	return strings.ReplaceAll(p.AddedHold, "{time}", at)
}
