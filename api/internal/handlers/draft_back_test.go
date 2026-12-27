package handlers

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: an agent goes back to any version it ran, also past a change that ended that version's Cards
// Category: authority
// Attack: a limit was changed, its person goes back, and is told to ask somebody for help; or the ended Card is in force again, with
// what was counted on it and the yes it had
// Refused: an ended Card stays ended; its terms stand on a Card that nobody signed before, after a yes to what moves
func TestAnAgentGoesBackPastAChangeThatEndedACard(t *testing.T) {
	classes := classedTools{
		"read_charge":  tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message": tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}
	limit := func(most int, with ...string) map[string]any {
		l := map[string]any{"of": "count", "most": most, "window": "calendar_day", "past": "refused"}
		for _, w := range with {
			l["with"] = []any{map[string]any{"tool": w}}
		}
		return l
	}
	rule := func(tool string, limits ...any) map[string]any {
		r := map[string]any{"tool": tool, "each_call": "runs"}
		if len(limits) > 0 {
			r["limits"] = limits
		}
		return r
	}
	first := []any{rule("post_message", limit(5)), rule("read_charge", limit(7))}
	for name, second := range map[string][]any{
		"two tools counted together": {rule("post_message", limit(3, "read_charge")), rule("read_charge")},
		"a tool taken away":          {rule("post_message", limit(5))},
	} {
		t.Run(name, func(t *testing.T) {
			r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classes))
			sign := func(rules []any) {
				t.Helper()
				actions := []any{}
				for _, x := range rules {
					tool := x.(map[string]any)["tool"]
					actions = append(actions, map[string]any{"tool": tool, "action": tool})
				}
				body := map[string]any{"agent_id": "rae", "label": "Rae", "rules": rules, "actions": actions}
				var shown map[string]any
				_ = json.Unmarshal(doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body).Body.Bytes(), &shown)
				body["openings_digest"], body["suggested"] = shown["openings_digest"], []any{}
				if code, out := r.submit(admin(), body); code != http.StatusCreated || out["status"] != "confirmed" {
					t.Fatalf("signed: %d %v", code, out)
				}
			}
			all := func() (in map[string]mandate.Mandate, ended []string) {
				t.Helper()
				ms, err := r.store.List(t.Context(), "t1")
				if err != nil {
					t.Fatal(err)
				}
				in = map[string]mandate.Mandate{}
				for _, m := range ms {
					if m.Active(r.now) {
						in[m.ID] = m
					} else {
						ended = append(ended, m.ID)
					}
				}
				return in, ended
			}
			// says is what the Cards in force let each tool do, by whichever Card.
			says := func(in map[string]mandate.Mandate) (out []string) {
				for _, m := range in {
					var tools []string
					for _, g := range m.Grants {
						tools = append(tools, g.Action)
					}
					slices.Sort(tools)
					var totals []string
					for _, a := range m.Aggregates {
						if !a.Guard() {
							totals = append(totals, a.Quantity.String()+" "+string(a.Window)+" "+mustJSON(t, a.Limit))
						}
					}
					if len(totals) > 0 {
						out = append(out, strings.Join(tools, "+")+" "+strings.Join(totals, "+")+" "+m.OnExceed)
					}
				}
				slices.Sort(out)
				return out
			}
			sign(first)
			v1, _ := all()
			var revisions []any
			for id := range v1 {
				revs, err := r.store.Revisions(t.Context(), "t1", id)
				if err != nil {
					t.Fatal(err)
				}
				revisions = append(revisions, map[string]any{"id": id, "revision": latestRevision(revs)})
			}
			sign(second)
			v2, ended := all()
			if len(ended) == 0 || reflect.DeepEqual(says(v1), says(v2)) {
				t.Fatalf("the change ended no Card: %v, in force %v", ended, says(v2))
			}

			back := map[string]any{"agent_id": "rae", "label": "Rae, version 1", "revisions": revisions}
			var d map[string]any
			rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/restore", back)
			_ = json.Unmarshal(rr.Body.Bytes(), &d)
			if rr.Code != http.StatusCreated || d["status"] != "draft" {
				t.Fatalf("going back: %d %s", rr.Code, rr.Body.String())
			}
			if now, _ := all(); !reflect.DeepEqual(says(now), says(v2)) {
				t.Fatalf("in force before the yes: %v", says(now))
			}
			if d["confirm_key"] != "critical" || len(jsonObjects(d["widens"])) == 0 || len(jsonObjects(d["category_lines"])) == 0 {
				t.Errorf("what it gives isn't said: %v, %v", d["confirm_key"], d["widens"])
			}
			if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+jsonStr(d["id"])+"/confirm", map[string]string{"version": jsonStr(d["version"])}); rr.Code != http.StatusOK {
				t.Fatalf("its yes: %d %s", rr.Code, rr.Body.String())
			}
			now, still := all()
			if !reflect.DeepEqual(says(now), says(v1)) {
				t.Errorf("in force after it: %v, want %v", says(now), says(v1))
			}
			for _, id := range ended {
				if !slices.Contains(still, id) {
					t.Errorf("%s ended, and is in force again", id)
				}
			}
			// The same way once more, from there: that Card's terms have an id that's still free.
			sign(second)
			if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/restore", back); rr.Code != http.StatusCreated {
				t.Errorf("a second time: %d %s", rr.Code, rr.Body.String())
			}
		})
	}
}

// Invariant: nobody gets another agent's Card by asking for a version of their own, whether that Card is in force or has ended; and
// KIFF's log says why a way back was refused, by its code and never by what was sent
// Category: authority
// Attack: one agent's way back names another's ended Card, whose terms then stand on a new Card of the first
func TestAWayBackIsToAnAgentsOwnCards(t *testing.T) {
	var log bytes.Buffer
	r := newDraftRigOn(t, stubDomainSource{yaml: refundCentsYAML}, WithMandatesLogger(slog.New(slog.NewTextHandler(&log, nil))))
	r.startRae()
	back := func(agent, id string, revision int) (int, string) {
		log.Reset()
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/restore", map[string]any{"agent_id": agent, "label": "Back",
			"revisions": []any{map[string]any{"id": id, "revision": revision}}})
		return rr.Code, rr.Body.String()
	}
	for _, c := range []struct {
		why, agent, id string
		revision, code int
		said           string
	}{
		{"another's, in force", "sam", "rae-refund", 1, http.StatusBadRequest, "unnamed"},
		{"none by that id", "rae", "rae-secret", 1, http.StatusNotFound, "no_such_card"},
		{"none by that revision", "rae", "rae-refund", 9, http.StatusNotFound, "no_such_revision"},
	} {
		if code, out := back(c.agent, c.id, c.revision); code != c.code || !strings.Contains(log.String(), "reason="+c.said) || strings.Contains(log.String(), c.id) {
			t.Errorf("%s: %d %s, the log %q", c.why, code, out, log.String())
		}
	}
	if err := r.store.Revoke(t.Context(), "t1", "rae-refund", r.now); err != nil {
		t.Fatal(err)
	}
	if code, out := back("sam", "rae-refund", 1); code != http.StatusBadRequest || !strings.Contains(out, "held by its agent alone") {
		t.Errorf("another's, ended: %d %s", code, out)
	}
	if code, out := back("rae", "rae-refund", 1); code != http.StatusCreated {
		t.Errorf("its own, ended: %d %s", code, out)
	}
}
