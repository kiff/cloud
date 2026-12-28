package mandate_test

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// TestPostgres_ACallThatDidNothingLeavesThePersonsCount is the memory store's case on the store that people's Cards are in.
func TestPostgres_ACallThatDidNothingLeavesThePersonsCount(t *testing.T) {
	p := requirePostgres(t)
	seedTenant(t, p, "t-what-was-done")
	mandate.CountOfWhatWasDoneForTest(t, mandate.NewPostgresStore(p), "t-what-was-done")
}
