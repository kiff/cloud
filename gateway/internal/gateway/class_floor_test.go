package gateway

import (
	"encoding/json"
	"testing"
)

// A Card may lower a kind KIFF only guessed from the tool's name by one step,
// never to a read; a row, a mark, money and a name that hands out access
// hold the class where it is.
func TestClassFloor(t *testing.T) {
	guessed := func(name string) Tool { return realTool{"acmecrm", name, ""}.managed() }
	destructive := guessed("ACMECRM_ARCHIVE_THREAD")
	destructive.DestructiveHint = true
	read := guessed("ACMECRM_GET_THREAD")
	read.ReadOnly = true
	for _, c := range []struct {
		tool        Tool
		class, want Class
	}{
		{guessed("ACMECRM_DELETE_LABEL"), ClassDelete, ClassIrreversible},
		{guessed("ACMECRM_ADD_LABEL"), ClassIrreversible, ClassWrite},
		{guessed("ACMECRM_FROBNICATE"), ClassIrreversible, ClassIrreversible},
		{read, ClassRead, ClassRead},
		{guessed("ACMECRM_CREATE_REFUND"), ClassMoney, ClassMoney},
		{guessed("ACMECRM_CREATE_SHARE_LINK"), ClassIrreversible, ClassIrreversible},
		{guessed("createShareLink"), ClassIrreversible, ClassIrreversible},
		{destructive, ClassIrreversible, ClassIrreversible},
		{realTool{"cal", "CAL_GET_PRIVATE_LINKS", ""}.managed(), ClassIrreversible, ClassIrreversible},
	} {
		got, by := c.tool.ClassBy()
		if got != c.class {
			t.Errorf("%s: class %s, want %s", c.tool.Name, got, c.class)
			continue
		}
		if f := c.tool.ClassFloor(got, by); f != c.want {
			t.Errorf("%s (%s): floor %s, want %s", c.tool.Name, got, f, c.want)
		}
	}
}

// Every call tells KIFF its floor, beside its class, so the gate reads the
// tables as they are now.
func TestEveryCallCarriesItsClassFloor(t *testing.T) {
	p, err := realTool{"acmecrm", "ACMECRM_DELETE_LABEL", ""}.managed().params(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if p[ClassParam] != string(ClassDelete) || p[ClassFloorParam] != string(ClassIrreversible) {
		t.Errorf("class %v floor %v, want delete and irreversible", p[ClassParam], p[ClassFloorParam])
	}
}

// Invariant: a call whose Card limits its amount tells KIFF which argument the amount is under, so only a sum on it
// bounds the money; a tool with no amount argument, or one whose name is KIFF's own, names none
// Category: authority
// Attack: a Card capping a side number (a fee) is read as bounding a refund's amount, so a €900 refund runs on its own
// Refused: kiff_amount_arg is the tool's own AmountArg, sent only where the amount is placed under it
func TestACallNamesTheArgumentItsAmountIsUnder(t *testing.T) {
	tool := realTool{"stripe", "STRIPE_CREATE_REFUND", ""}.managed()
	tool.AmountArg = "amount_cents"
	p, err := tool.params(map[string]any{"amount_cents": json.Number("400")})
	if err != nil {
		t.Fatal(err)
	}
	if p[AmountArgParam] != "amount_cents" || p["amount_cents"] != int64(400) {
		t.Errorf("params %v, want the amount under amount_cents and its name", p)
	}
	for name, arg := range map[string]string{"no amount argument": "", "KIFF's own name": "kiff_class"} {
		tool.AmountArg = arg
		args := map[string]any{}
		if arg != "" {
			args[arg] = json.Number("400")
		}
		p, err := tool.params(args)
		if err != nil {
			t.Fatal(name, err)
		}
		if _, named := p[AmountArgParam]; named {
			t.Errorf("%s: named %v", name, p[AmountArgParam])
		}
	}
}

// Invariant: a class the contract doesn't list is gated and is its own floor: never ranked as a read, never lowered
// Category: authority
// Attack: a class no list holds reaches the gate or the floor ranked 0, so K4 reads it as ungated or a Card signs it as a write
// Refused: contract.ClassRank ranks it above money; Gated() is true and ClassFloor returns it unchanged
func TestAClassNotInTheContractIsTheStrictest(t *testing.T) {
	odd := Class("spend")
	if !odd.Gated() || odd.rank() <= ClassMoney.rank() || odd.known() {
		t.Errorf("%q: gated %v, rank %d, known %v", odd, odd.Gated(), odd.rank(), odd.known())
	}
	tool := realTool{"acmecrm", "ACMECRM_SPEND_POINTS", ""}.managed()
	for _, by := range []string{"", ClassByUnknown} {
		if f := tool.ClassFloor(odd, by); f != odd {
			t.Errorf("by %q: floor %q, want %q", by, f, odd)
		}
	}
}
