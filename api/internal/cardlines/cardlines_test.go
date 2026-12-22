package cardlines

import (
	"errors"
	"slices"
	"testing"
)

func TestCategoryOfReadsStructureOnly(t *testing.T) {
	for _, c := range []struct {
		action, class     string
		unknown, readOnly bool
		want              string
	}{
		{"stripe_refund_rfnd", "money", false, false, "money"},
		{"stripe_get_charge_rfnd", "money", false, true, "read"},
		{"gmail_reply_x1y2", "irreversible", false, false, "change"},
		{"notion_delete_x1y2", "delete", false, false, "change"},
		{"browse_product_data_4vxj", "read", false, false, "read"},
		{"browse_act_4vxj", "irreversible", false, false, "search"},
		{"browse_pay_4vxj", "money", false, false, "money"},
		{"browse_hand_4vxj", "", false, false, "identity"},
		{"acme_thing", "write", true, false, "unclear"},
		{"acme_other", "", false, false, "unclear"},
	} {
		if got := CategoryOf(c.action, c.class, c.unknown, c.readOnly); got != c.want {
			t.Errorf("%s (%s): got %s, want %s", c.action, c.class, got, c.want)
		}
	}
}

// Each category the Cards open has one line, in the group the Cards make
// true; the truth notes of the category lines, one case each.
func TestDrawPutsEachCategoryInTheGroupItsCardsMakeTrue(t *testing.T) {
	groupOf := func(lines []Line, c string) []string {
		var out []string
		for _, l := range lines {
			if l.Category == c {
				out = append(out, l.Group)
			}
		}
		return out
	}
	for name, c := range map[string]struct {
		tools    []Tool
		category string
		want     []string
	}{
		"running within its figures, a live category goes ahead": {[]Tool{{Category: "read"}}, "read", []string{GoesAhead}},
		"held, it asks":  {[]Tool{{Category: "change", Held: true}}, "change", []string{AsksFirst}},
		"shut, it can't": {[]Tool{{Category: "change", Shut: true}}, "change", []string{Cant}},
		"one tool held and one running: a line for each": {[]Tool{{Category: "change", Held: true}, {Category: "change"}}, "change", []string{GoesAhead, AsksFirst}},
		"one held and one shut: a line for each":         {[]Tool{{Category: "change", Held: true}, {Category: "change", Shut: true}}, "change", []string{AsksFirst, Cant}},
		"not live, it never goes ahead":                  {[]Tool{{Category: DataOut}}, DataOut, []string{AsksFirst}},
		"identity hands to you":                          {[]Tool{{Category: Identity}}, Identity, []string{HandsToYou}},
		"the browser's pay alone hands to you":           {[]Tool{{Category: "money", Pay: true}}, "money", []string{HandsToYou}},
		"the browser's pay held asks":                    {[]Tool{{Category: "money", Pay: true, Held: true}}, "money", []string{AsksFirst}},
		"the browser's pay beside a refund that runs":    {[]Tool{{Category: "money", Pay: true}, {Category: "money"}}, "money", []string{GoesAhead, HandsToYou}},
		"an unclear tool held asks":                      {[]Tool{{Category: "unclear", Held: true}}, "unclear", []string{AsksFirst}},
		"an unclear tool shut can't":                     {[]Tool{{Category: "unclear", Shut: true}}, "unclear", []string{Cant}},
		"no unclear tool: its line can't":                {[]Tool{{Category: "read"}}, "unclear", []string{Cant}},
		"closed is always under can't":                   {[]Tool{{Category: "read"}}, "closed", []string{Cant}},
		"a category no Card opens has no line":           {[]Tool{{Category: "read"}}, "change", nil},
	} {
		lines, err := Draw(c.tools)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := groupOf(lines, c.category); !slices.Equal(got, c.want) {
			t.Errorf("%s: %s is %q, want %q", name, c.category, got, c.want)
		}
	}
	if _, err := Draw([]Tool{{Category: "unclear"}}); !errors.Is(err, ErrUnclearUnheld) {
		t.Errorf("an unclear tool running unheld: %v", err)
	}
	// The closed line is the last line, after the shut categories and the
	// unclear one.
	lines, _ := Draw([]Tool{{Category: "change", Shut: true}, {Category: "unclear", Shut: true}, {Category: "read"}})
	want := []Line{{Group: GoesAhead, Category: "read"}, {Group: Cant, Category: "change"}, {Group: Cant, Category: "unclear"},
		{Group: Cant, Category: "closed"}}
	if !slices.Equal(lines, want) {
		t.Errorf("order:\n%+v\nwant\n%+v", lines, want)
	}
}

// Invariant: no line says of a kind of tool what isn't true of each tool in it
// Category: words
// Attack: a Card holds one tool that opens a page, which asks, and one that reads it, which doesn't; its owner signs "read or
// navigate: goes ahead" and is then asked before every page
// Refused: where a kind's tools don't all do the same, each has its own line, by its name, and the kind has none
func TestAKindOfToolNeverSpeaksForOneThatDoesOtherwise(t *testing.T) {
	open, read, find := Tool{Category: "read", Name: "Open a page", Held: true}, Tool{Category: "read", Name: "Read a page"}, Tool{Category: "read", Name: "Find in a page"}
	got, err := Draw([]Tool{open, read, find, {Category: "search", Name: "Search a site"}})
	want := []Line{{GoesAhead, "read", "Find in a page"}, {GoesAhead, "read", "Read a page"}, {AsksFirst, "read", "Open a page"},
		{GoesAhead, "search", ""}, {Cant, "unclear", ""}, {Cant, "closed", ""}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("mixed: %+v %v\nwant %+v", got, err, want)
	}
	read.Held, find.Held = true, true
	if got, _ := Draw([]Tool{open, read, find}); !slices.Equal(got, []Line{{AsksFirst, "read", ""}, {Cant, "unclear", ""}, {Cant, "closed", ""}}) {
		t.Errorf("all held: %+v; want one line for the kind", got)
	}
}
