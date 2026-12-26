package auth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/asks"
)

type askCalls struct{ n int }

func (c *askCalls) CloseAsk(context.Context, string, string, string, string, string, string, string, time.Time) (string, error) {
	c.n++
	return "done", nil
}

func (c *askCalls) AnswerAsk(ctx context.Context, id, tenant, phone, service, method, path, sum string, _ []byte, now time.Time) (string, error) {
	return c.CloseAsk(ctx, id, tenant, phone, service, method, path, sum, now)
}

func (c *askCalls) Cancelled(context.Context, string, string, string, time.Time) (bool, error) {
	return false, nil
}

func (c *askCalls) TakeAsk(context.Context, string, string, string, string, string, string, string, time.Time) (string, error) {
	return "taken", nil
}

func (c *askCalls) ReleaseAsk(context.Context, string, string, string, time.Time) error { return nil }
func (c *askCalls) ActingAsk(context.Context, string, string, bool) (string, error)     { return "", nil }
func (c *askCalls) SaidAsk(context.Context, string, string, int, time.Time) error       { return nil }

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

// Invariant: a phone that signs the asked confirm with Coach's list beside it closes the computer's ask, and the handler
// still reads the whole body it signed.
// Category: authority
// Attack: the ask stays open on the computer after the yes, or another version closes it under a `coach`
// Refused: 409 ask_other_request for the other version, and its handler never runs
func TestTheConfirmSignedWithCoachClosesTheAsk(t *testing.T) {
	id := Identity{Tenant: "t1", Subject: "user_1", DeviceID: "dev_phone"}
	now := time.Now()
	asked := []byte(`{"version":"v1"}`)
	for body, want := range map[string]string{
		`{"version":"v1","coach":"sha256:l"}`: "done",
		`{"version":"v2","coach":"sha256:l"}`: "other_request",
		`{"version":"v2"}`:                    "other_request",
		`{"version":"v1"}`:                    "done",
	} {
		store := asks.NewMemoryStore()
		if err := store.Open(t.Context(), asks.Ask{ID: "ask_1", Tenant: "t1", Computer: "dev_mac", Phone: "dev_phone", Service: asks.ServiceKIFF,
			Method: http.MethodPost, Path: "/v1/me/agent-drafts/drf_1/confirm", Body: asked, BodySHA256: asks.BodySHA256(asked),
			Status: asks.StatusOpen, CreatedAt: now, ExpiresAt: now.Add(time.Minute)}, now); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/v1/me/agent-drafts/drf_1/confirm", strings.NewReader(body))
		r.Header.Set(AskHeader, "ask_1")
		w := httptest.NewRecorder()
		goesOn := DefaultRoutePolicy().WithAsks(asks.Closer{Store: store}).closeAsk(w, r, id, SignedWith{Key: KeyCritical})
		left, _ := io.ReadAll(r.Body)
		if goesOn != (want == "done") || !goesOn && (w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "ask_other_request")) || w.Header().Get(AskStatusHeader) != want || string(left) != body {
			t.Errorf("%s: goes on %v, %q, and the handler reads %s", body, goesOn, w.Header().Get(AskStatusHeader), left)
		}
	}
}

type unreadAsk struct{ askCalls }

func (c *unreadAsk) AnswerAsk(context.Context, string, string, string, string, string, string, string, []byte, time.Time) (string, error) {
	return "", errors.New("down")
}

// Invariant: a request whose ask can't be read doesn't run: nobody knows whether it's what the computer asked for.
// Category: authority
// Attack: the store fails for a moment, and another request goes through under an open ask's name
// Refused: 503 ask_unavailable
func TestARequestWhoseAskCantBeReadDoesntRun(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/v1/me/agent-drafts/drf_1/confirm", strings.NewReader(`{"version":"v1"}`))
	r.Header.Set(AskHeader, "ask_1")
	w := httptest.NewRecorder()
	id := Identity{Tenant: "t1", Subject: "user_1", DeviceID: "dev_phone"}
	if DefaultRoutePolicy().WithAsks(&unreadAsk{}).closeAsk(w, r, id, SignedWith{Key: KeyCritical}) || w.Code != http.StatusServiceUnavailable ||
		!strings.Contains(w.Body.String(), "ask_unavailable") {
		t.Fatalf("it runs, or says %d %s", w.Code, w.Body)
	}
}

