package gateway

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a row says whose record a look reads, in the four words there are, and no name stands in for it
// Category: authority
// Attack: a row of that kind with nothing, one twice or a word nobody has; the words on a row of another kind; a condition that would lower it
// Refused: the table isn't read, so the gateway doesn't start
func TestARowOfSomebodyElsesRecordSaysWhatOf(t *testing.T) {
	row := func(rest string) string {
		return `{"name": "ACME_GET_PAYSLIP", "class": "irreversible", "kind": "others_record"` + rest + `}`
	}
	for why, r := range map[string]string{
		"nothing said":      row(``),
		"an empty list":     row(`, "about": []`),
		"another word":      row(`, "about": ["salary"]`),
		"one of two":        row(`, "about": ["pay", "salary"]`),
		"one twice":         row(`, "about": ["pay", "pay"]`),
		"a condition":       row(`, "about": ["pay"], "condition": {"argument": "own", "equals": "yes", "then": "read"}`),
		"a link":            row(`, "about": ["pay"], "hands_out": "link"`),
		"a draft":           row(`, "about": ["pay"], "draft": true`),
		"who paid, and pay": row(`, "about": ["pay", "payer"]`),
		"a read":            `{"name": "ACME_GET_PAYSLIP", "class": "read", "kind": "others_record", "about": ["pay"]}`,
		"of another kind":   `{"name": "ACME_GET_PAYSLIP", "class": "irreversible", "kind": "irreversible", "about": ["pay"]}`,
		"of an open lookup": `{"name": "ACME_GET_PAYSLIP", "class": "read", "kind": "read", "about": ["pay"]}`,
	} {
		if err := withTables(t, map[string]string{"acme.json": table("acme", r)}); err == nil {
			t.Errorf("%s: the table was read", why)
		}
	}
	if err := withTables(t, map[string]string{"acme.json": table("acme", row(`, "about": ["health", "pay"]`), `{"name": "ACME_LIST_STAFF", "class": "read", "kind": "read"}`)}); err != nil {
		t.Fatal(err)
	}
	slip := Tool{Name: "ACME_GET_PAYSLIP", App: "acme", ReadOnly: true}
	c, args, _ := slip.CallClassBy(map[string]any{"about": "ids", "id": "7"})
	if c != ClassIrreversible || len(args) != 1 || args[contract.ClassArgAbout] != "pay health" {
		t.Errorf("a call that names its own: %s %v", c, args)
	}
	for why, said := range map[string]Tool{"its vendor doesn't say that it only reads": {Name: "ACME_GET_PAYSLIP", App: "acme"}, "a profile says money": {Name: "ACME_GET_PAYSLIP", App: "acme", ReadOnly: true, Money: true}} {
		if c := said.Class(); c != ClassMoney {
			t.Errorf("%s: %s", why, c)
		}
	}
	if o := slip.NarrowOpenings(); !slices.Equal(o, []NarrowOpening{{Argument: "about", Value: "pay health"}}) {
		t.Errorf("opened by %v", o)
	}
	if r := slip.ClassRecord(); r.Floor != string(ClassIrreversible) || r.Unknown || r.Unproved || r.HandsOut != "none" || r.Conditioned {
		t.Errorf("kept as %+v", r)
	}
	if c, args, _ := (Tool{Name: "ACME_LIST_STAFF", App: "acme", ReadOnly: true}).CallClassBy(nil); c != ClassRead || len(args) != 0 {
		t.Errorf("a list of names: %s %v", c, args)
	}
}

// The looks that answer somebody else's pay, ids, bank or health, as they were read. A row that loses its kind lets the look run.
func TestTheReviewedLooksAtSomebodyElsesRecord(t *testing.T) {
	want := map[string]string{
		"bexio BEXIO_GET_EMPLOYEE": "ids bank", "bexio BEXIO_LIST_EMPLOYEES": "ids bank",
		"bexio BEXIO_GET_EMPLOYEE_ABSENCE": "health", "bexio BEXIO_LIST_EMPLOYEE_ABSENCES": "health",
		"zoho-people ZOHO_PEOPLE_LIST_EMPLOYEE_SALARIES": "pay", "zoho-people ZOHO_PEOPLE_LIST_COMPENSATION_REVISIONS": "pay",
	}
	tablesOnce.Do(loadTables)
	for app, rows := range tables {
		for name, row := range rows {
			if at := app + " " + name; row.about != want[at] {
				t.Errorf("%s is about %q, want %q", at, row.about, want[at])
			}
		}
	}
	for at, about := range want {
		app, name, _ := strings.Cut(at, " ")
		tool := Tool{Name: "x", VendorTool: name, App: app, ReadOnly: true, Mode: ModeRelay}
		if c, args, _ := tool.CallClassBy(nil); c != ClassIrreversible || args[contract.ClassArgAbout] != about {
			t.Errorf("a call of %s: %s %v", at, c, args)
		}
	}
	if c := (Tool{Name: "x", VendorTool: "ZOHO_PEOPLE_GET_MY_COMPENSATION", App: "zoho-people", ReadOnly: true}).Class(); c != ClassRead {
		t.Errorf("the person's own pay: %s", c)
	}
}
