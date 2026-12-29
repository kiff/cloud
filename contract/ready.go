package contract

import "encoding/json"

// MethodReady is the question the gateway asks a connection just before a call on it would wait for a person's yes: does it take a
// call now? It's no tool, so no agent, Card or catalog sees it, and it carries nothing of the call.
const MethodReady = "kiff/ready"

// OutcomeConnectionFirst is KIFF's answer to a call that would wait for a person, where the gateway said that it asks the connection
// first: nothing is decided or made, and the gateway has it decided again once the connection has answered, or hasn't.
const OutcomeConnectionFirst = "connection_first"

// CodeSignedOut is the connection's code for a call on an app that ended its sign-in, or whose new one isn't done.
const CodeSignedOut = "signed_out"

// ReadySignedOut reads a connection's answer to MethodReady: whether it said that its app is signed out, and the words that a call
// gets then. Everything else, an answer nobody can read among it, isn't signed out: the call goes on as if nothing had been asked.
func ReadySignedOut(answer json.RawMessage) (words string, signedOut bool) {
	var r struct {
		Ready *bool  `json:"ready"`
		Code  string `json:"code"`
		Words string `json:"words"`
	}
	if json.Unmarshal(answer, &r) != nil || r.Ready == nil || *r.Ready || r.Code != CodeSignedOut {
		return "", false
	}
	return r.Words, true
}
