package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type askCalls struct{ n int }

func (c *askCalls) CloseAsk(context.Context, string, string, string, string, string, string, string, time.Time) (string, error) {
	c.n++
	return "done", nil
}

// Invariant: only the approval itself closes a computer's ask: the phone's
// approval key, never its device key or a window's tap. A request signed any
// other way that names an ask runs as the phone's own act and answers
// changed, and the ask stays open (design/add-this-mac.md).
// Category: authority
// Attack: a tap inside an open approval window, or a device-key signature, closes an ask only the approval key should
// Refused: Kiff-Ask-Status changed, and the store is never asked to close it
func TestOnlyTheApprovalKeyClosesAnAsk(t *testing.T) {
	id := Identity{Tenant: "acct_1", Subject: "user_1", DeviceID: "dev_phone"}
	for name, c := range map[string]struct {
		with  SignedWith
		close bool
	}{
		"the approval key":           {SignedWith{Key: KeyCritical}, true},
		"the device key":             {SignedWith{Key: KeyDevice}, false},
		"a tap inside a window":      {SignedWith{Key: KeyCritical, Window: "win_1"}, false},
		"the device key in a window": {SignedWith{Key: KeyDevice, Window: "win_1"}, false},
	} {
		calls := &askCalls{}
		p := DefaultRoutePolicy().WithAsks(calls)
		r := httptest.NewRequest(http.MethodPost, "/v1/me/agent-drafts/drf_1/confirm", strings.NewReader(`{"ok":true}`))
		r.Header.Set(AskHeader, "ask_1")
		w := httptest.NewRecorder()
		p.closeAsk(w, r, id, c.with)
		if c.close {
			if calls.n != 1 || w.Header().Get(AskStatusHeader) != "done" {
				t.Errorf("%s: closed %d times, status %q", name, calls.n, w.Header().Get(AskStatusHeader))
			}
			continue
		}
		if calls.n != 0 || w.Header().Get(AskStatusHeader) != "changed" {
			t.Errorf("%s: closed %d times, status %q", name, calls.n, w.Header().Get(AskStatusHeader))
		}
	}
}
