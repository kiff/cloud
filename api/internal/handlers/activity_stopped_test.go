package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/proposals"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: a call that its connection stopped part of the way is told as stopped by the connection, whatever its code, its sum or
// what the Card counts of it, and in every language; an app's own refusal is still the app's
// Category: truth
// Attack: the row says that the app refused it, beside the connection's English
// Refused: the line names the connection, says that what came before may have been done, and quotes nothing
func TestACallItsConnectionStoppedIsToldAsStopped(t *testing.T) {
	en := words.Of(words.EN)
	const english = "The tool returned an error."
	no := false
	for _, code := range []string{"page_changed", "may_place_an_order", "a_code_of_another_day"} {
		for _, counted := range []*bool{nil, &no} {
			for _, sum := range []*proposals.CallAmount{nil, {Value: "12", Unit: "EUR"}, {Value: "3", Unit: "calls"}} {
				row := &proposals.CallRow{Held: true}
				row.Amount = sum
				row.ToolOutcome = &tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, StoppedBy: "connection", Code: code, Message: english, Counted: counted}
				kind, detail := callExecuted(row, en)
				if kind != "not_done" || detail != "The connection stopped it part of the way. What came before may have been done, and nothing after it." {
					t.Errorf("%s: %s %q", code, kind, detail)
				}
				withoutConnectionText(row)
				if o := row.ToolOutcome; o.Message != "" || o.StoppedBy != "connection" || o.Code != code {
					t.Errorf("%s: a reader gets %+v", code, o)
				}
			}
		}
	}
	row := &proposals.CallRow{}
	row.ToolOutcome = &tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, Message: "No such record"}
	if _, detail := callExecuted(row, en); detail != en.AppRefusedCounts("No such record") {
		t.Errorf("the app's own refusal: %q", detail)
	}
}
