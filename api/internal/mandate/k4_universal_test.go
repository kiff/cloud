package mandate_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// K4's universal classes, with nothing carried over: a tool the gateway made
// irreversible because nothing says what it does ("unknown is closed") is
// refused on a Card that grants it by name until the Card opens that class
// for it, however long ago the Card was signed. Re-signed with the opening,
// the call passes the gate and still asks each time: the opening alone never
// runs it on its own.
// Category: authority
// Attack: a Card signed before every account was on the universal classes is used to run a tool they closed, by its grant's name alone
// Refused: category_closed, until every covering Card opens irreversible for the action; then owner_required, as any opened call without a count
func TestAClosedUnknownToolIsRefusedUntilTheCardIsSignedWithItsOpening(t *testing.T) {
	unknown := countedAsk(mandate.ClassIrreversible)

	signedBefore := homeCard("card_signed", 50000, 500000)
	if d, _ := mandate.Trial([]mandate.Mandate{signedBefore}, unknown, used(0), base); d.Outcome != mandate.OutcomeCategoryClosed || d.MandateID != signedBefore.ID {
		t.Errorf("a Card that grants the tool but never opened it: %+v", d)
	}

	resigned := homeCard("card_signed", 50000, 500000)
	resigned.Grants = append([]mandate.Grant(nil), resigned.Grants...)
	resigned.Grants[0].Opens = []mandate.Opening{{Class: mandate.ClassIrreversible}}
	if d, _ := mandate.Trial([]mandate.Mandate{resigned}, unknown, used(0), base); d.Outcome != mandate.OutcomeOwnerRequired {
		t.Errorf("re-signed with the opening, the call asks: %+v", d)
	}

	// Every covering Card must open it: one that doesn't still refuses it.
	other := homeCard("card_signed", 50000, 500000)
	other.ID = "card_not_resigned"
	if d, _ := mandate.Trial([]mandate.Mandate{resigned, other}, unknown, used(0), base); d.Outcome != mandate.OutcomeCategoryClosed || d.MandateID != other.ID {
		t.Errorf("two Cards, one not re-signed: %+v", d)
	}
}

// Nothing in the repository reads the removed switch or what only it fed: no
// code, script, workflow or doc names the per-account switch time, the
// carry-over or the Card revision time it compared. The names are built from
// parts so this file doesn't find itself.
func TestNothingReadsTheRemovedUniversalSwitch(t *testing.T) {
	gone := []string{"KIFF_K4_" + "UNIVERSAL", "Carried" + "Over", "Universal" + "Since", "Revised" + "At", "k4" + "Universal"}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".go", ".sh", ".yml", ".yaml", ".md", ".tf", ".json", ".toml":
		default:
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, name := range gone {
			if bytes.Contains(b, []byte(name)) {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s still names %s", rel, name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
