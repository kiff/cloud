package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: whoever tightens a limit reads before their yes what's counted already and what that does to the next call, and the Card
// then holds it; with nothing counted nothing is said, and where it can't be read there's nothing to approve
// Category: authority, truth of what's said
// Attack: "never more than three a day in all", said at noon after six looks, is signed as three a day with no word that nothing more
// goes; the same change gives three more
func TestAChangeSaysWhatIsCountedAlready(t *testing.T) {
	read := tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true}
	limit := func(most int, past string, with ...string) map[string]any {
		l := map[string]any{"of": "count", "most": most, "window": "calendar_day", "past": past}
		if len(with) > 0 {
			l["with"] = []any{map[string]any{"tool": with[0]}}
		}
		return l
	}
	body := func(charge, post []any) map[string]any {
		return map[string]any{"agent_id": "rae", "label": "Rae",
			"rules":   []any{map[string]any{"tool": "read_charge", "each_call": "runs", "limits": charge}, map[string]any{"tool": "post_message", "each_call": "runs", "limits": post}},
			"actions": []any{map[string]any{"tool": "read_charge", "action": "read_charge"}, map[string]any{"tool": "post_message", "action": "post_message"}}}
	}
	look := func(r *draftRig, id string, at time.Time) (mandate.Decision, error) {
		ms, err := r.store.List(context.Background(), "t1")
		if err != nil || len(ms) == 0 {
			return mandate.Decision{}, fmt.Errorf("no Card: %v", err)
		}
		return mandate.NewAuthorizer(r.store, nil, func() time.Time { return at }).Authorize(context.Background(), "t1", id,
			mandate.Request{Subject: "rae", Domain: gatewayDomain, DomainID: ms[0].DomainID, Action: "read_charge"})
	}
	setUp := func(t *testing.T) *draftRig {
		r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{"read_charge": read, "post_message": read}))
		b := body([]any{limit(7, "refused")}, []any{limit(5, "refused")})
		out := doIn(t, r.mux, admin(), "en", http.MethodPost, "/v1/me/agent-drafts/preview", b)
		if s := mustJSON(t, out["category_lines"]); strings.Contains(s, "counted") {
			t.Errorf("a new agent has had nothing: %s", s)
		}
		b["openings_digest"], b["suggested"] = out["openings_digest"], []any{}
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b); rr.Code != http.StatusCreated {
			t.Fatalf("set up: %d %s", rr.Code, rr.Body)
		}
		for i := range 6 {
			d, err := look(r, fmt.Sprint("look-", i), r.now)
			if err != nil || d.Outcome != mandate.OutcomeWithinLimit {
				t.Fatalf("look %d: %+v %v", i, d, err)
			}
		}
		return r
	}
	lines := func(t *testing.T, r *draftRig, b map[string]any, lang string) []string {
		t.Helper()
		out := doIn(t, r.mux, admin(), lang, http.MethodPost, "/v1/me/agent-drafts/preview", b)
		if strings.Contains(mustJSON(t, out["cards"]), beginsKey+`"`) {
			t.Errorf("a Card's terms carry what its lines were made from: %s", mustJSON(t, out["cards"]))
		}
		var said []string
		for _, l := range jsonObjects(out["category_lines"]) {
			said = append(said, jsonStr(l["words"]))
		}
		return said
	}
	for name, c := range map[string]struct {
		limits []any
		want   string
	}{
		"past it refuses":   {[]any{limit(3, "refused", "post_message")}, "Already counted: 6 of 3, so the next call is refused"},
		"past it asks":      {[]any{limit(3, "asks", "post_message")}, "Already counted: 6 of 3, so you're asked before the next call"},
		"some is left":      {[]any{limit(9, "refused", "post_message")}, "Already counted: 6 of 9"},
		"none is left, now": {[]any{limit(6, "refused", "post_message")}, "Already counted: 6 of 6, so the next call is refused"},
	} {
		t.Run(name, func(t *testing.T) {
			r := setUp(t)
			b := body(c.limits, nil)
			said := lines(t, r, b, "en")
			at := slices.Index(said, c.want)
			if at < 1 || !strings.Contains(said[at-1], "calls a day") {
				t.Fatalf("right under its limit, %q: %q", c.want, said)
			}
			if fr := lines(t, r, b, "fr"); !slices.ContainsFunc(fr, func(s string) bool {
				return strings.Contains(s, "6") && strings.Contains(strings.ToLower(s), "compté")
			}) {
				t.Errorf("in French: %q", fr)
			}
			out := doIn(t, r.mux, admin(), "en", http.MethodPost, "/v1/me/agent-drafts/preview", b)
			b["openings_digest"], b["suggested"] = out["openings_digest"], []any{}
			if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b); rr.Code != http.StatusCreated {
				t.Fatalf("the yes: %d %s", rr.Code, rr.Body)
			}
			d, err := look(r, "one-more", r.now.Add(time.Minute))
			if err != nil || (d.Outcome == mandate.OutcomeWithinLimit) != (name == "some is left") {
				t.Errorf("the next call: %s %v", d.Outcome, err)
			}
			// Said once more with nothing changed, it's the Card as it stands.
			if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", b); strings.Contains(rr.Body.String(), "Already counted") {
				t.Errorf("a change of nothing: %s", rr.Body)
			}
		})
	}
	t.Run("it can't be read", func(t *testing.T) {
		r := setUp(t)
		r.store.FailDrawsWith(errors.New("no database"))
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body([]any{limit(3, "refused", "post_message")}, nil))
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		if rr.Code != http.StatusServiceUnavailable || out["cards"] != nil {
			t.Errorf("served to be approved: %d %s", rr.Code, rr.Body)
		}
	})
}

