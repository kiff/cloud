package handlers

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: "above 135 euros a day ask me, and never more than 410", on the Cards KIFF writes from it: a yes takes the payment it
// was given to, in the currency it was given in
// Category: money
// Attack: the approved payment is told to KIFF with another currency when it's sent again, or with none
// Refused: its owner is asked again, for the call as it is now, and the yes they gave is spent on nothing; sent as it was held,
// it goes, and 305 more is past 410
func TestAYesPastTheFigureThatAsksTakesThePayment(t *testing.T) {
	for name, c := range map[string]struct{ unit, want string }{"as it was held": {"EUR", itRuns}, "in another currency": {"USD", itAsks}, "with none said": {"", itAsks}} {
		r := newRuled(t)
		r.sign(cardrules.Rule{Tool: "refund_charge", EachCall: cardrules.Runs, Limits: []cardrules.Limit{
			upTo(13500, "calendar_day", cardrules.PastAsks), upTo(41000, "calendar_day", cardrules.PastRefused)}})
		r.want("p1", "refund_charge", 12000, itRuns, name)
		r.want("p2", "refund_charge", 9000, itAsks, name)
		held, _, err := r.store.GetException(context.Background(), "t1", "p2")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.store.ApproveOnce(context.Background(), "t1", held.ID, "owner", r.now); err != nil {
			t.Fatal(err)
		}
		tc := r.classes["refund_charge"]
		tc.AmountUnit = c.unit
		r.classes["refund_charge"] = tc
		r.want("p2", "refund_charge", 9000, c.want, name+", after the yes")
		if c.want == itRuns {
			r.want("p3", "refund_charge", 30500, itRefuses, "past 410")
		} else if again, _, err := r.store.GetException(context.Background(), "t1", "p2"); err != nil || again.Status != mandate.ExceptionHeld || len(again.PriorApprovals) != 1 {
			t.Errorf("%s: %s, %d answers kept, %v; want it held again with the yes on record", name, again.Status, len(again.PriorApprovals), err)
		}
	}
}

// An approved call that finds no room keeps which total had none, in codes and figures, and nothing the call named.
func TestNoRoomKeepsWhichTotalHadNone(t *testing.T) {
	q := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}
	ctx := context.WithValue(context.Background(), callFactsKey{}, map[string]any{"amount": 9000})
	facts := callFactsFrom(withNoRoom(ctx, []mandate.Breach{
		{MandateID: "card-day", Outcome: mandate.OutcomeLimitReached, Quantity: q, Limit: 13500, Used: 12000, Draw: 9000, Window: mandate.WindowCalendarDay, Measure: mandate.MeasureEffects,
			Resource: "customer", Value: "ana@example.com"},
		{MandateID: "card-day", Outcome: mandate.OutcomeLimitReached, Quantity: mandate.Quantity{Kind: mandate.KindCount}, Draw: 1, OwnerAsk: "each_call"}}))
	kept, _ := facts["no_room"].([]map[string]any)
	if facts["amount"] != 9000 || len(kept) != 2 || kept[0]["quantity"] != "sum(amount)" || kept[0]["limit"] != int64(13500) || kept[0]["used"] != int64(12000) ||
		kept[0]["draw"] != int64(9000) || kept[0]["window"] != "calendar_day" || kept[1]["owner_ask"] != "each_call" {
		t.Fatalf("kept %v", facts)
	}
	for _, row := range kept {
		for k, v := range row {
			if v == "ana@example.com" {
				t.Errorf("%s holds what the call named", k)
			}
		}
	}
	if len(callFactsFrom(ctx)) != 1 {
		t.Error("the call's own facts were changed")
	}
}
