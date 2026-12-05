package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// An /ops request that fails inside the server answers a fixed sentence and a request id, with the write's fields;
// the error itself goes only to the log, under the same id.
func TestOpsFailedAnswersASentenceAndAnIDNotTheError(t *testing.T) {
	var logged bytes.Buffer
	h := &OpsHandler{logger: slog.New(slog.NewJSONHandler(&logged, nil))}
	cause := errors.New(`pq: relation "tenants" does not exist (host db-internal user kiff)`)
	for _, c := range []struct {
		sentence, want string
		fields         map[string]string
	}{
		{"", "the request failed on the server", nil},
		{"mutation failed; plan unchanged", "mutation failed; plan unchanged", map[string]string{"id": "t-1", "plan": "free", "error": "x"}},
	} {
		logged.Reset()
		rec := httptest.NewRecorder()
		h.opsFailed(rec, httptest.NewRequest(http.MethodPost, "/v1/ops/tenants/t-1/plan", nil), c.sentence, cause, c.fields)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status %d, want 500", rec.Code)
		}
		if strings.Contains(rec.Body.String(), "pq:") || strings.Contains(rec.Body.String(), "db-internal") {
			t.Fatalf("the body carries the error: %s", rec.Body)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		id := body["request_id"]
		if len(id) != 16 {
			t.Fatalf("request_id %q, want 16 hex characters", id)
		}
		if body["error"] != c.want+" (request "+id+")" {
			t.Fatalf("error %q", body["error"])
		}
		for k, v := range c.fields {
			if k != "error" && body[k] != v {
				t.Fatalf("%s = %q, want %q", k, body[k], v)
			}
		}
		if !strings.Contains(logged.String(), id) || !strings.Contains(logged.String(), "db-internal") {
			t.Fatalf("the log line lacks the id or the error: %s", logged.String())
		}
	}
}
