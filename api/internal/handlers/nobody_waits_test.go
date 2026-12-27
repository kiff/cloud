package handlers_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/contract"
	kiffadapter "github.com/kiff/kiff/pkg/kiff/adapter"
)

// look decides a read of id's as the gateway sends it, saying that nobody waits for it where word is set.
func (r sentTrialRig) look(t *testing.T, id auth.Identity, call string, word bool) (decided, string) {
	t.Helper()
	resolved, err := r.rt.For(t.Context(), r.tnt)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = resolved.IngestRaw(t.Context(), kiffadapter.RawInput{ID: "evt-" + call, Adapter: "cloud", Type: "TOOL_CALL_REQUESTED",
		Source: "kiff-gateway", ReceivedAt: time.Now().UTC(), EntityID: call, EntityType: "ToolCall", ActorID: id.AgentID, Payload: map[string]any{}})
	rec := drivePost(t, r.serve(id), "/v1/proposals/decide", map[string]any{"id": call, "entity_id": call, "entity_type": "ToolCall", "action_name": "refund_payment",
		"actor_id": id.AgentID, "parameters": map[string]any{"amount": 100, handlers.GatewayClassParam: "read"}, "nobody_waits": word})
	var d decided
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	return d, rec.Body.String()
}

// Invariant: a look that nobody waits for is made only where the Card asks nobody and its owner set no count on it; else nothing is drawn or held, and the answer is a code
// Category: authority
// Attack: a schedule's check goes before each run of a taf whose person said "look three times a day", or "ask me first": it uses up their count, opens a card nobody sees, or tells the taf its figures
// Refused: each, drawing nothing and holding nothing; the run's own look is counted as ever, and a count that's spent has a code of its own only where the Card refuses past it
func TestALookNobodyWaitsForIsntCountedNorAsked(t *testing.T) {
	r := newSentTrialRig(t)
	count := mandate.Quantity{Kind: mandate.KindCount}
	day := func(n int64) mandate.Aggregate {
		return mandate.Aggregate{Quantity: count, Limit: n, Window: mandate.WindowCalendarDay}
	}
	for name, c := range map[string]struct {
		past    string
		totals  []mandate.Aggregate
		each    []mandate.PerActionLimit
		before  int    // the run's own looks first
		code    string // "" is made
		thenRun string // the run's own look after it
	}{
		"nobody set a count":              {mandate.OnExceedOwner, []mandate.Aggregate{mandate.KIFFGuard()}, nil, 0, "", "allowed"},
		"their count has room":            {mandate.OnExceedOwner, []mandate.Aggregate{day(1)}, nil, 0, contract.NotMadeAsksFirst, "allowed"},
		"their count, beside KIFF's stop": {mandate.OnExceedOwner, []mandate.Aggregate{mandate.KIFFGuard(), day(1)}, nil, 0, contract.NotMadeAsksFirst, "allowed"},
		"it's spent, and past it asks":    {mandate.OnExceedOwner, []mandate.Aggregate{day(1)}, nil, 1, contract.NotMadeAsksFirst, "owner_required"},
		"it's spent, and past it refuses": {mandate.OnExceedRefuse, []mandate.Aggregate{day(1)}, nil, 1, contract.NotMadeCountSpent, "blocked"},
		"each look asks":                  {mandate.OnExceedOwner, []mandate.Aggregate{day(0)}, nil, 0, contract.NotMadeAsksFirst, "owner_required"},
		"refused for another reason": {mandate.OnExceedRefuse, []mandate.Aggregate{mandate.KIFFGuard()},
			[]mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 50}}, 0, contract.NotMadeRefused, "blocked"},
	} {
		t.Run(name, func(t *testing.T) {
			agent := "looker-" + strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'z' {
					return r
				}
				return -1
			}, name)
			if err := r.store.Issue(t.Context(), mandate.Mandate{ID: "card-" + agent, TenantID: r.tnt, Subject: agent, Domain: "gateway", OnExceed: c.past,
				Grants: []mandate.Grant{{Action: "refund_payment", PerAction: c.each}}, Aggregates: c.totals, ValidFrom: time.Now().Add(-time.Hour)}, "owner"); err != nil {
				t.Fatal(err)
			}
			id := gatewayKey(agent, "")
			for i := range c.before {
				if d, body := r.look(t, id, agent+"-run-"+string(rune('a'+i)), false); d.Outcome != "allowed" {
					t.Fatalf("the run's own look: %s", body)
				}
			}
			state := func() (int64, int) {
				used, err := r.store.Used(t.Context(), r.tnt, "card-"+agent, "count", time.Now().Add(-24*time.Hour), "")
				if err != nil {
					t.Fatal(err)
				}
				held, err := r.store.Exceptions(t.Context(), r.tnt, "")
				if err != nil {
					t.Fatal(err)
				}
				return used, len(held)
			}
			used, held := state()
			d, body := r.look(t, id, agent+"-check", true)
			nowUsed, nowHeld := state()
			if nowHeld != held {
				t.Errorf("it asked its owner: %s", body)
			}
			if c.code == "" {
				if d.Outcome != "allowed" || nowUsed != used+1 {
					t.Errorf("it's let go as any look, on KIFF's stop too: %s, drawn %d", body, nowUsed-used)
				}
			} else {
				if d.Outcome != "blocked" || len(d.Reasons) != 1 || d.Reasons[0] != c.code || nowUsed != used {
					t.Errorf("%s, drawn %d; want %s", body, nowUsed-used, c.code)
				}
				var got map[string]any
				_ = json.Unmarshal([]byte(body), &got)
				if got["message"] != "not made, since nobody waits for it: "+c.code || got["exception"] != nil {
					t.Errorf("it's told more than the code: %s", body)
				}
			}
			if d, body := r.look(t, id, agent+"-its-run", false); d.Outcome != c.thenRun {
				t.Errorf("the run's own look, after the check: %s, want %s", body, c.thenRun)
			}
		})
	}
}
