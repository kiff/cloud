package words

// A call its run asked KIFF to hold (OwnerAskRunRecord), in KIFF's Card
// languages: another call in the same task didn't go through, or KIFF
// doesn't know its outcome, so this one waits for the owner's approval.
// "Another", not "an earlier": a run keeps a post it made before the call
// that missed. "Didn't go through" covers held, refused and failed. It
// names no tool, no app and no vendor. Each line keeps its file's OwnerAsks
// register; as a held reason (Cards.HeldRunRecord) it starts with a
// capital, as EachCallAsks does. A language with the Card's lines
// (email_more_cardlines*.go) writes it with them.
var runRecord = map[*Words]string{
	&en: "another call in this task didn't go through, or KIFF doesn't know its outcome, so this one waits for your approval",
}

func init() {
	for w, line := range runRecord {
		w.OwnerAsks[OwnerAskRunRecord] = line
		w.HeldRunRecord = capitalised(line)
	}
}
