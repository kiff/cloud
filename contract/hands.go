package contract

import "encoding/json"

// MethodHands is the question the gateway asks a connection about sends that it handed to a person: how did each end? It's no
// tool, so no agent, Card or catalog sees it, and it carries no permit: nothing is done on it, and an agent's own read of the same
// hand still answers. Its params are HandsAsked. A connection that doesn't know it answers as for any method it lacks.
const MethodHands = "kiff/hands"

// MaxHandsAsked is the most hands one question names.
const MaxHandsAsked = 20

// HandAsked is one handed send: the operation id of KIFF's permit for the call, which names the connection's own record of it, and
// the hand that the connection gave its person, for a record that has no end yet.
type HandAsked struct {
	Op   string `json:"op"`
	Hand string `json:"hand"`
}

// HandsAsked is what MethodHands asks about.
type HandsAsked struct {
	Hands []HandAsked `json:"hands"`
}

// Ends of a handed send. Any other word, "waiting" and "unknown" among them, is no end.
const (
	HandSent     = "sent"
	HandDeclined = "declined"
	HandExpired  = "expired"
)

// HandsEnds reads a connection's answer to MethodHands: how each operation asked about ended, for those that did. One that wasn't
// asked about is left out, and so is one that the answer names twice with two ends.
func HandsEnds(asked []HandAsked, answer json.RawMessage) map[string]string {
	var r struct {
		Hands []struct {
			Op    string `json:"op"`
			State string `json:"state"`
		} `json:"hands"`
	}
	if json.Unmarshal(answer, &r) != nil {
		return nil
	}
	mine := map[string]bool{}
	for _, a := range asked {
		mine[a.Op] = a.Op != ""
	}
	said, ends := map[string]string{}, map[string]string{}
	for _, h := range r.Hands {
		if was, twice := said[h.Op]; !mine[h.Op] || twice && was != h.State {
			delete(ends, h.Op)
			delete(mine, h.Op)
			continue
		}
		said[h.Op] = h.State
		switch h.State {
		case HandSent, HandDeclined, HandExpired:
			ends[h.Op] = h.State
		}
	}
	return ends
}
