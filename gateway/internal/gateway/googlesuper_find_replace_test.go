package gateway

import "testing"

// Find and replace overwrites every matching cell, across the whole
// spreadsheet when no range is given. The Sheets toolkit's tool has its row;
// the same tool served through the combined Google toolkit has none and, read
// as read-only, classes as a plain read.
func TestAGooglesuperFindReplaceClassesAsTheSheetsOneDoes(t *testing.T) {
	sheets := realTool{"googlesheets", "GOOGLESHEETS_FIND_REPLACE", ""}.managed()
	for _, readOnly := range []bool{false, true} {
		sheets.ReadOnly = readOnly
		want, wantBy := sheets.ClassBy()
		tool := realTool{"googlesuper", "GOOGLESUPER_FIND_REPLACE", ""}.managed()
		tool.ReadOnly = readOnly
		got, by := tool.ClassBy()
		if got != want || tool.ClassFloor(got, by) != sheets.ClassFloor(want, wantBy) {
			t.Errorf("readOnly %v: class %v by %q floor %v; the Sheets tool classes %v floor %v", readOnly, got, by, tool.ClassFloor(got, by), want, sheets.ClassFloor(want, wantBy))
		}
	}
}
