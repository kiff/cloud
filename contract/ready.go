package contract

import (
	"encoding/json"
	"strings"
)

// MethodReady is the question the gateway asks a connection just before a call on it would wait for a person's yes: would it take
// this call now? It's no tool, so no agent, Card or catalog sees it. Its params are ReadyCall. A connection that reads none of
// them answers for itself alone.
const MethodReady = "kiff/ready"

// ReadyCall is the call that MethodReady asks about: the connection's own name for the tool, and the arguments just as they'd be
// sent. It carries no permit, so nothing is done on it.
type ReadyCall struct {
	Name      string          `json:"name,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// OutcomeConnectionFirst is KIFF's answer to a call that would wait for a person, where the gateway said that it asks the connection
// first: nothing is decided or made, and the gateway has it decided again once the connection has answered, or hasn't.
const OutcomeConnectionFirst = "connection_first"

// CodeSignedOut is the connection's code for a call on an app that ended its sign-in, or whose new one isn't done.
const CodeSignedOut = "signed_out"

// ReadyRefusal reads a connection's answer to MethodReady: why a yes on the call would come to nothing, by the connection's code,
// and the words that the call gets then. It's one of two things: the app is signed out (CodeSignedOut), or the connection can't
// take this call as it's written, whoever says yes to it (call true, beside any code of its own), so its agent writes it anew.
// Everything else, a code that says neither and an answer nobody can read among it, is "": the call goes on as if nothing had
// been asked.
func ReadyRefusal(answer json.RawMessage) (code, words string) {
	var r struct {
		Ready *bool           `json:"ready"`
		Call  json.RawMessage `json:"call"`
		Code  string          `json:"code"`
		Words string          `json:"words"`
	}
	if json.Unmarshal(answer, &r) != nil || r.Ready == nil || *r.Ready || !IsConnectionCode(r.Code) {
		return "", ""
	}
	if r.Code != CodeSignedOut && string(r.Call) != "true" {
		return "", ""
	}
	return r.Code, r.Words
}

// IsConnectionCode says whether code reads as a connection's code: lower case letters and underscores, at most 40.
func IsConnectionCode(code string) bool {
	return code != "" && len(code) <= 40 && strings.Trim(code, "abcdefghijklmnopqrstuvwxyz_") == ""
}
