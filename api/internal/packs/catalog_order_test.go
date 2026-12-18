package packs_test

import (
	"testing"

	"github.com/kiff/cloud/api/internal/packs"
)

// The packs of credits are listed by credits, fewest first: every app and the
// web draw them in the order KIFF lists them (offering.go), so the order is
// set here, once, and never by an app. A pack sold once per account (the
// First month pack) is placed by the apps where it can be bought, so it isn't
// counted in the order.
func TestCreditPacksAreListedByCreditsFewestFirst(t *testing.T) {
	c, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var last int64
	for _, p := range c.CreditPacks() {
		if p.Once {
			continue
		}
		if p.Credits < last {
			t.Fatalf("%s (%d credits) is listed after a pack of %d credits: list the packs by credits, fewest first", p.ID, p.Credits, last)
		}
		last = p.Credits
	}
	if last == 0 {
		t.Fatal("no pack of credits to order")
	}
}
