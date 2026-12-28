package contract

// Why KIFF didn't make a call that its caller says nobody waits for (the gateway's KIFF-Nobody-Waits): a code, and nothing of the Card.
// Such a call only ever does less. One the Cards let go, and that none of them counts for its owner, is made as any other.
const (
	// NotMadeAsksFirst: somebody would be asked, or its owner set a count on it, which the run that somebody waits for uses.
	NotMadeAsksFirst = "asks_first"
	// NotMadeCountSpent: its owner's count is used up, and a call past it is refused.
	NotMadeCountSpent = "count_spent"
	// NotMadeRefused: refused for any other reason.
	NotMadeRefused = "not_allowed"
)
