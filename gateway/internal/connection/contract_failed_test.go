package connection

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// A change whose contract KIFF couldn't save is answered 503, to try again, with none of KIFF's own words; one that it refused is
// answered with the refusal, as before.
func TestAContractThatCouldntBeSavedSaysToTryAgain(t *testing.T) {
	answer := func(refused int, err error) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		(&Handler{}).contractFailed(w, httptest.NewRequest(http.MethodPost, "/v1/connections", nil), refused, "so the tool was not connected", contractError{err})
		return w
	}
	down := errors.Join(kiffapi.ErrUnavailable, errors.New("kiffapi: 503: controls_unread"))
	for _, refused := range []int{http.StatusUnprocessableEntity, http.StatusForbidden} {
		if w := answer(refused, down); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "try again") || strings.Contains(w.Body.String(), "kiffapi") {
			t.Errorf("couldn't save: %d %s", w.Code, w.Body)
		}
		if w := answer(refused, errors.New("kiffapi: 422: domain fails validation")); w.Code != refused || !strings.Contains(w.Body.String(), "domain fails validation") {
			t.Errorf("refused: %d %s, want %d", w.Code, w.Body, refused)
		}
	}
}
