package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// readStore counts how often the account's Cards are read, and keeps each list it gave beside what it held then.
type readStore struct {
	*mandate.MemoryStore
	gave [][]mandate.Mandate
	held []string
}

func (s *readStore) List(ctx context.Context, tenantID string) ([]mandate.Mandate, error) {
	ms, err := s.MemoryStore.List(ctx, tenantID)
	b, _ := json.Marshal(ms)
	s.gave, s.held = append(s.gave, ms), append(s.held, string(b))
	return ms, err
}

// Invariant: a draft is worded and stored from one reading of the account, and a yes from new ones
// Category: performance, correctness
// Attack: an account with two thousand Cards has them read again at step after step, a second and more for each draft; or a list that's
// shared is cut by one step, and the next draws the draft beside fewer Cards; or a yes is given on what was read before it
// Refused: a preview, a submit that waits, and what completes it, read the Cards once, and no step changes the list it was given; a submit that's its own yes
// reads them again after the draft is stored
func TestADraftReadsTheAccountsCardsOnce(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
	}))
	// Three that ended among three in force, so that a list cut in place isn't the list any more.
	for i := range 6 {
		m := mandate.Mandate{ID: fmt.Sprintf("other-%d", i), TenantID: "t1", Subject: "kai", Holders: []string{"kai"}, Domain: "gateway", ValidFrom: r.now.Add(-time.Hour),
			Grants: []mandate.Grant{{Action: "read_charge"}}, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}}
		if err := r.store.Issue(context.Background(), m, "alice"); err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 {
			if err := r.store.Revoke(context.Background(), "t1", m.ID, r.now.Add(-time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
	}
	s := &readStore{MemoryStore: r.store}
	r.h.store = s
	coach := agentKey("setup-agent", "")
	step := func(name string, as auth.Identity, path string, body map[string]any, want int) map[string]any {
		t.Helper()
		s.gave, s.held = nil, nil
		send := do // the assistant signs nothing
		if as.AgentID == "" {
			send = doApproved
		}
		rr := send(t, r.mux, as, http.MethodPost, path, body)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		if rr.Code != want {
			t.Fatalf("%s: %d %s", name, rr.Code, rr.Body)
		}
		for i, ms := range s.gave {
			if now, _ := json.Marshal(ms); string(now) != s.held[i] {
				t.Errorf("%s: a step changed the list it was given", name)
			}
		}
		return out
	}
	body := func(most int) map[string]any {
		return map[string]any{"agent_id": "rae", "label": "Rae",
			"rules": []any{map[string]any{"tool": "read_charge", "each_call": "runs"}, map[string]any{"tool": "refund_charge", "each_call": "runs",
				"limits": []any{map[string]any{"of": "sum(amount)", "most": most, "currency": "EUR", "window": "calendar_day", "past": "asks"}}}},
			"actions": []any{map[string]any{"tool": "read_charge", "action": "read_charge"}, map[string]any{"tool": "refund_charge", "action": "refund_charge"}}}
	}
	for _, most := range []int{2000, 5000} { // a new agent, and a change of it
		drafted := body(most)
		step("a preview", coach, "/v1/me/agent-drafts/preview", drafted, http.StatusOK)
		if len(s.gave) != 1 {
			t.Errorf("a preview read the account's Cards %d times", len(s.gave))
		}
		waits := step("a submit that waits", coach, "/v1/me/agent-drafts", drafted, http.StatusCreated)
		if waits["status"] != "draft" || len(s.gave) != 1 {
			t.Errorf("a submit that waits (%v) read the account's Cards %d times", waits["status"], len(s.gave))
		}
		// Completed with a mark, which is held against what its Cards hold, and with its hours, which are worded.
		whole := step("what completes it", admin(), fmt.Sprintf("/v1/me/agent-drafts/%v/complete", waits["id"]), map[string]any{"version": waits["version"],
			"suggested": []any{map[string]any{"tool": "read_charge"}}, "time_zone": "Europe/Paris"}, http.StatusOK)
		if whole["status"] != "draft" || whole["missing"] != nil || len(s.gave) != 1 {
			t.Errorf("completing a draft (%v, missing %v) read the account's Cards %d times", whole["status"], whole["missing"], len(s.gave))
		}
		shown := step("the person's preview", admin(), "/v1/me/agent-drafts/preview", drafted, http.StatusOK)
		drafted["openings_digest"], drafted["suggested"] = shown["openings_digest"], []any{}
		if d := step("a submit that's its own yes", admin(), "/v1/me/agent-drafts", drafted, http.StatusCreated); d["status"] != "confirmed" || len(s.gave) < 3 {
			t.Errorf("a submit that's its own yes (%v) read the account's Cards %d times: the yes rests on what was read before it", d["status"], len(s.gave))
		}
	}
}

// readSource counts how often the account's tools are read from its contract, which is parsed whole each time.
type readSource struct {
	stubDomainSource
	loads *int
}

func (s readSource) LoadByDomain(ctx context.Context, tenantID, domainID string) (domain.TenantDomain, error) {
	*s.loads++
	return s.stubDomainSource.LoadByDomain(ctx, tenantID, domainID)
}

// Invariant: a yes reads the account once for each of its steps, and what it issues is never answered from what was read before it
// Category: performance, correctness
// Attack: on an account with hundreds of tools a yes reads and parses all of them at step after step, seconds for one tap; or the
// answer to it is drawn beside the Cards as they were before it
// Refused: a yes reads them once for what it's held against and once for its answer, and once more where it connects an app; its answer
// is drawn after a reading that holds the Card it issued
func TestAYesReadsTheAccountOnceForEachStep(t *testing.T) {
	loads := 0
	r := newDraftRigOn(t, readSource{stubDomainSource{yaml: rulesYAML}, &loads}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
	}))
	s := &readStore{MemoryStore: r.store}
	r.h.store = s
	for _, most := range []int{2000, 5000} { // a new agent, and a change of it
		_, d := func() (int, map[string]any) {
			rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae",
				"rules": []any{map[string]any{"tool": "read_charge", "each_call": "runs"}, map[string]any{"tool": "refund_charge", "each_call": "runs",
					"limits": []any{map[string]any{"of": "sum(amount)", "most": most, "currency": "EUR", "window": "calendar_day", "past": "asks"}}}},
				"actions": []any{map[string]any{"tool": "read_charge", "action": "read_charge"}, map[string]any{"tool": "refund_charge", "action": "refund_charge"}}})
			var out map[string]any
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			return rr.Code, out
		}()
		rr := doApproved(t, r.mux, admin(), http.MethodPost, fmt.Sprintf("/v1/me/agent-drafts/%v/complete", d["id"]), map[string]any{"version": d["version"], "suggested": []any{}, "time_zone": "Europe/Paris"})
		_ = json.Unmarshal(rr.Body.Bytes(), &d)
		s.gave, s.held, loads = nil, nil, 0
		if rr = doApproved(t, r.mux, admin(), http.MethodPost, fmt.Sprintf("/v1/me/agent-drafts/%v/confirm", d["id"]), map[string]any{"version": d["version"]}); rr.Code != http.StatusOK {
			t.Fatalf("a yes: %d %s", rr.Code, rr.Body)
		}
		if len(s.gave) != 2 || loads != 2 {
			t.Errorf("a yes read the account's Cards %d times and its tools %d times, not once before and once after", len(s.gave), loads)
		}
		if after := s.gave[len(s.gave)-1]; len(after) == 0 || after[0].Aggregates[0].Limit != int64(most) {
			t.Errorf("a yes's answer is drawn beside the Cards as they were before it: %+v", after)
		}
		for i, ms := range s.gave {
			if now, _ := json.Marshal(ms); string(now) != s.held[i] {
				t.Error("a step of the yes changed the list it was given")
			}
		}
	}
}

// The same yes where it connects an app too: once more, for the words of what it connects, and no more than that.
func TestAYesThatConnectsAnAppReadsTheAccountOnceMore(t *testing.T) {
	loads := 0
	r := newConnectRigOn(t, newDraftRigOn(t, readSource{stubDomainSource{yaml: refundCentsYAML}, &loads}))
	s := &readStore{MemoryStore: r.store}
	r.h.store = s
	_, d := r.draft(nil)
	path, body := fmt.Sprintf("/v1/me/agent-drafts/%v/confirm", d["id"]), fmt.Sprintf(`{"version":"%v"}`, d["version"])
	s.gave, loads = nil, 0
	if code, out := r.call(r.phone, http.MethodPost, path, body, r.signed(r.approvalKey, path, body, "")); code != http.StatusOK {
		t.Fatalf("a yes that connects: %d %v", code, out)
	}
	if len(s.gave) > 3 || loads != 3 {
		t.Errorf("a yes that connects an app read the account's Cards %d times and its tools %d times", len(s.gave), loads)
	}
}
