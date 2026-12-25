package contract

// What a relay says of a call it sent and got no answer to, in its answer's structuredContent: refused_by
// RefusedByConnection, code CodeAnswerLost and sent SentUnknown. The app may have done it or not, so KIFF keeps the call as
// not known, never as an error the app answered. A reader from before it takes the answer for an error, as it always did.
const (
	RefusedByConnection = "connection"
	CodeAnswerLost      = "answer_lost"
	SentUnknown         = "unknown"
)

// OwnerAskAnswerLost: a change like one whose answer was lost, and nobody has said yet whether that one went through. It
// waits, unsent, until its person has answered "Did this happen?" of the first.
const OwnerAskAnswerLost = "answer_lost"

// ParamLostBefore is the calls like this one whose answer was lost, by their keys, newest first. Whether one still isn't
// known is the api's to say, which keeps what the person answered.
const ParamLostBefore = "kiff_lost_before"
