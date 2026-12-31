package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// Invariant: a row added to a sheet is a plain change only where KIFF holds the vendor to inserting it
// Category: authority
// Attack: a row "added" writes over the cells below a table, on a Card whose person was told that nothing is deleted; or a cell copied from a mail becomes a formula that sends the sheet's other cells away
// Refused: any way the value could be another's: the relay doesn't say what's sent, the schema doesn't list the value, the vendor marks it destructive, or a call sets it
func TestARowAddedIsntADeleteWhereNothingIsOverwritten(t *testing.T) {
	const listed = `{"type":"object","properties":{"spreadsheetId":{"type":"string"},"range":{"type":"string"},"values":{"type":"array"},"insertDataOption":{"type":"string","enum":["OVERWRITE","INSERT_ROWS"]},"valueInputOption":{"type":"string","enum":["RAW","USER_ENTERED"]}},"required":["spreadsheetId","range","valueInputOption","values"]}`
	// As a connection serves it that lets its agent say where and what, and nothing else.
	const narrowed = `{"type":"object","properties":{"spreadsheetId":{"type":"string"},"range":{"type":"string"},"values":{"type":"array"}},"additionalProperties":false}`
	const narrowedOpen = `{"type":"object","properties":{"spreadsheetId":{"type":"string"},"range":{"type":"string"},"values":{"type":"array"},"valueInputOption":{"type":"string","enum":["RAW","USER_ENTERED"]}},"additionalProperties":false}`
	add := func(change func(*Tool)) Tool {
		tool := Tool{App: "googlesheets", VendorTool: "GOOGLESHEETS_SPREADSHEETS_VALUES_APPEND", VendorArgs: true, InputSchema: json.RawMessage(listed)}
		change(&tool)
		return tool
	}
	for name, c := range map[string]struct {
		tool Tool
		want Class
	}{
		"KIFF holds it to inserting":        {add(func(*Tool) {}), ClassWrite},
		"its relay doesn't say what's sent": {add(func(t *Tool) { t.VendorArgs = false }), ClassDelete},
		"its schema doesn't list the choice": {add(func(t *Tool) {
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"insertDataOption":{"type":"string"}}}`)
		}), ClassDelete},
		"its schema lists only one of them": {add(func(t *Tool) {
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"insertDataOption":{"type":"string","enum":["INSERT_ROWS"]}}}`)
		}), ClassDelete},
		"its schema can't be read":        {add(func(t *Tool) { t.InputSchema = json.RawMessage(`{`) }), ClassDelete},
		"the vendor marks it destructive": {add(func(t *Tool) { t.DestructiveHint = true }), ClassDelete},
		"the relay sets something itself": {add(func(t *Tool) { t.VendorPins = []VendorPin{{}} }), ClassDelete},
		"its connection overwrites":       {add(func(t *Tool) { t.FixedArgs = json.RawMessage(`{"insertDataOption":"OVERWRITE"}`) }), ClassDelete},
		"its connection fixes nothing":    {add(func(t *Tool) { t.FixedArgs = json.RawMessage(`null`) }), ClassWrite},
		"narrowed, and its connection says what it fixes": {add(func(t *Tool) {
			t.InputSchema, t.FixedArgs = json.RawMessage(narrowed), json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"RAW"}`)
		}), ClassWrite},
		"narrowed of one, the other left open": {add(func(t *Tool) {
			t.InputSchema, t.FixedArgs = json.RawMessage(narrowedOpen), json.RawMessage(`{"insertDataOption":"INSERT_ROWS"}`)
		}), ClassWrite},
		"narrowed, and nothing said": {add(func(t *Tool) { t.InputSchema = json.RawMessage(narrowed) }), ClassDelete},
		"narrowed, and one of them said": {add(func(t *Tool) {
			t.InputSchema, t.FixedArgs = json.RawMessage(narrowed), json.RawMessage(`{"insertDataOption":"INSERT_ROWS"}`)
		}), ClassDelete},
		"narrowed, and a formula goes through": {add(func(t *Tool) {
			t.InputSchema, t.FixedArgs = json.RawMessage(narrowed), json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"USER_ENTERED"}`)
		}), ClassDelete},
		"one sheet is fixed beside them": {add(func(t *Tool) {
			t.InputSchema, t.FixedArgs = json.RawMessage(narrowed), json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"RAW","spreadsheetId":"s1"}`)
		}), ClassWrite},
		"one sheet is fixed, and nothing said of the row's": {add(func(t *Tool) {
			t.InputSchema, t.FixedArgs = json.RawMessage(narrowed), json.RawMessage(`{"spreadsheetId":"s1"}`)
		}), ClassDelete},
		"one of them is fixed again, inside another argument": {add(func(t *Tool) {
			t.InputSchema, t.FixedArgs = json.RawMessage(narrowed), json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"RAW","params.insertDataOption":"OVERWRITE"}`)
		}), ClassDelete},
		"one of them is fixed twice, by another spelling": {add(func(t *Tool) {
			t.InputSchema, t.FixedArgs = json.RawMessage(narrowed), json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"RAW","insert_data_option":"OVERWRITE"}`)
		}), ClassDelete},
		"what's said to be fixed isn't its text": {add(func(t *Tool) {
			t.InputSchema, t.FixedArgs = json.RawMessage(narrowed), json.RawMessage(`{"insertDataOption":["INSERT_ROWS"],"valueInputOption":"RAW"}`)
		}), ClassDelete},
		"what's said can't be read":     {add(func(t *Tool) { t.FixedArgs = json.RawMessage(`{`) }), ClassDelete},
		"another tool that writes over": {add(func(t *Tool) { t.VendorTool = "GOOGLESHEETS_UPDATE_VALUES_BATCH" }), ClassDelete},
	} {
		if got, _ := c.tool.ClassBy(); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	tool := add(func(*Tool) {})
	sent, err := tool.withFixed(map[string]any{"spreadsheetId": "s1", "range": "A1", "values": []any{[]any{"Urlaub"}}})
	if err != nil || sent["insertDataOption"] != "INSERT_ROWS" || sent["valueInputOption"] != "RAW" {
		t.Fatalf("sent %v, %v", sent, err)
	}
	for _, args := range []map[string]any{{"insertDataOption": "OVERWRITE"}, {"insertdataoption": "OVERWRITE"}, {"insert_data_option": "OVERWRITE"}, {"insertDataOption": nil},
		{"valueInputOption": "USER_ENTERED"}, {"value_input_option": "USER_ENTERED"}} {
		if sent, err := tool.withFixed(args); err == nil {
			t.Errorf("a call set it: %v sent as %v", args, sent)
		}
	}
	held := add(func(t *Tool) {
		t.InputSchema, t.FixedArgs = json.RawMessage(narrowed), json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"RAW"}`)
	})
	if sent, err := held.withFixed(map[string]any{"spreadsheetId": "s1", "range": "A1", "values": []any{}}); err != nil || sent["insertDataOption"] != "INSERT_ROWS" || sent["valueInputOption"] != "RAW" {
		t.Errorf("narrowed, sent %v, %v", sent, err)
	}
	if sent, err := held.withFixed(map[string]any{"insertDataOption": "OVERWRITE"}); err == nil {
		t.Errorf("narrowed, a call set it: %v", sent)
	}
	if d := tool.does(); len(d) != 1 || d[0].Fact != "plain" {
		t.Errorf("listed as %v", d)
	}
}

