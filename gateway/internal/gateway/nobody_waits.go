package gateway

import (
	"crypto/rand"
	"encoding/json"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/invocation"
)

// NobodyWaitsHeader says that nobody waits for this call: a schedule's check before a run, or a set-up's first look. KIFF makes it only
// where the Cards let it go with nobody asked and with none of their owner's count used; else it isn't made, nothing is counted, no card
// opens, and its answer is a code alone (contract.NotMade…). It only ever does less, whatever its value, so nothing has to sign it.
const NobodyWaitsHeader = "KIFF-Nobody-Waits"

// NobodyWaitsCapability says this gateway honours NobodyWaitsHeader. A runtime asks for it first: without it, such a call would open a card.
const NobodyWaitsCapability = "dev.kiff/nobody-waits"

// notLooked answers a call with NobodyWaitsHeader that isn't known to only look: it's never made, and nothing is recorded.
func notLooked() json.RawMessage {
	return kiffResult("Not made, since nobody waits for it: "+contract.NotMadeAsksFirst+".",
		Call{State: string(invocation.StateRefused), Sent: "no", Reasons: []string{contract.NotMadeAsksFirst}, Retry: "none"})
}

// nobodyWaitsOperation is an operation id of the call's own, whatever its caller sent: it joins no other call and takes no place from one,
// so a look that waits for its owner keeps its question, and its yes, for the run that asked it.
func nobodyWaitsOperation() string { return "nobody-waits-" + rand.Text() }
