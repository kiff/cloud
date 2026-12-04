package handlers

import (
	"errors"
	"fmt"
	"testing"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// An operator's page shows the API's own sentence for a failed write, and a fixed one for anything else: never the
// request, the API's address or a transport error.
func TestAPIRefusalShowsOnlyTheAPIsSentence(t *testing.T) {
	refused := &apiclient.StatusError{Status: 409, Method: "POST", Path: "/v1/ops/tenants/t-1/store-billing/reset",
		Body: `{"error":"the account is on free, which no store bills: nothing was changed"}`}
	failed := &apiclient.StatusError{Status: 500, Method: "POST", Path: "/v1/ops/tenants/t-1/store-billing/reset",
		Body: `{"error":"mutation failed; nothing was reset (request 0123456789abcdef)","request_id":"0123456789abcdef"}`}
	raw := &apiclient.StatusError{Status: 502, Method: "POST", Path: "/v1/ops/x", Body: "<html>bad gateway from 10.0.0.7</html>"}
	for _, c := range []struct {
		err  error
		want string
	}{
		{refused, "the account is on free, which no store bills: nothing was changed"},
		{fmt.Errorf("wrapped: %w", failed), "mutation failed; nothing was reset (request 0123456789abcdef)"},
		{raw, "the API didn't answer as expected; read the account again before you retry"},
		{errors.New("apiclient: POST /v1/ops/x: dial tcp 10.0.0.7:8080: connection refused"), "the API didn't answer as expected; read the account again before you retry"},
	} {
		if got := apiRefusal(c.err); got != c.want {
			t.Errorf("apiRefusal(%v) = %q, want %q", c.err, got, c.want)
		}
	}
	if !errors.Is(refused, apiclient.ErrConflict) {
		t.Error("a 409 is no longer an ErrConflict")
	}
}
