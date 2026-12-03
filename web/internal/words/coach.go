package words

import "strings"

// Coach is the lines of app.kiff.dev's Coach settings page, the one place
// a person sets how their chats with Coach start: the mode, the hands it
// may use and for how long, the saved sign-ins it uses by name, the steps that always wait
// for the person, and where each taf's step log is. The tafs apps show the
// same settings read-only and link here, in their own strings.
//
// Every check these lines describe is KIFF's or planque's, on their
// servers; the page says what they enforce and never promises more.
type Coach struct {
	Title, Intro string

	ModeTitle, ModeLead string
	// The three modes: each one's name, what it allows and how long it
	// lasts at most (the grant's caps: an hour, a day, 4 hours).
	ModeAsk, ModeAskBody     string
	ModeGo, ModeGoBody       string
	ModeAdmin, ModeAdminBody string
	// DefaultF: {mode}, a mode's name, the person's default.
	DefaultF, ModeNote string

	// How long a chat's mode lasts, in minutes, unless the person stops it
	// sooner: what the app's grant sheet starts from, within the mode's cap.
	MinutesTitle, MinutesLead string

	HandsTitle, HandsLead                string
	HandApp, HandAppBody                 string
	HandWeb, HandWebBody                 string
	HandOther, HandOtherBody             string
	HandConnections, HandConnectionsBody string

	// SignInUsedByF: {app}, the sign-in's app or site, and {tafs}, the
	// tafs that use it.
	SignInsTitle, SignInsLead, SignInUsedByF string
	Remove, RemoveNote, NoSignIns            string

	// Stamps are the steps that wait for the person in every mode, in
	// the grant's order; AlwaysOn labels each one's switch, drawn on and
	// greyed out.
	StampsTitle, StampsLead string
	Stamps                  [7]string
	AlwaysOn                string

	// StepLogBody says what a line holds and who reads it; AccountLog is
	// where the steps that name no taf are.
	StepLogTitle, StepLogBody, OpenStepLog string
	AccountLog, OpenAccountLog             string

	// The form: its button, and the line after a save, after a read that
	// failed, and after a change tafs cloud refused (then the page shows
	// what's kept, never what was refused).
	Save, Saved, Unavailable, Refused string
}

// Default is c's line naming mode as the person's default.
func (c Coach) Default(mode string) string { return strings.ReplaceAll(c.DefaultF, "{mode}", mode) }

// SignInUsedBy is a saved sign-in's line: its app and the tafs using it.
func (c Coach) SignInUsedBy(app, tafs string) string {
	return strings.NewReplacer("{app}", app, "{tafs}", tafs).Replace(c.SignInUsedByF)
}

// CoachIn is the Coach settings page's lines in lang (a tag UpgradeTag
// gave), English's for any other.
func CoachIn(lang string) Coach {
	if c, ok := coach[lang]; ok {
		return c
	}
	return coach["en"]
}