// Invariant: where what was counted can't be put on a change's Cards, the change isn't served to be approved
// Category: authority, truth of what's said
// Attack: a Card is shown with other totals than it's issued with, or one Card of the change can't be drawn, so its count is carried at
// the yes with no line before it
// Refused: a change that waits for a yes, and a preview of one; one that's answered, or that sets up a new agent, asks nothing
func TestACountThatCantBeSaidIsntServed(t *testing.T) {
	r := newDraftRig(t)
	total := func(n int64) mandate.Aggregate {
		return mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: n, Window: mandate.WindowCalendarDay}
	}
	card := mandate.Mandate{ID: "a", TenantID: "t1", Subject: "rae", Domain: gatewayDomain, Grants: []mandate.Grant{{Action: "read_charge"}},
		Aggregates: []mandate.Aggregate{total(3), mandate.KIFFGuard()}}
	shown := func(totals int) map[string]any {
		as := []any{}
		for range totals {
			as = append(as, map[string]any{"quantity": "count"})
		}
		return map[string]any{"aggregates": as}
	}
	waits := agentdrafts.D{Revision: true, Status: agentdrafts.Draft, ExpiresAt: r.now.Add(time.Hour)}
	for name, c := range map[string]struct {
		d       agentdrafts.D
		shown   []map[string]any
		drafted []mandate.Mandate
		cards   int
		unsaid  bool
	}{
		"all of it":                    {waits, []map[string]any{shown(2)}, []mandate.Mandate{card}, 1, false},
		"a total less is shown":        {waits, []map[string]any{shown(1)}, []mandate.Mandate{card}, 1, true},
		"a total more is shown":        {waits, []map[string]any{shown(3)}, []mandate.Mandate{card}, 1, true},
		"a Card isn't drawn":           {waits, []map[string]any{shown(2)}, []mandate.Mandate{card, card}, 2, true},
		"a Card can't be read":         {waits, []map[string]any{shown(2), shown(2)}, []mandate.Mandate{card}, 2, true},
		"a preview":                    {agentdrafts.D{Revision: true}, []map[string]any{shown(1)}, []mandate.Mandate{card}, 1, true},
		"answered: nothing is asked":   {agentdrafts.D{Revision: true, Status: agentdrafts.Confirmed}, []map[string]any{shown(1)}, []mandate.Mandate{card}, 1, false},
		"its time is up":               {agentdrafts.D{Revision: true, Status: agentdrafts.Draft, ExpiresAt: r.now}, nil, []mandate.Mandate{card}, 1, false},
		"a new agent has counted none": {agentdrafts.D{Status: agentdrafts.Draft, ExpiresAt: r.now.Add(time.Hour)}, nil, []mandate.Mandate{card}, 1, false},
	} {
		v := map[string]any{}
		r.h.withBeginnings(httptest.NewRequest(http.MethodGet, "/v1/me/agent-drafts/d", nil), "t1", c.d, v, c.shown, c.drafted, c.cards)
		if got := v[changeUnsaidKey] == true; got != c.unsaid {
			t.Errorf("%s: can't be said %v, want %v", name, got, c.unsaid)
		}
		if name == "all of it" {
			as := jsonObjects(c.shown[0]["aggregates"])
			if shownBeginning(as[0][beginsKey]) == nil || shownBeginning(as[1][beginsKey]) != nil {
				t.Errorf("the total alone says what it begins with, and never KIFF's own: %v", as)
			}
		}
	}
	// A total whose beginning isn't among those read has none to say.
	if putBeginnings([]map[string]any{shown(2)}, []mandate.Mandate{card}, map[string][]mandate.Beginning{}, r.now) {
		t.Error("said whole where a total's beginning is missing")
	}
}
