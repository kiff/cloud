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

func (c *askCalls) Cancelled(context.Context, string, string, string, time.Time) (bool, error) {
	return false, nil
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

type cancelledAsk struct{ askCalls }

func (c *cancelledAsk) Cancelled(context.Context, string, string, string, time.Time) (bool, error) {
	return true, nil
}

// Invariant: the computer's Cancel is final. A phone's request that names an
// ask its computer cancelled is refused before it runs, whatever signed it:
// the phone signed, the computer cancelled, the phone's answer landed last,
// and nothing is sent (qa-kiff, P1's Cancel conditions).
// Category: authority
// Attack: the phone's approval, signed before the computer's cancel, arrives after it and still acts
// Refused: 409 ask_cancelled, and the route never runs
func TestAPhonesAnswerAfterItsComputerCancelledIsRefused(t *testing.T) {
	id := Identity{Tenant: "acct_1", Subject: "user_1", DeviceID: "dev_phone"}
	for name, with := range map[string]SignedWith{
		"the approval key": {Key: KeyCritical},
		"the device key":   {Key: KeyDevice},
	} {
		calls := &cancelledAsk{}
		p := DefaultRoutePolicy().WithAsks(calls)
		r := httptest.NewRequest(http.MethodPost, "/v1/me/card-exceptions/exc_1/approve-once", strings.NewReader(`{"signature":{}}`))
		r.Header.Set(AskHeader, "ask_1")
		w := httptest.NewRecorder()
		if p.closeAsk(w, r, id, with) {
			t.Errorf("%s: the request went on", name)
		}
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "ask_cancelled") || calls.n != 0 {
			t.Errorf("%s: %d %s, closed %d times", name, w.Code, w.Body.String(), calls.n)
		}
	}
	// No ask named: the request goes on, as the phone's own act.
	p := DefaultRoutePolicy().WithAsks(&cancelledAsk{})
	r := httptest.NewRequest(http.MethodPost, "/v1/me/card-exceptions/exc_1/approve-once", strings.NewReader(`{}`))
	if !p.closeAsk(httptest.NewRecorder(), r, id, SignedWith{Key: KeyCritical}) {
		t.Error("a request naming no ask was stopped")
	}
}
