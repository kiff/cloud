package apiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A change that widens a Card in place (another holder, a move, extra room)
// is refused from a browser's session with critical_key_required, as an issue
// is. Each Card route's error says so (CriticalKeyRequired), so its form shows
// the phone line, never the code. Another 403 is not that refusal.
func TestEachCardRouteTellsTheCriticalKeyRefusal(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		answer string
		want   bool
	}{
		{`{"error":"critical_key_required","widens":[{"kind":"holders"}]}`, true},
		{`{"error":"forbidden"}`, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(tc.answer))
		}))
		c := testClient(t, srv.URL)
		ctx := context.Background()
		_, holders := c.SetHoldersBearer(ctx, "tok", "team", []string{"agent-a", "agent-c"}, []string{"agent-a"})
		move := c.MoveMandateBearer(ctx, "tok", "team", "agent-c")
		_, room := c.GrantExtraRoomBearer(ctx, "tok", "team", ExtraRoomRequest{ID: "r1", Quantity: "count", Amount: 3})
		_, issue := c.IssueMandateBearer(ctx, "tok", IssueMandateRequest{})
		for route, err := range map[string]error{"holders": holders, "move": move, "extra room": room, "issue": issue} {
			if err == nil || CriticalKeyRequired(err) != tc.want {
				t.Errorf("%s answered %s: err %v, CriticalKeyRequired %v, want %v", route, tc.answer, err, CriticalKeyRequired(err), tc.want)
			}
		}
		srv.Close()
	}
}
