package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a tool reads as needed for what its owner asked only where it does nothing but look, for a tool on the same card
// that they asked for themselves
// Category: truth, and the yes
// Attack: a change, a message, a payment, a look that lets something out or one KIFF doesn't know is said to be needed; or a look is
// said to be needed for another idea of the assistant's
// Refused: each reads as the assistant's suggestion; what's said for no rule of the draft's, for itself, or of a limit, isn't taken
func TestOnlyALookReadsAsNeededForWhatWasAsked(t *testing.T) {
	look := tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true}
	lets := look
	lets.HandsOut, lets.HandsOutEvery = true, true
	some := look
	some.HandsOut = true
	const forRefund = `{"tool":"%","for":{"tool":"refund"}}`
	for name, c := range map[string]struct {
		read   tooloutcome.ToolClass
		tool   string // the one that's marked
		marks  string // beside it
		needed bool
	}{
		"a look for a refund they asked for":         {read: look, tool: "read", needed: true},
		"a look for a refund that was an idea too":   {read: look, tool: "read", marks: `,{"tool":"refund"}`},
		"a look whose every call lets something out": {read: lets, tool: "read"},
		"one that this card lets look, and no more":  {read: some, tool: "read", needed: true},
		"a tool KIFF doesn't know":                   {read: tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true, HandsOutRead: true}, tool: "read"},
		"a message":                                  {read: look, tool: "post"},
		"a change":                                   {read: look, tool: "move"},
		"a payment, for the look that they asked of": {read: look, tool: "refund"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
				"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
				"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
				"move_stock":    tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
				"read_charge":   c.read,
			}))
			each := "runs"
			if c.read.Unknown {
				each = "asks" // the only way KIFF takes such a tool
			}
			d := draftOfFour(t, r, each)
			mark := strings.ReplaceAll(forRefund, "%", c.tool)
			if c.tool == "refund" {
				mark = `{"tool":"refund","for":{"tool":"read"}}`
			}
			rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+fmtAny(d["id"])+"/complete",
				json.RawMessage(`{"version":`+mustJSON(t, d["version"])+`,"suggested":[`+mark+c.marks+`]}`))
			var out map[string]any
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if rr.Code != http.StatusOK {
				t.Fatalf("completed: %d %v", rr.Code, out)
			}
			title := strings.ReplaceAll(map[string]string{"read": "read_charge", "post": "post_message", "move": "move_stock", "refund": "refund_charge"}[c.tool], "_", " ")
			want, not := "Coach's suggestion: "+title, "Needed for what you asked: "+title
			if c.needed {
				want, not = not, want
			}
			at := func(words string) int {
				return slices.IndexFunc(jsonObjects(out["category_lines"]), func(l map[string]any) bool { return l["words"] == words })
			}
			if at(want) < 0 || at(not) >= 0 {
				t.Fatalf("want %q and not %q: %s", want, not, mustJSON(t, out["category_lines"]))
			}
			// The mark that an app or a server reads says the same as the words, and what the Cards hold keeps whose idea it was.
			if marked := jsonObjects(out["category_lines"])[at(want)]["suggested"] == true; marked == c.needed {
				t.Errorf("the line is marked as a suggestion: %v", marked)
			}
			if !strings.Contains(mustJSON(t, out["terms"]), mustJSON(t, want)) {
				t.Errorf("it's no term of its Card: %v", out["terms"])
			}
		})
	}
	// The tool it's for has to be on this card: one that a Card in force holds is no reason that its owner can read here.
	marks := markedRules{tools: map[string]bool{"look": true}, needs: map[string][]string{"look": {"refund"}}}
	lines := []cardlines.Line{{Category: "read", Group: cardlines.GoesAhead, Actions: []string{"look"}}}
	if !marks.needed("look", map[string]bool{"look": true, "refund": true}, lines) || marks.needed("look", map[string]bool{"look": true}, lines) {
		t.Error("a look is for what isn't on the card")
	}
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
		"move_stock":    tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
		"read_charge":   look,
	}))
	d := draftOfFour(t, r, "runs")
	for _, bad := range []string{
		`{"tool":"read","for":{"tool":"gone"}}`, `{"tool":"read","for":{"tool":"read"}}`, `{"tool":"refund","limit":0,"for":{"tool":"read"}}`,
		`{"tool":"read","kinds":true,"for":{"tool":"refund"}}`, `{"tool":"read","for":{"tool":"refund"}},{"tool":"read"}`,
	} {
		if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+fmtAny(d["id"])+"/complete",
			json.RawMessage(`{"version":`+mustJSON(t, d["version"])+`,"suggested":[`+bad+`]}`)); rr.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, rr.Code, rr.Body.String())
		}
	}
}

// Invariant: "needed" is worked out for each card from what that card lets its tool do, and stays with none
// Category: truth, and the yes
// Attack: a tool that only looked on the card its owner knows lets something out on the next one, and is called needed there still
// Refused: it reads as the assistant's suggestion on that one, though the same mark is sent for it
func TestNeededIsSaidAnewOnEachCard(t *testing.T) {
	some := tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOut: true, HandsOutRead: true}
	tools := classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
		"move_stock":    tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
		"read_charge":   some,
	}
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(tools))
	read := func() string {
		d := draftOfFour(t, r, "runs")
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+fmtAny(d["id"])+"/complete",
			json.RawMessage(`{"version":`+mustJSON(t, d["version"])+`,"suggested":[{"tool":"read","for":{"tool":"refund"}}]}`))
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		if rr.Code != http.StatusOK {
			t.Fatalf("completed: %d %v", rr.Code, out)
		}
		return mustJSON(t, []any{out["category_lines"], out["terms"]})
	}
	const needed, suggested = "Needed for what you asked: read charge", "Coach's suggestion: read charge"
	if said := read(); !strings.Contains(said, needed) || strings.Contains(said, suggested) {
		t.Fatalf("the card that refuses what lets something out: %s", said)
	}
	lets := some
	lets.HandsOutEvery = true
	tools["read_charge"] = lets
	if said := read(); strings.Contains(said, needed) || !strings.Contains(said, suggested) {
		t.Errorf("the next card, where each call does: %s", said)
	}
	tools["read_charge"] = some
	if said := read(); !strings.Contains(said, needed) || strings.Contains(said, suggested) {
		t.Errorf("and one after it, where it only looks again: %s", said)
	}
}

// draftOfFour is a draft whose rules are for a refund, a look (what each of its calls does), a message and a change.
func draftOfFour(t *testing.T, r *draftRig, look string) map[string]any {
	t.Helper()
	rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", json.RawMessage(`{"agent_id":"new","label":"New",
		"actions":[{"tool":"refund","action":"refund_charge"},{"tool":"read","action":"read_charge"},{"tool":"post","action":"post_message"},{"tool":"move","action":"move_stock"}],
		"rules":[{"tool":"refund","each_call":"runs","limits":[{"of":"sum(amount)","most":2000,"currency":"EUR","window":"calendar_day","past":"asks"}]},
			{"tool":"read","each_call":"`+look+`"},{"tool":"post","each_call":"runs"},{"tool":"move","each_call":"runs","limits":[{"of":"sum(quantity)","most":5,"window":"calendar_day","past":"refused"}]}]}`))
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if rr.Code != http.StatusCreated {
		t.Fatalf("drafted: %d %v", rr.Code, out)
	}
	return out
}
