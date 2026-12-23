package auth

import (
	"strconv"
	"strings"
	"testing"
)

// Every column a device is read with has its value where one is kept, with no database to say so: an insert one value
// short is refused by Postgres alone, and one of the two runs as the API starts.
func TestADevicesInsertHasAValueForEachColumn(t *testing.T) {
	columns, args := len(strings.Split(sqlDeviceColumns, ",")), len(insertedDevice(ApprovalDevice{}))
	_, values, _ := strings.Cut(sqlInsertDevice, "VALUES (")
	given := strings.Count(strings.ReplaceAll(values, "NULLIF($7, '')", "$7"), ",") + 1
	if given != columns || !strings.Contains(values, "$"+strconv.Itoa(args)+")") || strings.Contains(values, "$"+strconv.Itoa(args+1)) {
		t.Errorf("%d columns, %d values, %d arguments: %s", columns, given, args, values)
	}
}
