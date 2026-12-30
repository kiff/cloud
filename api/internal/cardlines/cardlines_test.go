package cardlines

import (
	"errors"
	"reflect"
	"slices"
	"strings"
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
		if got := CategoryOf(c.action, c.class, c.unknown, c.readOnly, false); got != c.want {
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
	lines, _ := Draw([]Tool{{Category: "change", Action: "edit", Shut: true}, {Category: "unclear", Shut: true}, {Category: "read", Action: "read"}})
	want := []Line{{Group: GoesAhead, Category: "read", Actions: []string{"read"}}, {Group: Cant, Category: "change", Actions: []string{"edit"}}, {Group: Cant, Category: "unclear"},
		{Group: Cant, Category: "closed"}}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("order:\n%+v\nwant\n%+v", lines, want)
	}
}

// Invariant: no line says of a kind of tool what isn't true of each tool in it
// Category: words
// Attack: a Card holds one tool that opens a page, which asks, and one that reads it, which doesn't; its owner signs "read or
// navigate: goes ahead" and is then asked before every page
// Refused: where a kind's tools don't all do the same, each has its own line, by its name, and the kind has none
func TestAKindOfToolNeverSpeaksForOneThatDoesOtherwise(t *testing.T) {
	open, read, find := Tool{Category: "read", Action: "Open", Name: "Open a page", Held: true}, Tool{Category: "read", Action: "read", Name: "Read a page"}, Tool{Category: "read", Action: "find", Name: "Find in a page"}
	unclear, closed := Line{Group: Cant, Category: "unclear"}, Line{Group: Cant, Category: "closed"}
	got, err := Draw([]Tool{open, read, find, {Category: "search", Action: "act", Name: "Search a site"}})
	want := []Line{{Group: GoesAhead, Category: "read", Tool: "Find in a page", Actions: []string{"find"}, Units: nil}, {Group: GoesAhead, Category: "read", Tool: "Read a page", Actions: []string{"read"}, Units: nil}, {Group: AsksFirst, Category: "read", Tool: "Open a page", Actions: []string{"open"}, Units: nil},
		{Group: GoesAhead, Category: "search", Tool: "", Actions: []string{"act"}, Units: nil}, unclear, closed}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("mixed: %+v %v\nwant %+v", got, err, want)
	}
	read.Held, find.Held = true, true
	if got, _ := Draw([]Tool{open, read, find}); !reflect.DeepEqual(got, []Line{{Group: AsksFirst, Category: "read", Tool: "", Actions: []string{"open", "read", "find"}, Units: nil}, unclear, closed}) {
		t.Errorf("all held: %+v; want one line for the kind", got)
	}
}

