package gateway

import (
	"encoding/json"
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
