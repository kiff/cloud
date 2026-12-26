package contract

// What a relay says of a call it sent and can't say the end of, in its answer's structuredContent: refused_by
// RefusedByConnection, sent SentUnknown, and the code. CodeAnswerLost: no answer came, so the app may have done it or not.
// CodeWaitsAtApp: the app keeps it until its owner approves it there, and then does it by itself. KIFF keeps both as not
// known, never as an error the app answered. A reader from before either takes the answer for an error, as it always did.
const (
	RefusedByConnection = "connection"
	CodeAnswerLost      = "answer_lost"
	CodeWaitsAtApp      = "waits_at_app"
	SentUnknown         = "unknown"
)

// OwnerAskAnswerLost: a change like one KIFF doesn't know the end of, and nobody has said yet whether that one went through. It
// waits, unsent, until its person has answered "Did this happen?" of the first.
const OwnerAskAnswerLost = "answer_lost"

// ParamLostBefore is the calls like this one that KIFF doesn't know the end of, by their keys, newest first. Whether one still isn't
// known is the api's to say, which keeps what the person answered.
const ParamLostBefore = "kiff_lost_before"
