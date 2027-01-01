package words

// English Activity lines: word for word as KIFF wrote them before they
// were translated.
func init() {
	why := func(w string) string {
		if w == "" {
			return ""
		}
		return ": " + w
	}
	en.Activity = Activity{
		ByYou: "by you", BySomeone: "by a person on the account",
		ByRole:      map[string]string{"admin": "by an admin", "editor": "by an editor", "approver": "by an approver", "owner": "by an owner"},
		ByOtherRole: func(role string) string { return "by an " + role },

		WaitingForYou:  "Waiting for you",
		NotSent:        "Not sent",
		NotSentBecause: func(reason string) string { return "Not sent · " + reason },
		ApprovedOnceBy: func(by string) string { return "Approved once " + by },
		ExtraRoomBy:    func(by string) string { return "Extra room " + by },
		RefusedBy:      func(by string) string { return "Refused " + by },

		AllowedByCard:    "Allowed by its Card",
		ApprovedBy:       func(by string) string { return "Approved " + by },
		ApprovedThenDone: func(by string) string { return "Approved " + by + ", then done" },
		DoneWithinCard:   "Done, within its Card",
		ConnectionRefused: func(w string) string {
			return "Not sent: the connection refused it before sending" + why(w) + ". It still counts toward today's limits until KIFF can confirm nothing was done."
		},
		ConnectionRefusedNothingDone: func(w string) string {
			return "Not sent: the connection refused it before sending" + why(w) + ". Nothing was done, and it doesn't count toward today's limits."
		},
		AppRefusedNothingDone: func(w string) string {
			return "The app refused it" + why(w) + ". Nothing was done, and it doesn't count toward today's limits."
		},
		AppRefusedCounts: func(w string) string { return "The app refused it, and it still counts toward today's limits" + why(w) },
		AppRefusedMoney:  "The app refused it. It counts against today's total until KIFF can confirm no money moved.",
		AppRefusedOther:  "The app refused it. It counts against today's total until KIFF can confirm nothing was done.",
		NotSentToTool: func(allowed, w string) string {
			return allowed + ", but it couldn't be sent: nothing reached the tool" + why(w)
		},
		Sending: func(allowed string) string { return allowed + ", and sent: waiting for the tool's answer" },
		HandedToYou: func(allowed string) string {
			return allowed + ", and handed to you: its send waits for you to send it from its view, or not"
		},
		HandedSent: func(allowed string) string { return allowed + ", and handed to you: you sent it from its view" },
		HandedNotSent: func(allowed string) string {
			return allowed + ", and handed to you: it wasn't sent, so nothing went out"
		},
		PaySending: func(allowed string) string {
			return allowed + ", and sent for payment: waiting for the shop to confirm the order"
		},
		PayUnknown: func(allowed string) string {
			return allowed + ", and sent for payment, but its outcome isn't known: the card may have been charged, so check the shop's order and the card before paying again"
		},
		ConnectionStopped:     "The connection stopped it part of the way. What came before may have been done, and nothing after it.",
		SiteRefused:           "The site turned the browser away, so it stopped there. At most, the site got the page's address, and nothing else. It still counts toward today's limits until KIFF can confirm it went no further.",
		SiteRefusedNotCounted: "The site turned the browser away, so it stopped there. At most, the site got the page's address, and nothing else. It doesn't count toward today's limits.",
		NotBought:             "Not bought: the shop didn't confirm the order.",
		AnswerLost: func(allowed string) string {
			return allowed + ", and sent, but the tool's answer was lost: check the tool's own records"
		},
		FoundAtVendor: func(allowed string) string {
			return allowed + ", and sent. KIFF couldn't tell how it ended, so it looked in the tool's own records and found it there: it went through"
		},
		NotRecorded: func(allowed string) string {
			return allowed + ", but whether the tool did it wasn't recorded: check the tool's own records"
		},
		ConnectionWhy: map[string]string{
			"halt_unknown":           "it couldn't check whether the agent was halted",
			"halted":                 "the agent or the account is halted",
			"halted_before":          "the call was approved before the latest halt",
			"not_granted":            "the connection doesn't include this action",
			"permit_invalid":         "KIFF's permit didn't match the call",
			"permit_expired":         "KIFF's permit expired before the call left",
			"bad_arguments":          "the call's arguments couldn't be read",
			"record_unavailable":     "it couldn't keep a record of the call",
			"profile_not_applied":    "KIFF hasn't applied the approved settings yet",
			"definition_invalid":     "the action names a field the app doesn't take",
			"definition_unread":      "it couldn't check the action against the app",
			"operation_changed":      "the app changed this action since it was approved; the connection sends nothing until it's connected again",
			"signed_out":             "the app ended the sign-in; the connection sends nothing until you sign in again",
			"app_closed":             "this app isn't offered any more, so its connection is closed",
			"connection_unavailable": "the connection, or its account at the app, couldn't be used just then",
			"tool_not_served":        "this action is never run for this app",
			"waits_for_key":          "this action needs the app's key, and it hasn't been added yet",
			"waits_for_approval":     "this action was added to the connection and still waits for your approval",
		},
	}
}
