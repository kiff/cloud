package agentdrafts

// Reader is who a draft was made with, and the language they were answered in there: its lines are written in it for them, on any
// device, and for anybody else in their own app's. It's no part of what's signed, which is each line's facts, and decides nothing.
// Empty where nobody said it.
type Reader struct {
	// Lang is the language, as KIFF writes a person's lines in (words.LinesIn), and User the person's own id.
	Lang, User string
}
