package main

import (
	"testing"

	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/mandate"
)

// The mandates handler is wired to close the computer's ask a phone's
// approve-once answers. Without it, the approval goes through, the ask stays
// open until it expires and counts as a miss, and enough of them pause the
// person's own computer.
func TestTheApproveOnceClosesItsAskInTheWiredHandler(t *testing.T) {
	wired := handlers.NewMandatesHandler(mandate.NewMemoryStore(), nil, mandatesAsks(routerDeps{asks: asks.NewMemoryStore()}))
	if !wired.ClosesAsks() {
		t.Fatal("KIFF keeps asks, yet an approve-once closes none")
	}
	if handlers.NewMandatesHandler(mandate.NewMemoryStore(), nil, mandatesAsks(routerDeps{})).ClosesAsks() {
		t.Fatal("no asks, yet a closer")
	}
}
