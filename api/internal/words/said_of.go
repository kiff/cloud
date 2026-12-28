package words

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// What a person is asked, and what's kept of their answer, of a tool nobody reviewed: whether anybody else sees what it does. By
// language; {0} is the tool's title.
//
//go:embed said_of.json
var saidOfJSON []byte

var saidOf = func() map[Lang]map[string]string {
	m := map[Lang]map[string]string{}
	if err := json.Unmarshal(saidOfJSON, &m); err != nil {
		panic("words: said_of.json: " + err.Error())
	}
	return m
}()

// WhoSees is the question whether anybody else sees what a tool does, and its three answers.
type WhoSees struct {
	Ask string `json:"ask"`
	// Nobody is the one answer that counts as their word; Yes and Unknown keep the tool asking, as no answer does.
	Nobody  string `json:"nobody"`
	Yes     string `json:"yes"`
	Unknown string `json:"unknown"`
}

// WhoSees asks it of tool.
func (w *Words) WhoSees(tool string) WhoSees {
	s := saidOf[w.lang]
	return WhoSees{Ask: strings.ReplaceAll(s["question"], "{0}", tool), Nobody: s["nobody_else"], Yes: s["yes"], Unknown: s["dont_know"]}
}

// SaidNobodySees is the Card's line for a tool its owner said it of.
func (w *Words) SaidNobodySees(tool string) string {
	return strings.ReplaceAll(saidOf[w.lang]["on_the_card"], "{0}", tool)
}

// SumAsks is the line after it: a call of the tool that carries a sum of money asks all the same.
func (w *Words) SumAsks() string { return saidOf[w.lang]["sum_asks"] }

// LooksByItsApp is the Card's line for a look that its app marks as one, which the yes to the Card lets go.
func (w *Words) LooksByItsApp(tool string) string {
	return strings.ReplaceAll(saidOf[w.lang]["looks_by_app"], "{0}", tool)
}

// ChangedSinceApproved is the Card's line once that look isn't the tool its Card named.
func (w *Words) ChangedSinceApproved(tool string) string {
	return strings.ReplaceAll(saidOf[w.lang]["changed_since_approved"], "{0}", tool)
}

// ChangedSinceSaid is the Card's line once that tool isn't the one they said it of.
func (w *Words) ChangedSinceSaid(tool string) string {
	return strings.ReplaceAll(saidOf[w.lang]["changed_since"], "{0}", tool)
}
