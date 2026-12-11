package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The key and wallet routes answer a 5xx with a fixed message: the store's
// error stays in the log. A caller's own mistake (a 4xx) is still worded.
func TestAFiveHundredFromTheKeyRoutesKeepsItsTextOut(t *testing.T) {
	secret := errors.New(`pq: relation "kiff_keys" does not exist`)
	rec := httptest.NewRecorder()
	writeJSONError(rec, http.StatusInternalServerError, secret)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "kiff_keys") || !strings.Contains(rec.Body.String(), `"internal_error"`) {
		t.Fatalf("a 500: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	writeJSONError(rec, http.StatusServiceUnavailable, secret)
	if strings.Contains(rec.Body.String(), "kiff_keys") {
		t.Fatalf("a 503 carries the store's error: %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	writeJSONError(rec, http.StatusBadRequest, errors.New("role must be lowercase"))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "role must be lowercase") {
		t.Fatalf("a 400: %d %s", rec.Code, rec.Body.String())
	}
}
