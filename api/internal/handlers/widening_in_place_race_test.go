package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
)

// staleList serves the Card list as it was before the last change: what a
// check reads when the holders change between the check and the write.
type staleList struct {
	*mandate.MemoryStore
	before []mandate.Mandate
}

func (s *staleList) List(context.Context, string) ([]mandate.Mandate, error) {
	return append([]mandate.Mandate(nil), s.before...), nil
}

func staleServer(t *testing.T) (*http.ServeMux, *staleList) {
	t.Helper()
	mem := mandate.NewMemoryStore()
	mem.SetClock(func() time.Time { return time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC) })
	store := &staleList{MemoryStore: mem}
	h := NewMandatesHandler(store, nil, WithMandatesClock(func() time.Time { return time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC) }))
	mux := http.NewServeMux()
	h.Register(mux)
	return mux, store
}

// A holders change or a move made with no device goes on only from the
// holders its widening check read. When a holder is taken off between the
// check and the write, the write is refused under the Card's lock and the
// holder doesn't come back without the approval key.
func TestAHolderTakenOffMeanwhileDoesNotComeBackUnsigned(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		label, method, path string
		body                any
		status              int
	}{
		{"a move to the holder taken off", http.MethodPost, "/v1/me/mandates/team/move", map[string]string{"subject": "agent-b"}, http.StatusConflict},
		{"the holders put back from the old list", http.MethodPut, "/v1/me/mandates/team/holders",
			map[string]any{"subjects": []string{"agent-a", "agent-b"}, "expected": []string{"agent-a"}}, http.StatusPreconditionFailed},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			mux, store := staleServer(t)
			ctx := context.Background()
			if err := store.Issue(ctx, mandate.Mandate{TenantID: "t1", ID: "team", Subject: "agent-a", Holders: []string{"agent-a", "agent-b"},
				Grants: []mandate.Grant{{Action: "refund"}}}, "owner"); err != nil {
				t.Fatal(err)
			}
			store.before, _ = store.MemoryStore.List(ctx, "t1")
			if _, err := store.SetHolders(ctx, "t1", "team", []string{"agent-a"}, nil, "owner", time.Date(2026, 9, 12, 9, 0, 0, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
			rr := do(t, mux, owner(), tc.method, tc.path, tc.body)
			if rr.Code != tc.status {
				t.Fatalf("with no device, from a stale read: %d %s, want %d", rr.Code, rr.Body.String(), tc.status)
			}
			if ms, _ := store.MemoryStore.List(ctx, "t1"); !reflect.DeepEqual(ms[0].HolderList(), []string{"agent-a"}) {
				t.Fatalf("the holder taken off came back with no approval key: %v", ms[0].HolderList())
			}
		})
	}
}

// Extra room checked against a list that doesn't have the Card yet (a Card
// made after the check) is refused as no such Card, never granted unsigned.
func TestExtraRoomOnACardTheCheckDidNotSeeIsRefused(t *testing.T) {
	t.Parallel()
	mux, store := staleServer(t)
	ctx := context.Background()
	if err := store.Issue(ctx, mandate.Mandate{TenantID: "t1", ID: "team", Subject: "agent-a", Grants: []mandate.Grant{{Action: "refund"}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}}}, "owner"); err != nil {
		t.Fatal(err)
	}
	before, _ := store.MemoryStore.List(ctx, "t1")
	room := map[string]any{"revision_id": "room-1", "quantity": "count", "window": "calendar_day", "measure": "attempts", "amount": 90}
	if rr := do(t, mux, owner(), http.MethodPost, "/v1/me/mandates/team/extra-room", room); rr.Code != http.StatusNotFound {
		t.Fatalf("with no device, a Card the check didn't see: %d %s, want 404", rr.Code, rr.Body.String())
	}
	if after, _ := store.MemoryStore.List(ctx, "t1"); !reflect.DeepEqual(before, after) {
		t.Fatalf("extra room was granted with no approval key:\nbefore %+v\nafter  %+v", before, after)
	}
}

