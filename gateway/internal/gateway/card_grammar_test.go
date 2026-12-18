package gateway

import (
	"testing"

	"github.com/kiff/cloud/contract"
)

// The gateway checks a resource value against the same bound KIFF serves in
// its Card grammar and enforces on a Card.
func TestMaxResourceLengthIsTheCardGrammars(t *testing.T) {
	if got := *contract.CardGrammar().Bounds.ResourceValueLengthMax; got != MaxResourceLength {
		t.Fatalf("the grammar says %d, the gateway checks %d", got, MaxResourceLength)
	}
}
