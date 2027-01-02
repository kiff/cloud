package words

// Activity are an Activity call's lines: what came of a call, KIFF's
// decision and what the tool did kept apart, and who answered a held one.
// English is word for word what KIFF wrote before they were translated.
type Activity struct {
	// Who answered a held call, with the language's "by" and its
	// contractions ("pelo proprietário", "dal proprietario"): the reader,
	// someone KIFF can't name, or a role on the account (admin, editor,
	// approver, owner); ByOtherRole for one it has no word for.
	ByYou, BySomeone string
	ByRole           map[string]string
	ByOtherRole      func(role string) string

	// A held call before KIFF records what came of it.
	WaitingForYou  string
	NotSent        string
	NotSentBecause func(reason string) string
	ApprovedOnceBy func(by string) string
	ExtraRoomBy    func(by string) string
	RefusedBy      func(by string) string

	// An allowed call, and what the tool did with it. Allowed is what KIFF
	// decided ("Allowed by its Card", or ApprovedBy); the lines after it
	// take it as their start. why is the tool's own message, or "".
	AllowedByCard     string
	ApprovedBy        func(by string) string
	ApprovedThenDone  func(by string) string
	DoneWithinCard    string
	ConnectionRefused func(why string) string
	// ConnectionRefusedNothingDone is the same refusal once KIFF settled that
	// nothing was done and the Card gave its room back (Outcome.Counted).
	ConnectionRefusedNothingDone func(why string) string
	// ConnectionStopped is a call that the connection stopped part of the way (Outcome.StoppedBy): what came before may have been
	// done, and nothing after it.
	ConnectionStopped string
	// SiteRefused is a page whose site turned the browser away (contract.CodeSiteRefused):
	// the site refused this call, or an earlier one and the connection stopped this one. KIFF isn't told which, so the line says what
	// is so of both: the site got the page's address at most. Like ConnectionRefused, it says that the call still counts.
	SiteRefused string
	// SiteRefusedNotCounted is the same once the Card gave its room back (Outcome.Counted). Neither says that nothing was done.
	SiteRefusedNotCounted string
	AppRefusedCounts      func(why string) string
	// AppRefusedNothingDone is an app's refusal once KIFF settled that nothing was done and the Card gave its room back.
	AppRefusedNothingDone func(why string) string
	AppRefusedMoney       string
	AppRefusedOther       string
	NotSentToTool         func(allowed, why string) string
	Sending               func(allowed string) string
	// HandedToYou: the connection held the call's send and handed it to
	// the person, who sends it from its view exactly as held, or not.
	HandedToYou func(allowed string) string
	// HandedSent and HandedNotSent: how that hand ended, as planque said.
	HandedSent    func(allowed string) string
	HandedNotSent func(allowed string) string
	// PaySending: a pay handed over to buy, whose purchase hasn't ended;
	// PayUnknown: one whose purchase can't tell whether the card was
	// charged; NotBought: one whose purchase ended with nothing bought.
	PaySending func(allowed string) string
	PayUnknown func(allowed string) string
	NotBought  string
	AnswerLost func(allowed string) string
	// FoundAtVendor: its outcome wasn't known, and the profile's status
	// read found it at the vendor by its operation id (kiff/tafs#498).
	FoundAtVendor func(allowed string) string
	NotRecorded   func(allowed string) string
	// ConnectionWhy is why a connection refused a call, by its code.
	ConnectionWhy map[string]string
}