// Invariant: a row added whose text may run as a formula is called that on a Card, and is held as it was
// Category: honesty
// Attack: "Delete something" is signed for a step that takes nothing out, or a step that writes over cells is called a formula
// Refused: any way it could still write over cells, or the relay sets something KIFF doesn't see
func TestARowWithFormulasIsSaidAsOneAndHeldAsBefore(t *testing.T) {
	const both = `{"insertDataOption":"INSERT_ROWS","valueInputOption":"USER_ENTERED"}`
	tool := func(change func(*Tool)) Tool {
		t := Tool{App: "googlesheets", VendorTool: "GOOGLESHEETS_SPREADSHEETS_VALUES_APPEND", VendorArgs: true,
			InputSchema: json.RawMessage(`{"type":"object","properties":{"range":{"type":"string"},"values":{"type":"array"}},"additionalProperties":false}`), FixedArgs: json.RawMessage(both)}
		change(&t)
		return t
	}
	for name, c := range map[string]struct {
		tool Tool
		want bool
	}{
		"rows inserted, formulas let through": {tool(func(*Tool) {}), true},
		"one sheet fixed beside them": {tool(func(t *Tool) {
			t.FixedArgs = json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"USER_ENTERED","spreadsheetId":"s1"}`)
		}), true},
		"stored as it is": {tool(func(t *Tool) {
			t.FixedArgs = json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"RAW"}`)
		}), false},
		"cells written over": {tool(func(t *Tool) {
			t.FixedArgs = json.RawMessage(`{"insertDataOption":"OVERWRITE","valueInputOption":"USER_ENTERED"}`)
		}), false},
		"the insert not said": {tool(func(t *Tool) { t.FixedArgs = json.RawMessage(`{"valueInputOption":"USER_ENTERED"}`) }), false},
		"the insert said twice": {tool(func(t *Tool) {
			t.FixedArgs = json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"USER_ENTERED","insert_data_option":"OVERWRITE"}`)
		}), false},
		"one said again inside another argument": {tool(func(t *Tool) {
			t.FixedArgs = json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"USER_ENTERED","params.insertDataOption":"OVERWRITE"}`)
		}), false},
		"its relay doesn't say what's sent": {tool(func(t *Tool) { t.VendorArgs = false }), false},
		"the relay sets something itself":   {tool(func(t *Tool) { t.VendorPins = []VendorPin{{}} }), false},
		"the vendor marks it destructive":   {tool(func(t *Tool) { t.DestructiveHint = true }), false},
		"nothing fixed":                     {tool(func(t *Tool) { t.FixedArgs = nil }), false},
		"another tool that writes over":     {tool(func(t *Tool) { t.VendorTool = "GOOGLESHEETS_UPDATE_VALUES_BATCH" }), false},
	} {
		if got := c.tool.RunsText(); got != c.want || c.tool.ClassRecord().RunsText != c.want {
			t.Errorf("%s: said to run text %v, want %v", name, got, c.want)
		}
		if class, _ := c.tool.ClassBy(); c.want && class != ClassDelete {
			t.Errorf("%s: held as %s, want as it was, %s", name, class, ClassDelete)
		}
	}
	for want, f := range map[string]textRuns{
		"only a delete": {Fixed: map[string]string{"a": "b"}, Why: "w"}, "and why": {Fixed: map[string]string{"a": "b"}}, "plain text": {Fixed: map[string]string{"a": ""}, Why: "w"},
	} {
		class := ClassDelete
		if want == "only a delete" {
			class = ClassIrreversible
		}
		if got := f.fault(class); !strings.Contains(got, want) {
			t.Errorf("a runs_text that isn't one: %q, want %q", got, want)
		}
	}
}
