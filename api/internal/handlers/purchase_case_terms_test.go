package handlers

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: a pay whose case KIFF opened is decided as a purchase at that
// case's most it can charge, in the case's currency, whether the case was
// decided within the Card's limits or waits for the owner. A call with no
// case is not a purchase.
// Category: money
// Attack: a pay decided at an amount other than its case's most, or not as a purchase at all
// Refused: the request carries the case's most and currency, set by KIFF
func TestAPayIsDecidedAtItsCasesMost(t *testing.T) {
	h := &ProposalsHandler{}
	id := auth.Identity{Tenant: "t1"}
	prop := kiffproposal.ActionProposal{ActorID: "agent://buyer", ActionName: "CHECKOUT_PAY",
		Parameters: map[string]any{mandate.PurchaseAmountParam: 1}}
	for _, decided := range []bool{true, false} {
		o := &openedCase{decided: decided, row: purchase.Row{Case: purchase.Case{Currency: "EUR", Price: purchase.Price{Total: 3900, Max: 4200}}}}
		req := h.mandateRequest(withPurchaseOpened(context.Background(), o), id, prop, domain.Spec{}, "")
		if !req.Purchase || req.PurchaseAmount != 4200 || req.PurchaseCurrency != "EUR" {
			t.Fatalf("decided %v: %v %d %q", decided, req.Purchase, req.PurchaseAmount, req.PurchaseCurrency)
		}
	}
	plain := h.mandateRequest(context.Background(), id, prop, domain.Spec{}, "")
	if plain.Purchase || plain.PurchaseAmount != 0 || plain.PurchaseCurrency != "" {
		t.Fatalf("a call with no case: %+v", plain)
	}
}
