package cardwords

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// A read the person signed on a tool no rule knows says so on the Card, and
// says what KIFF does with it: it runs on its own only where the grant opens
// it and the owner's count on the Card counts its calls (KIFF's own ceiling
// never does); anywhere else it asks each time. A read
// below anything but irreversible has no words, so no Card signs it.
// Category: authority
// Attack: a Card lowers an unknown tool to a read in silence, or says it runs on its own when nothing counts it
// Refused: the Card's line names the read, and says it asks each time unless the grant is opened and counted
func TestAPersonsReadIsWordedOnTheCard(t *testing.T) {
	w := words.Of(words.EN)
	g := Grant{Action: "STRIPE_API_DETAILS", Kind: mandate.ClassRead, Class: mandate.ClassIrreversible,
		Opens: []Opening{{Class: mandate.ClassIrreversible}}}
	counted := Card{Grants: []Grant{g}, Aggregates: []Aggregate{{Quantity: "count", Limit: 20, Window: "calendar_day"}}}
	line, err := youSaid(g, "Stripe details", counted, w)
	if err != nil || line != "You said “Stripe details” only reads. It runs on its own, for this job." {
		t.Errorf("opened and counted: %q, %v", line, err)
	}
	for name, c := range map[string]Card{
		"no count":                {Grants: []Grant{g}},
		"count per item":          {Grants: []Grant{g}, Aggregates: []Aggregate{{Quantity: "count", Limit: 20, Window: "calendar_day", Per: "customer"}}},
		"a count of 0":            {Grants: []Grant{g}, Aggregates: []Aggregate{{Quantity: "count", Limit: 0, Window: "calendar_day"}}},
		"only KIFF's own ceiling": {Grants: []Grant{g}, Aggregates: []Aggregate{{Quantity: "count", Limit: mandate.GuardLimit, Window: "calendar_day", Origin: string(mandate.OriginGuard)}}},
	} {
		if line, err := youSaid(g, "Stripe details", c, w); err != nil || line != "You said “Stripe details” only reads. It asks you each time." {
			t.Errorf("%s: %q, %v", name, line, err)
		}
	}
	unopened := g
	unopened.Opens = nil
	if line, _ := youSaid(unopened, "Stripe details", counted, w); line != "You said “Stripe details” only reads. It asks you each time." {
		t.Errorf("not opened: %q", line)
	}
	if !Worded(mandate.ClassRead, mandate.ClassIrreversible) {
		t.Error("a read lowered from irreversible has no words")
	}
	for _, class := range []string{mandate.ClassDelete, mandate.ClassMoney, mandate.ClassWrite} {
		if Worded(mandate.ClassRead, class) {
			t.Errorf("a read lowered from %s has words", class)
		}
	}
	// Every language that says a lowered kind in its own words says a
	// person's read in them too.
	en := words.Of(words.EN).KindYouSaidOnlyReads("X")
	enNoDelete := words.Of(words.EN).KindYouSaidNoDelete("X")
	codes := append([]words.Lang{}, words.All...)
	for code := range words.EmailMore {
		codes = append(codes, words.Lang(code))
	}
	codes = append(codes, "pt-BR")
	for _, code := range codes {
		if code == words.EN || words.Of(code).KindYouSaidNoDelete("X") == enNoDelete {
			continue
		}
		if f := words.Of(code).KindYouSaidOnlyReads; f == nil || f("X") == en {
			t.Errorf("%s says a person's read in English", code)
		}
	}
}

