package gateway

import "testing"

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
