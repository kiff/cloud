package handlers

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
)

// A Card changed in place follows the widening rule too: extra room on a
// limit, another holder, and a move to an agent that didn't hold it widen
// it, so from a session or key with no device each answers
// critical_key_required and changes nothing. The phone's approval key, behind
// its fingerprint, makes each. Taking a holder off and moving the Card to one
// of its own holders widen nothing and still pass with no device.
func TestACardChangedInPlaceWidensOnlyWithTheApprovalKey(t *testing.T) {
	t.Parallel()
	keyless := map[string]auth.Identity{
		"the owner, no device": owner(),
		"an admin's session":   {Subject: "user-adm", Tenant: "t1", Method: auth.MethodSession, MemberRole: "admin", Roles: []string{"tenant_admin"}},
	}
	seed := func(t *testing.T, store *mandate.MemoryStore) {
		t.Helper()
		if err := store.Issue(context.Background(), mandate.Mandate{TenantID: "t1", ID: "team", Subject: "agent-a", Holders: []string{"agent-a", "agent-b"},
			Grants:     []mandate.Grant{{Action: "refund"}},
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}}}, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	room := map[string]any{"revision_id": "room-1", "quantity": "count", "window": "calendar_day", "measure": "attempts", "amount": 90}
	for _, tc := range []struct {
		label, method, path string
		body                any
	}{
		{"extra room on a limit", http.MethodPost, "/v1/me/mandates/team/extra-room", room},
		{"another holder", http.MethodPut, "/v1/me/mandates/team/holders", map[string]any{"subjects": []string{"agent-a", "agent-b", "agent-c"}, "expected": []string{"agent-a", "agent-b"}}},
		{"a move to an agent that didn't hold it", http.MethodPost, "/v1/me/mandates/team/move", map[string]string{"subject": "agent-c"}},
	} {
		for who, id := range keyless {
			t.Run(who+"/"+tc.label, func(t *testing.T) {
				t.Parallel()
				mux, store := mandatesServer(t, id)
				seed(t, store)
				before, _ := store.List(t.Context(), "t1")
				rr := do(t, mux, id, tc.method, tc.path, tc.body)
				if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"error":"critical_key_required"`) || !strings.Contains(rr.Body.String(), `"widens"`) {
					t.Fatalf("with no device: %d %s, want 403 critical_key_required with what widens", rr.Code, rr.Body.String())
				}
				if after, _ := store.List(t.Context(), "t1"); !reflect.DeepEqual(before, after) {
					t.Fatalf("a refused widening changed the Card:\nbefore %+v\nafter  %+v", before, after)
				}
				if rr := doApproved(t, mux, id, tc.method, tc.path, tc.body); rr.Code != http.StatusOK {
					t.Fatalf("signed with the approval key: %d %s", rr.Code, rr.Body.String())
				}
			})
		}
	}
	for _, tc := range []struct {
		label, method, path string
		body                any
		holders             []string
	}{
		{"a holder taken off", http.MethodPut, "/v1/me/mandates/team/holders", map[string]any{"subjects": []string{"agent-a"}, "expected": []string{"agent-a", "agent-b"}}, []string{"agent-a"}},
		{"a move to one of its holders", http.MethodPost, "/v1/me/mandates/team/move", map[string]string{"subject": "agent-b"}, []string{"agent-b"}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			mux, store := mandatesServer(t, owner())
			seed(t, store)
			if rr := do(t, mux, owner(), tc.method, tc.path, tc.body); rr.Code != http.StatusOK {
				t.Fatalf("with no device: %d %s", rr.Code, rr.Body.String())
			}
			if ms, _ := store.List(t.Context(), "t1"); len(ms) != 1 || !reflect.DeepEqual(ms[0].HolderList(), tc.holders) {
				t.Fatalf("the Card after: %+v", ms)
			}
		})
	}
}