// Invariant: a line says something only of the tools it was drawn for
// Category: authority
// Attack: one payment tool was read as going ahead; another, read as asking, or one KIFF couldn't class then, is taken as told too
// Refused: only the line's own tools are told, and none by a line stored before lines named their tools
func TestALineSaysNothingOfAnotherTool(t *testing.T) {
	euros := map[string]string{"refund": "EUR", "payout": "EUR"}
	own := []Line{{Group: GoesAhead, Category: "money", Tool: "Refund", Actions: []string{"refund"}, Units: euros}, {Group: AsksFirst, Category: "money", Tool: "Pay out", Actions: []string{"payout"}, Units: euros}}
	kind := []Line{{Group: GoesAhead, Category: "money", Tool: "", Actions: []string{"refund"}, Units: euros}}
	for name, c := range map[string]struct {
		lines  []Line
		action string
		want   bool
	}{
		"its own line":                     {own, "Refund", true},
		"one that asks":                    {own, "payout", false},
		"its kind's line":                  {kind, "refund", true},
		"another beside its kind's line":   {kind, "payout", false},
		"a kind's line from before":        {[]Line{{Group: GoesAhead, Category: "money"}}, "payout", false},
		"a tool's line that names no tool": {[]Line{{Group: GoesAhead, Category: "money", Tool: "Refund"}}, "refund", false},
		"a kind's line that asks, before":  {[]Line{{Group: AsksFirst, Category: "money"}}, "payout", false},
		"another kind's line":              {[]Line{{Group: GoesAhead, Category: "read"}}, "payout", false},
		"read in another currency":         {[]Line{{Group: GoesAhead, Category: "money", Tool: "", Actions: []string{"refund"}, Units: map[string]string{"refund": "KWD"}}}, "refund", false},
		"read with no currency known":      {[]Line{{Group: GoesAhead, Category: "money", Tool: "", Actions: []string{"refund"}, Units: nil}}, "refund", false},
		"no lines":                         {nil, "payout", false},
	} {
		if got := Says(c.lines, GoesAhead, "money", c.action, "eur"); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// Invariant: a line names the apps it speaks for, and a delete is called one, each only where it's true of every call it speaks for
// Category: words
// Attack: a parent reads "change something: goes ahead" and can't tell that it's their calendar; or a delete that asks is told as a change that runs, or a line names one app and speaks for another
// Refused: a line over a tool whose app KIFF can't name, names none; apps whose tools differ are told apart
func TestALineNamesTheAppsItSpeaksFor(t *testing.T) {
	mail, date := Tool{Category: "read", Action: "read_mail", Name: "Read mail", App: "Outlook"}, Tool{Category: "change", Action: "add_event", Name: "Add an event", App: "Google Calendar"}
	row := Tool{Category: "change", Action: "add_row", Name: "Add a row", App: "Google Sheets"}
	held := func(t Tool) Tool { t.Held = true; return t }
	bin := Tool{Category: "change", Action: "bin", Name: "Delete an event", App: "Google Calendar", Deletes: true, Held: true}
	unnamed := Tool{Category: "change", Action: "own", Name: "Update a job"}
	rest := []Line{{Group: Cant, Category: "unclear"}, {Group: Cant, Category: "closed"}}
	for name, c := range map[string]struct {
		tools []Tool
		want  []Line
	}{
		"a parent's calendar": {[]Tool{mail, date}, []Line{{Group: GoesAhead, Category: "read", Apps: []string{"Outlook"}, Actions: []string{"read_mail"}},
			{Group: GoesAhead, Category: "change", Apps: []string{"Google Calendar"}, Actions: []string{"add_event"}}}},
		"two apps alike": {[]Tool{row, date}, []Line{{Group: GoesAhead, Category: "change", Apps: []string{"Google Calendar", "Google Sheets"}, Actions: []string{"add_row", "add_event"}}}},
		"two apps that differ": {[]Tool{held(row), date}, []Line{{Group: GoesAhead, Category: "change", Apps: []string{"Google Calendar"}, Actions: []string{"add_event"}},
			{Group: AsksFirst, Category: "change", Apps: []string{"Google Sheets"}, Actions: []string{"add_row"}}}},
		"a delete that asks": {[]Tool{date, bin}, []Line{{Group: GoesAhead, Category: "change", Apps: []string{"Google Calendar"}, Actions: []string{"add_event"}},
			{Group: AsksFirst, Category: "change", Act: Delete, Apps: []string{"Google Calendar"}, Actions: []string{"bin"}}}},
		"one it can't name": {[]Tool{date, unnamed}, []Line{{Group: GoesAhead, Category: "change", Actions: []string{"add_event", "own"}}}},
		"one app, two answers": {[]Tool{date, held(Tool{Category: "change", Action: "move", Name: "Move an event", App: "Google Calendar"})}, []Line{
			{Group: GoesAhead, Category: "change", Tool: "Add an event", Apps: []string{"Google Calendar"}, Actions: []string{"add_event"}},
			{Group: AsksFirst, Category: "change", Tool: "Move an event", Apps: []string{"Google Calendar"}, Actions: []string{"move"}}}},
	} {
		if got, err := Draw(c.tools); err != nil || !reflect.DeepEqual(got, append(c.want, rest...)) {
			t.Errorf("%s:\n%+v %v\nwant\n%+v", name, got, err, append(c.want, rest...))
		}
	}
}

// What a few calls of a tool would let out is said of its app and never of the tool, which has a line of its own; what's
// refused of them is what the closed line says of everything not listed, which is always there. A tool with no other calls
// keeps its line, by its name.
func TestWhatLeavesNamesNoToolThatHasALineOfItsOwn(t *testing.T) {
	shop := func(name, category string, held, shut bool) Tool {
		return Tool{Category: category, Action: name, Name: name, App: "Shop", Held: held, Shut: shut}
	}
	look := []Tool{shop("Look up", "read", false, false), shop("Look up", DataOut, false, true)}
	refund := []Tool{shop("Refund", "money", false, false), shop("Refund", DataOut, true, false)}
	link, room := shop("Make a link", DataOut, true, false), shop("Open the room", DataOut, false, true)
	const few = "asks_first:  of Shop for "
	for name, c := range map[string]struct {
		tools []Tool
		want  []string
	}{
		"a look, refused":                         {look, nil},
		"a refund that asks":                      {refund, []string{few + "refund"}},
		"a look and a refund":                     {slices.Concat(look, refund), []string{few + "refund"}},
		"a tool with no other calls, by its name": {[]Tool{link}, []string{"asks_first: Make a link of Shop for make a link"}},
		"beside a look, by its name":              {append(slices.Clone(look), link), []string{"asks_first: Make a link of Shop for make a link"}},
		"beside a refund, one that can't at all":  {append(slices.Clone(refund), room), []string{few + "refund", "cant: Open the room of Shop for open the room"}},
	} {
		lines, err := Draw(c.tools)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range lines {
			if l.Category == DataOut {
				got = append(got, l.Group+": "+l.Tool+" of "+strings.Join(l.Apps, "+")+" for "+strings.Join(l.Actions, "+"))
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if last := lines[len(lines)-1]; last.Group != Cant || last.Category != "closed" {
			t.Errorf("%s: nothing says that the rest can't: %+v", name, last)
		}
	}
}