// The opening a person's read needs says why it's there, right after the
// read's own line: KIFF can't check that the tool only reads. Never the
// generic "May do what can't be undone" there, which reads as if saying "it
// only reads" opened the Card wider. An opening on a tool the person didn't
// lower, or one no review proves, keeps its own line.
// Category: authority
// Attack: the person signs "it only reads" under a line that reads as the pick opening what can't be undone
// Refused: the opening reads that KIFF can't check the read, between the read's line and the count
func TestAPersonsReadOpeningSaysWhy(t *testing.T) {
	w := words.Of(words.EN)
	g := Grant{Action: "STRIPE_API_DETAILS", Title: "Stripe details", Kind: mandate.ClassRead, Class: mandate.ClassIrreversible,
		Opens: []Opening{{Class: mandate.ClassIrreversible}}}
	count := []Aggregate{{Quantity: "count", Limit: 50, Window: "calendar_day"}}
	lines, err := Lines(Card{Grants: []Grant{g}, Aggregates: count}, nil, w)
	if err != nil {
		t.Fatal(err)
	}
	said, opening := -1, -1
	for i, l := range lines {
		switch l {
		case "You said “Stripe details” only reads. It runs on its own, for this job.":
			said = i
		case w.OpensSaidRead("50 calls a day"):
			opening = i
		case w.OpensIrreversible:
			t.Errorf("the generic opening line beside a person's read: %q", lines)
		}
	}
	if said < 0 || opening != said+1 || opening == len(lines)-1 {
		t.Errorf("the read's line, then why it's opened, then the count: %q", lines)
	}
	if want := "50 calls a day, on your word only: KIFF can't check that it only reads, and anything more it does may not be undone"; opening < 0 || lines[opening] != want {
		t.Errorf("the read's opening: %q", lines)
	}
	// With no count, the read asks each time, and its opening reads as any other.
	if lines, _ := Lines(Card{Grants: []Grant{g}}, nil, w); !contains(lines, w.OpensIrreversible) {
		t.Errorf("a person's read with no count: %q", lines)
	}

	known := g
	known.Kind = ""
	if lines, _ := Lines(Card{Grants: []Grant{known}, Aggregates: count}, nil, w); !contains(lines, w.OpensIrreversible) || contains(lines, w.OpensSaidRead("50 calls a day")) {
		t.Errorf("an opening on a kind nobody lowered: %q", lines)
	}
	unproved := g
	unproved.Opens = []Opening{{Class: mandate.ClassIrreversible, Unproved: true}}
	if lines, _ := Lines(Card{Grants: []Grant{unproved}, Aggregates: count}, nil, w); !contains(lines, w.OpensUnproved) || contains(lines, w.OpensSaidRead("50 calls a day")) {
		t.Errorf("an unproved tool's opening: %q", lines)
	}
	// A count per item doesn't answer the read's calls (countsCalls): it asks
	// each time, so its opening reads as any other.
	perItem := []Aggregate{{Quantity: "count", Limit: 20, Window: "calendar_day", Per: "customer"}}
	if lines, _ := Lines(Card{Grants: []Grant{g}, Aggregates: perItem}, nil, w); !contains(lines, w.OpensIrreversible) || slices.ContainsFunc(lines, isSaidRead) {
		t.Errorf("a person's read with only a count per item: %q", lines)
	}
	// A read that isn't lowered (its class is a read) isn't the person's read.
	notLowered := g
	notLowered.Class = mandate.ClassRead
	if lines, _ := Lines(Card{Grants: []Grant{notLowered}, Aggregates: count}, nil, w); slices.ContainsFunc(lines, isSaidRead) {
		t.Errorf("a read nobody lowered reads the person's read's opening: %q", lines)
	}
	undoable := g
	undoable.Kind = mandate.ClassWrite
	if lines, _ := Lines(Card{Grants: []Grant{undoable}, Aggregates: count}, nil, w); contains(lines, w.OpensSaidRead("50 calls a day")) {
		t.Errorf("a write the person said can be undone reads the read's opening: %q", lines)
	}
	// Every language that says a person's read in its own words says its
	// opening in them too, with the count once.
	codes := append([]words.Lang{}, words.All...)
	for code := range words.EmailMore {
		codes = append(codes, words.Lang(code))
	}
	enLine := w.OpensSaidRead("<count>")
	for _, code := range codes {
		lw := words.Of(code)
		if code != words.EN && lw.KindYouSaidOnlyReads("X") == w.KindYouSaidOnlyReads("X") {
			continue
		}
		f := lw.OpensSaidRead
		if f == nil {
			t.Errorf("%s: no line for a person's read's opening", code)
			continue
		}
		if l := f("<count>"); strings.Count(l, "<count>") != 1 || (code != words.EN && l == enLine) {
			t.Errorf("%s: the read's opening is %q", code, l)
		}
	}
}

// isSaidRead is whether a line is the person's read's opening, whatever its
// count.
func isSaidRead(line string) bool {
	return strings.HasSuffix(line, words.Of(words.EN).OpensSaidRead(""))
}

func contains(lines []string, s string) bool {
	for _, l := range lines {
		if l == s {
			return true
		}
	}
	return false
}
