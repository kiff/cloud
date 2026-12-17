package cardwords

import (
	"errors"
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

func groupOf(lines []CategoryLine, category string) []string {
	var out []string
	for _, l := range lines {
		if l.Category == category && l.Door == "" {
			out = append(out, l.Group)
		}
	}
	return out
}

func count(n int64) []Aggregate {
	return []Aggregate{{Quantity: "count", Limit: n, Window: "calendar_day"}}
}

// Each category the Cards open has one line, in the group the Cards make
// true; the truth notes of the category lines, one case each.
func TestEachCategoryIsInTheGroupItsCardsMakeTrue(t *testing.T) {
	read := Grant{Action: "list_orders", Class: mandate.ClassRead}
	write := Grant{Action: "update_order", Class: mandate.ClassWrite}
	hand := Grant{Action: "browse_hand_ab12"}
	pay := Grant{Action: "browse_pay_ab12", Opens: []Opening{{Class: mandate.ClassMoney}}}
	refund := Grant{Action: "create_refund", Class: mandate.ClassMoney, Opens: []Opening{{Class: mandate.ClassMoney}}}
	mystery := Grant{Action: "mystery", Class: ""}
	for name, c := range map[string]struct {
		cards    []Card
		category string
		want     []string
	}{
		"within a count, a live category goes ahead": {[]Card{{OnExceed: "refuse", Grants: []Grant{read}, Aggregates: count(20)}}, CategoryRead, []string{GroupGoesAhead}},
		"a Card holding every call asks":             {[]Card{{OnExceed: "owner", Grants: []Grant{write}, Aggregates: count(0)}}, CategoryChange, []string{GroupAsksFirst}},
		"KIFF's gate asking every call asks":         {[]Card{{OnExceed: "refuse", Grants: []Grant{{Action: write.Action, Class: write.Class, EveryCallAsks: true}}, Aggregates: count(20)}}, CategoryChange, []string{GroupAsksFirst}},
		"one Card holding it of two holds it":        {[]Card{{OnExceed: "refuse", Grants: []Grant{write}, Aggregates: count(20)}, {OnExceed: "owner", Grants: []Grant{write}, Aggregates: count(0)}}, CategoryChange, []string{GroupAsksFirst}},
		"a Card refusing every call can't":           {[]Card{{OnExceed: "refuse", Grants: []Grant{write}, Aggregates: count(0)}}, CategoryChange, []string{GroupCant}},
		"identity hands to you, never goes ahead":    {[]Card{{OnExceed: "refuse", Grants: []Grant{hand}, Aggregates: count(20)}}, CategoryIdentity, []string{GroupHandsToYou}},
		"the browser's pay alone hands to you":       {[]Card{{OnExceed: "refuse", Grants: []Grant{pay}, Aggregates: count(20)}}, CategoryMoney, []string{GroupHandsToYou}},
		"the browser's pay held asks":                {[]Card{{OnExceed: "owner", Grants: []Grant{pay}, Aggregates: count(0)}}, CategoryMoney, []string{GroupAsksFirst}},
		"money opened runs within its figures":       {[]Card{{OnExceed: "refuse", Grants: []Grant{refund}, Aggregates: count(5)}}, CategoryMoney, []string{GroupGoesAhead}},
		"a money tool no Card opens money for can't": {[]Card{{OnExceed: "refuse", Grants: []Grant{{Action: "create_refund", Class: mandate.ClassMoney}}, Aggregates: count(5)}}, CategoryMoney, []string{GroupCant}},
		"an unclear tool held asks":                  {[]Card{{OnExceed: "owner", Grants: []Grant{mystery}, Aggregates: count(0)}}, CategoryUnclear, []string{GroupAsksFirst}},
		"an unclear tool shut can't":                 {[]Card{{OnExceed: "refuse", Grants: []Grant{mystery}, Aggregates: count(0)}}, CategoryUnclear, []string{GroupCant}},
		"no unclear tool: its line can't":            {[]Card{{OnExceed: "refuse", Grants: []Grant{read}, Aggregates: count(20)}}, CategoryUnclear, []string{GroupCant}},
		"closed is always under can't":               {[]Card{{OnExceed: "refuse", Grants: []Grant{read}, Aggregates: count(20)}}, CategoryClosed, []string{GroupCant}},
		"a category no Card opens has no line":       {[]Card{{OnExceed: "refuse", Grants: []Grant{read}, Aggregates: count(20)}}, CategoryChange, nil},
	} {
		lines, err := CategoryGroups(c.cards, nil, nil)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := groupOf(lines, c.category); !slices.Equal(got, c.want) {
			t.Errorf("%s: %s is %q, want %q", name, c.category, got, c.want)
		}
	}
	// A read-only money lookup is a read.
	lines, _ := CategoryGroups([]Card{{OnExceed: "refuse", Grants: []Grant{{Action: "get_balance", Class: mandate.ClassMoney}}, Aggregates: count(5)}}, map[string]bool{"get_balance": true}, nil)
	if got := groupOf(lines, CategoryRead); !slices.Equal(got, []string{GroupGoesAhead}) || groupOf(lines, CategoryMoney) != nil {
		t.Errorf("a read-only money lookup: %+v", lines)
	}
	// A tool no rule knows that runs unheld can't be put in words.
	if _, err := CategoryGroups([]Card{{OnExceed: "refuse", Grants: []Grant{mystery}, Aggregates: count(5)}}, nil, nil); !errors.Is(err, ErrUnclearUnheld) {
		t.Errorf("an unclear tool running unheld: %v", err)
	}
	// A door that replies has one line, a send: goes ahead on auto, asks on ask; one that doesn't reply has none.
	lines, _ = CategoryGroups([]Card{{OnExceed: "refuse", Grants: []Grant{read}, Aggregates: count(5)}},
		nil, []Door{{ID: "email", Replies: DoorAuto}, {ID: "sms", Replies: DoorAsk}, {ID: "web"}})
	var doors []CategoryLine
	for _, l := range lines {
		if l.Door != "" {
			doors = append(doors, l)
		}
	}
	if want := []CategoryLine{{Group: GroupGoesAhead, Category: CategorySend, Door: "email"}, {Group: GroupAsksFirst, Category: CategorySend, Door: "sms"}}; !slices.Equal(doors, want) {
		t.Errorf("doors: %+v", doors)
	}
}

// The closed line is the last cant line: "anything else" follows every
// category drawn under cant, and the unclear line.
func TestTheClosedLineIsLastOfCant(t *testing.T) {
	lines, err := CategoryGroups([]Card{
		{OnExceed: "refuse", Grants: []Grant{{Action: "update_order", Class: mandate.ClassWrite}, {Action: "mystery"}}, Aggregates: count(0)},
		{OnExceed: "refuse", Grants: []Grant{{Action: "create_refund", Class: mandate.ClassMoney}}, Aggregates: count(5)},
	}, nil, []Door{{ID: "email", Replies: DoorAsk}})
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for i, l := range lines {
		if l.Group == GroupCant {
			last = i
		}
	}
	if last < 0 || lines[last].Category != CategoryClosed || groupOf(lines, CategoryChange)[0] != GroupCant || groupOf(lines, CategoryMoney)[0] != GroupCant || groupOf(lines, CategoryUnclear)[0] != GroupCant {
		t.Errorf("lines: %+v", lines)
	}
}
