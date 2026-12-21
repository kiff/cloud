package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// E1, the link "KIFF accepting a draft", table B: KIFF's guard on accept
// (KIFF_GUARD_ON_ACCEPT, guard_on_accept.go). Each row is a draft in, signed
// (the owner's approval on the submit) or not, beside the Cards in force,
// and out: the exact status and refusal, and the totals KIFF stored or
// serves. The ceiling is KIFF's own: count, 10000, calendar_day, origin
// guard, only where KIFF's rules put it, never the owner's count.

// e1Guard is KIFF's ceiling as a drafted total.
func e1Guard() map[string]any {
	return map[string]any{"quantity": "count", "limit": mandate.GuardLimit, "window": "calendar_day", "origin": "guard"}
}

// e1Reads is a Card of reads alone (rule 3): the rig's refund grant, its
// tool classed read, with the totals given.
func e1Reads(id string, totals ...map[string]any) map[string]any {
	c := card(id, "rae")
	if totals == nil {
		totals = []map[string]any{}
	}
	c["aggregates"] = totals
	return c
}

type e1GuardRow struct {
	id, why string
	inForce []mandate.Mandate
	card    map[string]any
	signed  bool
	off     bool   // the switch off: the rollback path
	class   string // refund's tool class: read where "", none recorded where "unclassed", the record unread where "unread"
	code    int
	error   string
	status  string // the draft's status where accepted: confirmed (signed) or draft (waiting)
	guards  int    // KIFF's ceilings on the stored draft's Card where accepted
	totals  int    // every total on it
}