// A narrowing made with no device still keeps the person's own expected
// list: built from holders that aren't the Card's, it's refused (412).
func TestANarrowingFromStaleHoldersIsRefused(t *testing.T) {
	t.Parallel()
	mux, store := mandatesServer(t, owner())
	if err := store.Issue(context.Background(), mandate.Mandate{TenantID: "t1", ID: "team", Subject: "agent-a", Holders: []string{"agent-a", "agent-b"},
		Grants: []mandate.Grant{{Action: "refund"}}}, "owner"); err != nil {
		t.Fatal(err)
	}
	rr := do(t, mux, owner(), http.MethodPut, "/v1/me/mandates/team/holders", map[string]any{"subjects": []string{"agent-a"}, "expected": []string{"agent-a", "agent-c"}})
	if rr.Code != http.StatusPreconditionFailed {
		t.Fatalf("from holders the Card doesn't have: %d %s, want 412", rr.Code, rr.Body.String())
	}
}

// The widening check doesn't stand in for the store's own answers: extra
// room on a Card that doesn't exist is 404 and a body it can't read is 400,
// and a change to a Card past its end or not yet valid is the store's 409,
// never critical_key_required for a change the phone couldn't make either.
func TestAChangeThatCannotHappenIsNotSentToThePhone(t *testing.T) {
	t.Parallel()
	room := map[string]any{"revision_id": "room-1", "quantity": "count", "window": "calendar_day", "measure": "attempts", "amount": 90}
	for _, tc := range []struct {
		label, method, path string
		body                any
		status              int
	}{
		{"extra room on no Card", http.MethodPost, "/v1/me/mandates/nope/extra-room", room, http.StatusNotFound},
		{"extra room with a body it can't read", http.MethodPost, "/v1/me/mandates/team/extra-room", "not an object", http.StatusBadRequest},
		{"a move of a Card past its end", http.MethodPost, "/v1/me/mandates/ended/move", map[string]string{"subject": "agent-c"}, http.StatusConflict},
		{"another holder on a Card past its end", http.MethodPut, "/v1/me/mandates/ended/holders",
			map[string]any{"subjects": []string{"agent-a", "agent-c"}, "expected": []string{"agent-a"}}, http.StatusConflict},
		{"a move of no Card", http.MethodPost, "/v1/me/mandates/nope/move", map[string]string{"subject": "agent-c"}, http.StatusNotFound},
		{"extra room on a Card past its end", http.MethodPost, "/v1/me/mandates/ended/extra-room", room, http.StatusConflict},
		{"another holder on a Card not yet valid", http.MethodPut, "/v1/me/mandates/later/holders",
			map[string]any{"subjects": []string{"agent-a", "agent-c"}, "expected": []string{"agent-a"}}, http.StatusConflict},
		{"a move of a Card not yet valid", http.MethodPost, "/v1/me/mandates/later/move", map[string]string{"subject": "agent-c"}, http.StatusConflict},
		{"extra room on a Card not yet valid", http.MethodPost, "/v1/me/mandates/later/extra-room", room, http.StatusConflict},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			mux, store := mandatesServer(t, owner())
			ctx := context.Background()
			for _, m := range []mandate.Mandate{
				{TenantID: "t1", ID: "team", Subject: "agent-a", Grants: []mandate.Grant{{Action: "refund"}},
					Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}}},
				{TenantID: "t1", ID: "ended", Subject: "agent-a", Grants: []mandate.Grant{{Action: "refund"}},
					Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}},
					ValidUntil: time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)},
				{TenantID: "t1", ID: "later", Subject: "agent-a", Grants: []mandate.Grant{{Action: "refund"}},
					Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}},
					ValidFrom:  time.Date(2026, 9, 13, 0, 0, 0, 0, time.UTC)},
			} {
				if err := store.Issue(ctx, m, "owner"); err != nil {
					t.Fatal(err)
				}
			}
			rr := do(t, mux, owner(), tc.method, tc.path, tc.body)
			if rr.Code != tc.status || strings.Contains(rr.Body.String(), "critical_key_required") {
				t.Fatalf("with no device: %d %s, want %d", rr.Code, rr.Body.String(), tc.status)
			}
		})
	}
}

