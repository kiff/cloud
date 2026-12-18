package cardwords

import (
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a total for some actions reads as theirs, never as a total of every call of the Card
// Category: authority
// Attack: "3 calls a day" signed for refunds reads as the whole Card's count, so the person thinks lookups stop at 3; a refund count of 0 reads as refusing every call, or as nothing at all
// Refused: the line starts with the actions' names; a count of 0 for some actions says their calls are refused or ask, and the Card doesn't read as refusing every call
func TestATotalForSomeActionsNamesThem(t *testing.T) {
	grants := []Grant{{Action: "create_refund", Title: "Refund a payment"}, {Action: "lookup", Title: "Look up an order"}}
	c := Card{Grants: grants, Aggregates: []Aggregate{
		{Quantity: "count", Limit: 3, Window: "calendar_day", Actions: []string{"create_refund"}},
		{Quantity: "count", Limit: 0, Window: "calendar_day", Actions: []string{"lookup"}},
		{Quantity: "count", Limit: 20, Window: "calendar_day"},
	}}
	got, err := Lines(c, Alike(c.Grants), en)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Refund a payment", "Look up an order",
		"Refund a payment: 3 calls a day" + en.ThenRefused, "Look up an order: " + en.EachCallRefused, "20 calls a day" + en.ThenRefused}
	if !slices.Equal(got, want) || RefusesEveryCall(c) {
		t.Fatalf("lines\n%q\nwant\n%q (refuses every call %v)", got, want, RefusesEveryCall(c))
	}
	c.OnExceed = mandate.OnExceedOwner
	got, _ = Lines(c, Alike(c.Grants), en)
	if got[3] != "Look up an order: "+en.EachCallAsks {
		t.Errorf("a count of 0 for lookups on a Card that asks: %q", got[3])
	}
	if !eachCallAsks(c, "lookup") || eachCallAsks(c, "create_refund") {
		t.Error("a count of 0 for lookups read as another action's")
	}
	if !countsCalls(c, "create_refund") || callsCount(c, "create_refund", en) != "3 calls a day" {
		t.Errorf("a refund's own count isn't read for it: %q", callsCount(c, "create_refund", en))
	}
	c.Aggregates = c.Aggregates[:2]
	if countsCalls(c, "lookup") || callsCount(c, "lookup", en) != "" {
		t.Error("a refund count read as a lookup's")
	}
}