func TestE1DraftAcceptGuard(t *testing.T) {
	const unmarked = "a count of 10000 calls a calendar_day is KIFF's own safety ceiling: send it with origin guard, or set a count of your own"
	owner := map[string]any{"quantity": "sum(amount_cents)", "limit": 200000, "window": "calendar_day"}
	plainCount := map[string]any{"quantity": "count", "limit": mandate.GuardLimit, "window": "calendar_day"}
	inForceGuarded := mandate.Mandate{ID: "e1-kept", TenantID: "t1", Subject: "rae", Domain: "gateway",
		Grants:     []mandate.Grant{{Action: "refund", PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 15000}}}},
		Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}}
	rows := []e1GuardRow{
		// B1: run 19, KIFF's ceiling reached tafs cloud unmarked and was read as the owner's count.
		{id: "B1 the ceiling's shape unmarked, new", why: "run 19: never the owner's count of 10,000",
			card: e1Reads("e1-b1", plainCount), code: http.StatusUnprocessableEntity, error: unmarked},
		{id: "B1 the same, signed", why: "run 19, through the owner's own submit too",
			card: e1Reads("e1-b1s", plainCount), signed: true, code: http.StatusUnprocessableEntity, error: unmarked},
		// B2: KIFF's own ceiling, marked, where KIFF puts it: taken as it is.
		{id: "B2 a reads Card with the ceiling marked, signed", why: "rule 3, the bytes signed are the bytes stored",
			card: e1Reads("e1-b2", e1Guard()), signed: true, code: http.StatusCreated, status: "confirmed", guards: 1, totals: 1},
		// B3: a Card KIFF adds its ceiling to.
		{id: "B3 a reads Card with no total, unsigned", why: "rule 3: KIFF adds its ceiling, and the draft waits for its owner",
			card: e1Reads("e1-b3"), code: http.StatusCreated, status: "draft", guards: 1, totals: 1},
		// B4: a draft's own guard where KIFF puts none.
		{id: "B4 a guard beside the owner's total, unsigned", why: "KIFF strips it: the owner's total binds the Card",
			card: e1Reads("e1-b4", owner, e1Guard()), code: http.StatusCreated, status: "draft", guards: 0, totals: 1},
		{id: "B4 the same, signed", why: "removing a signed ceiling widens past the signature",
			card: e1Reads("e1-b4s", owner, e1Guard()), signed: true, code: http.StatusConflict, error: ceilingNotKIFFs},
		// B5: a revision of a Card in force signed with KIFF's ceiling keeps it.
		{id: "B5 a revision with no total of the owner's", why: "a signed ceiling is never taken away",
			inForce: []mandate.Mandate{inForceGuarded}, card: e1Reads("e1-kept"), code: http.StatusCreated, status: "draft", guards: 1, totals: 1},
		// The same on a change's Card, which KIFF's rules give no ceiling
		// (NeedsGuard): kept only because the Card in force was signed with it.
		{id: "B5 a change's new Card with no total", why: "KIFF's rules put no ceiling on a change's Card, so it bounds nothing",
			class: "write", card: e1Reads("e1-b5w"), code: http.StatusBadRequest, error: "card 0: mandate: invalid: a mandate with no aggregate bounds nothing"},
		// B6: the tools' connection isn't connected yet, so KIFF has no class for them and can't add its count: the
		// refusal says how (draft again once connected), never asks the owner for a figure.
		{id: "B6 a reads Card with no total, its tools unclassed", why: "run 01: a refusal with no how made Coach ask the person for a figure",
			class: "unclassed", card: e1Reads("e1-b6"), code: http.StatusBadRequest, error: "card 0: " + errToolsUnclassed},
		{id: "B6 the same with the tools' record unread", why: "an unread record says nothing of a tool's connection",
			class: "unread", card: e1Reads("e1-b6u"), code: http.StatusBadRequest, error: "card 0: mandate: invalid: a mandate with no aggregate bounds nothing"},
		{id: "B6 the same with the switch off", why: "KIFF adds no count there, so it never says it will",
			class: "unclassed", off: true, card: e1Reads("e1-b6o"), code: http.StatusBadRequest, error: "card 0: mandate: invalid: a mandate with no aggregate bounds nothing"},
		{id: "B5 a change's revision with no total of the owner's", why: "a signed ceiling is never taken away, though the rules would add none",
			class: "write", inForce: []mandate.Mandate{inForceGuarded}, card: e1Reads("e1-kept"), code: http.StatusCreated, status: "draft", guards: 1, totals: 1},
		{id: "B5 a revision that adds the owner's total", why: "the owner's own total binds it now: the ceiling goes",
			inForce: []mandate.Mandate{inForceGuarded}, card: e1Reads("e1-kept", owner), code: http.StatusCreated, status: "draft", guards: 0, totals: 1},
		// B6: the switch off, the rollback path: the shape unmarked is taken as before.
		{id: "B6 the switch off", why: "KIFF_GUARD_ON_ACCEPT off: as before cloud#837",
			card: e1Reads("e1-b6", plainCount), off: true, code: http.StatusCreated, status: "draft", guards: 0, totals: 1},
	}
	for _, row := range rows {
		t.Run(row.id, func(t *testing.T) {
			class := row.class
			if class == "" {
				class = "read"
			}
			tools := classedTools{"refund": {Class: class, Known: true, HandsOutRead: true}}
			if class == "unclassed" {
				tools = classedTools{}
			}
			var titles GatewayToolTitles = tools
			if class == "unread" {
				titles = unreadableClasses{}
			}
			opts := []MandatesOption{WithMandatesToolTitles(titles)}
			if !row.off {
				opts = append(opts, WithGuardOnAccept(true))
			}
			r := newDraftRig(t, opts...)
			for _, m := range row.inForce {
				m.ValidFrom, m.ValidUntil = r.now.Add(-24*60*60*1e9), r.now.Add(24*60*60*1e9)
				if err := r.store.Issue(context.Background(), m, "alice"); err != nil {
					t.Fatal(err)
				}
			}
			body := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{row.card}}
			var code int
			var out map[string]any
			if row.signed {
				code, out = r.submit(admin(), body)
			} else {
				rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", body)
				code = rr.Code
				_ = json.Unmarshal(rr.Body.Bytes(), &out)
			}
			got, _ := out["error"].(string)
			if code != row.code || got != row.error {
				t.Fatalf("%s (%s)\n got %d %q\nwant %d %q", row.id, row.why, code, got, row.code, row.error)
			}
			if row.error != "" {
				return
			}
			if out["status"] != row.status {
				t.Fatalf("%s: status %v, want %s", row.id, out["status"], row.status)
			}
			stored, err := r.drafts.Get(context.Background(), "t1", out["id"].(string))
			if err != nil {
				t.Fatal(err)
			}
			var cards []struct {
				Aggregates []map[string]any `json:"aggregates"`
			}
			if err := json.Unmarshal(stored.Cards, &cards); err != nil || len(cards) != 1 {
				t.Fatalf("stored %s: %v", stored.Cards, err)
			}
			guards := 0
			for _, a := range cards[0].Aggregates {
				if a["origin"] == "guard" {
					guards++
					if a["quantity"] != "count" || a["limit"] != float64(mandate.GuardLimit) || a["window"] != "calendar_day" {
						t.Fatalf("%s: a ceiling of another shape: %v", row.id, a)
					}
				}
			}
			if guards != row.guards || len(cards[0].Aggregates) != row.totals {
				t.Fatalf("%s (%s): stored totals %v, want %d ceilings of %d totals", row.id, row.why, cards[0].Aggregates, row.guards, row.totals)
			}
		})
	}
}
