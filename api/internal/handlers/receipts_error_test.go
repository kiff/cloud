package handlers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/receipt"
)

// brokenReceipts is a receipt store whose reads fail with a database's own
// words.
type brokenReceipts struct{ receipt.Store }

var errReceiptsDB = errors.New(`pq: relation "receipts_secret" does not exist`)

func (brokenReceipts) Get(context.Context, string, string) (receipt.Receipt, error) {
	return receipt.Receipt{}, errReceiptsDB
}

func (brokenReceipts) List(context.Context, string, int) ([]receipt.Receipt, error) {
	return nil, errReceiptsDB
}

// The receipts list and get routes answer a store failure with a 500 and
// the fixed body: the database's words stay in the log.
func TestReceiptsHandler_AStoreFailureKeepsItsTextOut(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	handlers.NewReceiptsHandler(brokenReceipts{receipt.NewMemoryStore()}).Register(mux)
	for _, path := range []string{"/v1/receipts", "/v1/receipts/trace-001"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(t, "GET", path, "ten-A"))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s: status %d, want 500", path, rec.Code)
		}
		if body := rec.Body.String(); strings.Contains(body, "receipts_secret") || !strings.Contains(body, `"internal_error"`) {
			t.Fatalf("%s: answered %s", path, body)
		}
	}
}
