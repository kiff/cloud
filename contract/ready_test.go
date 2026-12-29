package contract

import (
	"encoding/json"
	"testing"
)

// Invariant: only a connection's plain word that its app is signed out is read as that
// Category: failure-modes
// Attack: an answer with no "ready", with a code KIFF doesn't know, ready and signed out at once, or that isn't an answer
// Refused: each: the call goes on as if nothing had been asked
func TestOnlyAPlainWordIsSignedOut(t *testing.T) {
	for answer, want := range map[string]bool{
		`{"ready":false,"code":"signed_out","words":"sign in again"}`: true,
		`{"ready":false,"code":"signed_out"}`:                         true,
		`{"ready":true}`:                                              false,
		`{"ready":true,"code":"signed_out"}`:                          false,
		`{"ready":false}`:                                             false,
		`{"ready":false,"code":"paused"}`:                             false,
		`{"code":"signed_out"}`:                                       false,
		`{"ready":"false","code":"signed_out"}`:                       false,
		`[]`:                                                          false,
		``:                                                            false,
	} {
		words, out := ReadySignedOut(json.RawMessage(answer))
		if out != want || !out && words != "" {
			t.Errorf("%s: %v %q, want %v", answer, out, words, want)
		}
	}
	if words, _ := ReadySignedOut(json.RawMessage(`{"ready":false,"code":"signed_out","words":"sign in again"}`)); words != "sign in again" {
		t.Errorf("its words: %q", words)
	}
}
