package handlers

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: the tools a Card's lines name are the tools it grants, each once, in the group where its own calls go
// Category: truth, authority
// Attack: a yes covers a tool that no line names; a tool stands under "goes ahead" and under "asks" at once; or a line names one that no
// Card grants
// Refused: each granted tool is named once, where its own kind's line stands; one that no line speaks for leaves the list unsaid
func TestTheToolsNamedAreTheToolsGranted(t *testing.T) {
	tools := []cardlines.Tool{
		{Category: "read", Action: "mail_list", Name: "List mails", App: "Outlook"},
		{Category: "read", Action: "cal_find", Name: "Find an event", App: "Calendar"},
		{Category: "change", Action: "cal_add", Name: "Add an event", App: "Calendar"},
		{Category: cardlines.DataOut, Action: "cal_add", Name: "Add an event", App: "Calendar", Held: true},
		{Category: "send", Action: "mail_send", Name: "Send a mail", App: "Outlook", Held: true},
	}
	drawn, err := cardlines.Draw(tools)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]string{"mail_list": "List mails", "cal_find": "Find an event", "cal_add": "Add an event", "mail_send": "Send a mail", "gone": "Delete all"}
	w := words.Of(words.EN)
	view := func() map[string]any {
		var lines []map[string]any
		for _, l := range drawn {
			lines = append(lines, map[string]any{"group": l.Group, "category": l.Category, "words": "x"})
		}
		return map[string]any{"category_lines": lines}
	}
	v := view()
	if !withTools(v, drawn, []string{"mail_list", "cal_find", "CAL_ADD", "cal_add", "mail_send"}, titles, w) {
		t.Fatal("not said")
	}
	got, order := map[string]string{}, []string{}
	for _, l := range v["category_lines"].([]map[string]any) {
		order = append(order, l["group"].(string))
		if l["category"] == toolsCategory {
			got[l["group"].(string)] = l["words"].(string)
			if l["folded"] != true {
				t.Errorf("the names stand on top: %v", l)
			}
		}
	}
	if len(got) != 2 || got["goes_ahead"] != strings.Join([]string{"List mails", "Find an event", "Add an event"}, w.ListSep) || got["asks_first"] != "Send a mail" {
		t.Errorf("named %v", got)
	}
	if i, j := slices.Index(order, "asks_first"), slices.Index(order, "cant"); i < 0 || j >= 0 && j < i {
		t.Errorf("the groups' order is lost: %v", order)
	}
	v = view()
	if before := len(v["category_lines"].([]map[string]any)); withTools(v, drawn, []string{"mail_list", "elsewhere"}, titles, w) || len(v["category_lines"].([]map[string]any)) != before {
		t.Error("a tool that no line speaks for is covered, and nothing says so")
	}
	// One that has a line of its own by its name isn't said again.
	apart, err := cardlines.Draw([]cardlines.Tool{
		{Category: "change", Action: "a", Name: "Add a note", App: "CRM"}, {Category: "change", Action: "b", Name: "Remove a note", App: "CRM", Held: true}})
	if err != nil {
		t.Fatal(err)
	}
	v = map[string]any{"category_lines": []map[string]any{{"group": "goes_ahead", "category": "change", "words": "Add a note: goes ahead"}}}
	if !withTools(v, apart, []string{"a", "b"}, map[string]string{"a": "Add a note", "b": "Remove a note"}, w) || len(v["category_lines"].([]map[string]any)) != 1 {
		t.Errorf("said twice: %v", v)
	}
}
