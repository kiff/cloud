package connection

import (
	"reflect"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Each tool a job's yes gives is connected whole as KIFF writes it: tafs cloud's own, at one address, its permits for that
// address, a look said to be one and an act never.
func TestCoachsToolsAreConnectedAsKIFFWritesThem(t *testing.T) {
	const at = "https://tafs.example/v1/mcp"
	var signed []string
	looks := map[string]bool{"tafs_state": true, "taf_run": true, "taf_check": true, "taf_estimate": true}
	for _, g := range contract.CoachWithJob() {
		signed = append(signed, g.Tool)
	}
	got := coachAsWritten(signed, at)
	if len(got) != len(signed) || checkBatch(got) != "" {
		t.Fatalf("%d of %d: %s", len(got), len(signed), checkBatch(got))
	}
	for i, one := range got {
		want := batchConnection{createRequest: createRequest{Name: signed[i], Tool: signed[i], URL: at, Audience: at, Mode: "verify", Control: true, IdempotencyArg: "tafs_op", ReadOnly: looks[signed[i]]}}
		if !reflect.DeepEqual(one, want) {
			t.Errorf("%+v, want %+v", one, want)
		}
	}
}