type cancelledAsk struct{ askCalls }

func (c *cancelledAsk) Cancelled(context.Context, string, string, string, time.Time) (bool, error) {
	return true, nil
}

// Invariant: the computer's Cancel is final. A phone's request that names an
// ask its computer cancelled is refused before it runs, whatever signed it:
// the phone signed, the computer cancelled, the phone's answer landed last,
// and nothing is sent.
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

// cancelAfterRead is an asks store whose computer cancels right after the
// first read of the ask: the race between the phone's answer and the cancel.
type cancelAfterRead struct {
	*asks.MemoryStore
	reads int
}

func (s *cancelAfterRead) Get(ctx context.Context, id string, now time.Time) (asks.Ask, error) {
	a, err := s.MemoryStore.Get(ctx, id, now)
	s.reads++
	if s.reads == 1 && err == nil {
		_, _ = s.MemoryStore.Cancel(ctx, id, a.Tenant, a.Computer, now)
	}
	return a, err
}

// Invariant: the computer's Cancel and the phone's answer never both win. A
// cancel that lands after the answer read the ask, and before it acts, still
// stops it; an answer that closed the ask first leaves the cancel nothing to
// cancel.
// Category: authority
// Attack: the computer cancels while the phone's approval is in flight, is told nothing was sent, and the approval acts
// Refused: 409 ask_cancelled, and the route never runs
func TestACancelThatLandsWhileTheAnswerRunsStopsIt(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)
	id := Identity{Tenant: "acct_1", Subject: "user_1", DeviceID: "dev_phone"}
	body := `{"ok":true}`
	open := func(s asks.Store, askID string) {
		t.Helper()
		a := asks.Ask{ID: askID, Tenant: "acct_1", Subject: "user_1", Computer: "dev_mac_" + askID, Phone: "dev_phone", Service: asks.ServiceKIFF,
			Method: http.MethodPost, Host: "api.kiff.test", Path: "/v1/me/agent-drafts/drf_1/confirm", Body: []byte(body),
			BodySHA256: asks.BodySHA256([]byte(body)), CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}
		if err := s.Open(ctx, a, now); err != nil {
			t.Fatal(err)
		}
	}
	answer := func(c AskCloser, askID string) (*httptest.ResponseRecorder, bool) {
		p := DefaultRoutePolicy().WithAsks(c)
		p.now = func() time.Time { return now }
		r := httptest.NewRequest(http.MethodPost, "/v1/me/agent-drafts/drf_1/confirm", strings.NewReader(body))
		r.Header.Set(AskHeader, askID)
		w := httptest.NewRecorder()
		return w, p.closeAsk(w, r, id, SignedWith{Key: KeyCritical})
	}

	// The cancel lands between the answer's read and its act.
	racing := &cancelAfterRead{MemoryStore: asks.NewMemoryStore()}
	open(racing, "ask_r")
	w, ran := answer(asks.Closer{Store: racing}, "ask_r")
	if ran || w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "ask_cancelled") || w.Header().Get(AskStatusHeader) != "cancelled" {
		t.Errorf("an answer the cancel overtook: ran=%v %d %q %s; want 409 ask_cancelled", ran, w.Code, w.Header().Get(AskStatusHeader), w.Body.String())
	}
	if a, _ := racing.MemoryStore.Get(ctx, "ask_r", now); a.Status != asks.StatusCancelled {
		t.Errorf("the ask: %q; want cancelled", a.Status)
	}

	// The answer closes it first: the cancel finds nothing open.
	plain := asks.NewMemoryStore()
	open(plain, "ask_w")
	if w, ran := answer(asks.Closer{Store: plain}, "ask_w"); !ran || w.Header().Get(AskStatusHeader) != asks.ClosedDone {
		t.Fatalf("the answer first: ran=%v %q", ran, w.Header().Get(AskStatusHeader))
	}
	if _, err := plain.Cancel(ctx, "ask_w", "acct_1", "dev_mac_ask_w", now); !errors.Is(err, asks.ErrNotOpen) {
		t.Errorf("a cancel after the answer: %v; want ErrNotOpen", err)
	}
}
