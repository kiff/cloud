package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
)

// Invariant: Coach takes back the draft its own key submitted, while nobody has said yes to it, and nothing else; a yes wins, and no other agent takes any
// Category: authority
// Attack: Coach takes away a card that a person or another agent asked for; or it undoes a yes, and Cards in force with it; or a yes
// lands on what was taken back
// Refused: a taf's key at the door; any draft but its own reads as none; one confirmed, or whose approval is signed and on its way, stays; and a yes to one taken back is refused
func TestCoachTakesBackOnlyItsOwnUnansweredDraft(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t)
	coach := agentKey(auth.SetupAgentID, "")
	coach.Roles = []string{auth.RoleSetupReader} // the role its key is given
	send := func(id auth.Identity, method, path string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, nil)
		auth.DefaultRoutePolicy().Wrap(r.mux).ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), id)))
		return rec.Code
	}
	path := func(id string) string { return "/v1/me/agent-drafts/" + id }
	made := func(by auth.Identity, cardID string) (string, string) {
		t.Helper()
		_, d := r.submit(by, map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card(cardID, "rae")}})
		if d["status"] != "draft" {
			t.Fatalf("%v", d)
		}
		return d["id"].(string), d["version"].(string)
	}

	mine, version := made(coach, "rae-one")
	for name, other := range map[string]auth.Identity{"the agent it's for": agentKey("rae", ""), "another agent": agentKey("bo", "")} {
		if code := send(other, http.MethodDelete, path(mine)); code != http.StatusForbidden || r.status(mine) != agentdrafts.Draft {
			t.Errorf("%s: %d, %s", name, code, r.status(mine))
		}
	}
	for range 2 { // sent again, it stays taken back
		if code := send(coach, http.MethodDelete, path(mine)); code != http.StatusNoContent || r.status(mine) != agentdrafts.Discarded {
			t.Fatalf("its own: %d, %s", code, r.status(mine))
		}
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path(mine)+"/confirm", map[string]any{"version": version}); rr.Code != http.StatusConflict || len(r.anyCardActive()) > 0 {
		t.Errorf("a yes to one taken back: %d, in force %v", rr.Code, r.anyCardActive())
	}

	// One that a person submitted, or another agent, and every one from before this was kept.
	theirs, _ := made(coach, "rae-two")
	d, _ := r.drafts.Get(t.Context(), "t1", theirs)
	for by, id := range map[string]string{"": "drf_a_persons", "bo": "drf_another_agents"} {
		d.ID, d.ByAgent = id, by
		if err := r.drafts.Create(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		if code := send(coach, http.MethodDelete, path(id)); code != http.StatusNotFound || r.status(id) != agentdrafts.Draft {
			t.Errorf("%s: %d, %s", id, code, r.status(id))
		}
	}

	// Confirmed: its Card stands.
	yes, version := made(coach, "rae-three")
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path(yes)+"/confirm", map[string]any{"version": version}); rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if code := send(coach, http.MethodDelete, path(yes)); code != http.StatusConflict || !r.cardActive("rae-three") {
		t.Errorf("one confirmed: %d, its Card in force %v", code, r.cardActive("rae-three"))
	}
}

// The same between an approval kept as signed and the confirmation that follows it: the yes wins, until it can't follow any more.
func TestAYesOnItsWayIsntTakenBack(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 30, 5, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		signed string
		want   error
	}{
		"just now":            {now.Add(-time.Second).Format(time.RFC3339), agentdrafts.ErrState},
		"by a clock ahead":    {now.Add(time.Minute).Format(time.RFC3339), agentdrafts.ErrState},
		"at no time we read":  {"soon", agentdrafts.ErrState},
		"and never confirmed": {now.Add(-time.Hour).Format(time.RFC3339), nil},
	} {
		d := agentdrafts.D{ByAgent: "setup-agent", Status: agentdrafts.Draft, Approval: &agentdrafts.Approval{SignedAt: c.signed}}
		if err := d.TakenBackBy("setup-agent", now); err != c.want {
			t.Errorf("signed %s: %v", name, err)
		}
	}
}