// A Card past its end when the check reads it, renewed (signed) before the
// write, isn't changed with no approval key: the check answers a Card not in
// force itself, as the store would, so the renewal can't let an unsigned
// widening through.
func TestACardRenewedBetweenTheCheckAndTheWriteIsRefused(t *testing.T) {
	t.Parallel()
	room := map[string]any{"revision_id": "room-1", "quantity": "count", "window": "calendar_day", "measure": "attempts", "amount": 90}
	for _, tc := range []struct {
		label, method, path string
		body                any
	}{
		{"another holder", http.MethodPut, "/v1/me/mandates/ended/holders", map[string]any{"subjects": []string{"agent-a", "agent-c"}, "expected": []string{"agent-a"}}},
		{"a move to a new agent", http.MethodPost, "/v1/me/mandates/ended/move", map[string]string{"subject": "agent-c"}},
		{"extra room", http.MethodPost, "/v1/me/mandates/ended/extra-room", room},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			mux, store := staleServer(t)
			ctx := context.Background()
			card := mandate.Mandate{TenantID: "t1", ID: "ended", Subject: "agent-a", Grants: []mandate.Grant{{Action: "refund"}},
				Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}},
				ValidUntil: time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)}
			if err := store.Issue(ctx, card, "owner"); err != nil {
				t.Fatal(err)
			}
			store.before, _ = store.MemoryStore.List(ctx, "t1")
			card.ValidUntil = time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
			if err := store.Issue(ctx, card, "owner"); err != nil {
				t.Fatal(err)
			}
			renewed, _ := store.MemoryStore.List(ctx, "t1")
			rr := do(t, mux, owner(), tc.method, tc.path, tc.body)
			if rr.Code != http.StatusConflict {
				t.Fatalf("with no device, a Card renewed after the check: %d %s, want 409", rr.Code, rr.Body.String())
			}
			if after, _ := store.MemoryStore.List(ctx, "t1"); !reflect.DeepEqual(renewed, after) {
				t.Fatalf("the renewed Card was widened with no approval key:\nbefore %+v\nafter  %+v", renewed, after)
			}
		})
	}
}

// A tap inside an approval window is routine, even from an old phone session
// whose device key otherwise approves: it widens no Card in place.
func TestAWindowTapWidensNoCardInPlace(t *testing.T) {
	t.Parallel()
	room := map[string]any{"revision_id": "room-1", "quantity": "count", "window": "calendar_day", "measure": "attempts", "amount": 90}
	for _, tc := range []struct {
		label, method, path string
		body                any
	}{
		{"another holder", http.MethodPut, "/v1/me/mandates/team/holders", map[string]any{"subjects": []string{"agent-a", "agent-c"}, "expected": []string{"agent-a"}}},
		{"a move to a new agent", http.MethodPost, "/v1/me/mandates/team/move", map[string]string{"subject": "agent-c"}},
		{"extra room", http.MethodPost, "/v1/me/mandates/team/extra-room", room},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			phone := owner()
			phone.DeviceKey, phone.DeviceSessionID = []byte{1}, "sess-old-phone"
			mux, store := mandatesServer(t, phone)
			ctx := context.Background()
			if err := store.Issue(ctx, mandate.Mandate{TenantID: "t1", ID: "team", Subject: "agent-a", Grants: []mandate.Grant{{Action: "refund"}},
				Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}}}, "owner"); err != nil {
				t.Fatal(err)
			}
			before, _ := store.List(ctx, "t1")
			var buf bytes.Buffer
			if err := json.NewEncoder(&buf).Encode(tc.body); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(tc.method, tc.path, &buf)
			req = req.WithContext(auth.WithSignedWith(auth.WithIdentity(req.Context(), phone), auth.SignedWith{Key: auth.KeyDevice, Window: "win-1"}))
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, req)
			if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "critical_key_required") {
				t.Fatalf("a window tap: %d %s, want 403 critical_key_required", rr.Code, rr.Body.String())
			}
			if after, _ := store.List(ctx, "t1"); !reflect.DeepEqual(before, after) {
				t.Fatalf("a window tap widened the Card:\nbefore %+v\nafter  %+v", before, after)
			}
		})
	}
}
