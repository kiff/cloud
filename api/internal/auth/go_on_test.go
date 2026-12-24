package auth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Invariant: only a refusal for want of a signature is touched, and only by the one field
// Category: ux
// Attack: another 403, one that isn't JSON, one that says it already, one too long, an answer that streams
// Refused: each goes out byte for byte
func TestOnlyARefusalForWantOfASignatureGainsTheWord(t *testing.T) {
	long := `{"error":"view_only","detail":"` + strings.Repeat("x", maxRefusal) + `"}`
	for name, c := range map[string]struct {
		status     int
		body, want string
	}{
		"view only":      {403, `{"error":"view_only","message":"m"}`, `{"error":"view_only","go_on":"ask","message":"m"}` + "\n"},
		"numbers kept":   {403, `{"error":"signature_required","n":9007199254740993}`, `{"error":"signature_required","go_on":"ask","n":9007199254740993}` + "\n"},
		"a role":         {403, `{"error":"role_forbidden"}`, `{"error":"role_forbidden"}`},
		"not JSON":       {403, `no`, `no`},
		"empty":          {403, ``, ``},
		"says it":        {403, `{"error":"view_only","go_on":"on_phone"}`, `{"error":"view_only","go_on":"on_phone"}`},
		"too long":       {403, long, long},
		"another status": {409, `{"error":"view_only"}`, `{"error":"view_only"}`},
		"fine":           {200, `{"error":"view_only"}`, `{"error":"view_only"}`},
	} {
		inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = io.WriteString(w, c.body)
		})
		p := DefaultRoutePolicy().WithGoOn(func(context.Context, Identity, string, string, bool) string { return GoOnAsk })
		req := httptest.NewRequest(http.MethodGet, "/v1/me/mandates", nil)
		rec := httptest.NewRecorder()
		p.Wrap(inner).ServeHTTP(rec, req.WithContext(WithIdentity(req.Context(), Identity{Tenant: "t", DeviceKey: []byte{1}})))
		if rec.Code != c.status || rec.Body.String() != c.want {
			t.Errorf("%s: %d %.120q, want %d %.120q", name, rec.Code, rec.Body.String(), c.status, c.want)
		}
	}
}
