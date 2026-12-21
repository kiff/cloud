package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// E1, the link "KIFF accepting a draft", table E: the draft's own refusals
// (draftCards), the kinds a Card may sign, and what the stored draft serves.
// Each row is a draft in and the exact status and refusal out; the served
// rows read the draft KIFF answers with.
func TestE1DraftAcceptDraftsOwnRefusals(t *testing.T) {
	refundCard := func(id, holder string, change func(c map[string]any)) map[string]any {
		c := card(id, holder)
		if change != nil {
			change(c)
		}
		return c
	}
	grant := func(c map[string]any) map[string]any { return c["grants"].([]map[string]any)[0] }
	served := func(field string) func(c map[string]any) { return func(c map[string]any) { grant(c)[field] = "x" } }
	many := []any{}
	for i := 0; i < 21; i++ {
		many = append(many, card(fmt.Sprintf("e1-m%d", i), "rae"))
	}
	guessedDelete := classedTools{"refund": {Class: "delete", Floor: "irreversible", Known: true, HandsOutRead: true}}
	for _, row := range []struct {
		id, why string
		tools   classedTools // the account's tools' stored classes; nil: none stored
		first   map[string]any
		body    map[string]any
		code    int
		error   string
	}{
		// E1: what KIFF serves on a grant never comes back as a term (A3 has tool_class).
		{"E1 kind_floor sent back", "served, never a term", nil, nil,
			map[string]any{"agent_id": "rae", "cards": []any{refundCard("e1-e1", "rae", served("kind_floor"))}}, http.StatusBadRequest, "card 0: json: unknown field \"kind_floor\""},
		{"E1 kind_choices sent back", "served, never a term", nil, nil,
			map[string]any{"agent_id": "rae", "cards": []any{refundCard("e1-e1", "rae", served("kind_choices"))}}, http.StatusBadRequest, "card 0: json: unknown field \"kind_choices\""},
		{"E1 gate sent back", "served, never a term", nil, nil,
			map[string]any{"agent_id": "rae", "cards": []any{refundCard("e1-e1", "rae", served("gate"))}}, http.StatusBadRequest, "card 0: json: unknown field \"gate\""},
		{"E1 gate_why sent back", "served, never a term", nil, nil,
			map[string]any{"agent_id": "rae", "cards": []any{refundCard("e1-e1", "rae", served("gate_why"))}}, http.StatusBadRequest, "card 0: json: unknown field \"gate_why\""},
		// E2: a tool that moves an amount is limited on that amount (kiff/tafs#138).
		{"E2 an amount bounded by a count alone", "a call count lets each call move any amount", nil, nil,
			map[string]any{"agent_id": "rae", "cards": []any{refundCard("e1-e2", "rae", func(c map[string]any) {
				c["grants"] = []map[string]any{{"action": "refund"}}
				c["aggregates"] = []map[string]any{{"quantity": "count", "limit": 5, "window": "calendar_day"}}
			})}}, http.StatusBadRequest, "card 0: limit the amount of refund(amount_cents) with per_action_max or an aggregate on sum(<amount>); a call count alone lets each call move any amount"},
		// E3: the draft's own shape.
		{"E3 no Cards", "1 to 20 Cards", nil, nil,
			map[string]any{"agent_id": "rae", "cards": []any{}}, http.StatusBadRequest, "a draft has between 1 and 20 Cards, or none with no_tools"},
		{"E3 21 Cards", "1 to 20 Cards", nil, nil,
			map[string]any{"agent_id": "rae", "cards": many}, http.StatusBadRequest, "a draft has between 1 and 20 Cards, or none with no_tools"},
		{"E3 no_tools with a Card", "no_tools has none", nil, nil,
			map[string]any{"agent_id": "rae", "no_tools": true, "cards": []any{card("e1-n", "rae")}}, http.StatusBadRequest, "a draft with no_tools has no Cards"},
		{"E3 the same id twice", "one Card per id", nil, nil,
			map[string]any{"agent_id": "rae", "cards": []any{card("e1-t", "rae"), card("e1-t", "rae")}}, http.StatusBadRequest, "card 1: the draft names this Card twice"},
		{"E3 a Card held by another agent", "a draft's Cards are its agent's", nil, nil,
			map[string]any{"agent_id": "rae", "cards": []any{card("e1-o", "bo")}}, http.StatusBadRequest, "card 0: a draft's Cards are held by its agent alone"},
		{"E3 another agent's Card id", "a draft never takes another agent's Card", nil,
			map[string]any{"agent_id": "bo", "cards": []any{card("e1-bo", "bo")}},
			map[string]any{"agent_id": "rae", "cards": []any{card("e1-bo", "rae")}}, http.StatusConflict, "card 0: a Card with this id exists, and it isn't this agent's alone and in force"},
		// E5: a signed kind is never below the tool's floor, nor on a tool KIFF has no class for.
		{"E5 a kind below the floor", "a guessed delete's floor is irreversible", guessedDelete, nil,
			map[string]any{"agent_id": "rae", "cards": []any{refundCard("e1-k", "rae", func(c map[string]any) { grant(c)["kind"] = "write" })}},
			http.StatusBadRequest, "card 0: refund's kind is write, below the lowest a Card may sign for it (irreversible): something other than its name says what it does, so its kind stays irreversible"},
		{"E5 a kind at the floor", "the floor itself may be signed", guessedDelete, nil,
			map[string]any{"agent_id": "rae", "cards": []any{refundCard("e1-k", "rae", func(c map[string]any) { grant(c)["kind"] = "delete" })}},
			http.StatusCreated, ""},
		{"E5 a kind on a tool with no class", "KIFF can't tell whether it lowers it", nil, nil,
			map[string]any{"agent_id": "rae", "cards": []any{refundCard("e1-k", "rae", func(c map[string]any) { grant(c)["kind"] = "irreversible" })}},
			http.StatusBadRequest, "card 0: refund's kind is irreversible, but KIFF has no class stored for it yet, so it can't say whether that lowers it; try again once the tool is recorded, or sign it with no kind"},
	} {
		t.Run(row.id, func(t *testing.T) {
			var opts []MandatesOption
			if row.tools != nil {
				opts = append(opts, WithMandatesToolTitles(row.tools))
			}
			r := newDraftRig(t, opts...)
			if row.first != nil {
				if code, out := r.submit(admin(), row.first); code != http.StatusCreated {
					t.Fatalf("the Card before: %d %v", code, out)
				}
			}
			code, out := r.submit(admin(), row.body)
			got, _ := out["error"].(string)
			if code != row.code || got != row.error {
				t.Fatalf("%s (%s)\n got %d %q\nwant %d %q", row.id, row.why, code, got, row.code, row.error)
			}
		})
	}
}

// E8: run 19, KIFF's ceiling reached tafs cloud unmarked. The draft KIFF
// serves carries it with its mark, and no line of the Card draws it as a
// count: the owner never set it.
func TestE1DraftAcceptServesTheCeilingMarkedAndUndrawn(t *testing.T) {
	r := newDraftRig(t, WithGuardOnAccept(true), WithMandatesToolTitles(classedTools{"refund": tooloutcome.ToolClass{Class: "read", Known: true, HandsOutRead: true}}))
	c := card("e1-e8", "rae")
	c["aggregates"] = []map[string]any{}
	rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}})
	if rr.Code != http.StatusCreated {
		t.Fatalf("draft: %d %s", rr.Code, rr.Body.String())
	}
	var d struct {
		Cards []struct {
			Aggregates []map[string]any `json:"aggregates"`
			Lines      []string         `json:"lines"`
		} `json:"cards"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || len(d.Cards) != 1 {
		t.Fatalf("served: %v %s", err, rr.Body.String())
	}
	marked := 0
	for _, a := range d.Cards[0].Aggregates {
		if a["origin"] != "guard" {
			t.Fatalf("a total served without the ceiling's mark: %v", a)
		}
		marked++
	}
	if marked != 1 {
		t.Fatalf("served totals %v, want KIFF's ceiling alone, marked", d.Cards[0].Aggregates)
	}
	if len(d.Cards[0].Lines) == 0 {
		t.Fatalf("the draft serves no lines to read: %s", rr.Body.String())
	}
	for _, l := range d.Cards[0].Lines {
		if strings.Contains(l, "10000") || strings.Contains(l, "10,000") || strings.Contains(l, "10 000") {
			t.Fatalf("a line draws KIFF's ceiling as a count: %q", l)
		}
	}
}

// KIFF's ceiling can be on for a test account alone (KIFF_GUARD_ON_ACCEPT_TENANTS) before every account takes it: a
// Card drafted with no total is served with KIFF's ceiling on that account, and refused as bounding nothing on
// another, as before.
func TestKIFFsCeilingIsOnForTheAccountsNamedAlone(t *testing.T) {
	tools := WithMandatesToolTitles(classedTools{"refund": tooloutcome.ToolClass{Class: "read", Known: true, HandsOutRead: true}})
	draft := func(r *draftRig) int {
		c := card("e1-tenant", "rae")
		c["aggregates"] = []map[string]any{}
		return do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}}).Code
	}
	if code := draft(newDraftRig(t, WithGuardOnAcceptFor([]string{" t1 ", ""}), tools)); code != http.StatusCreated {
		t.Fatalf("the account named: %d", code)
	}
	if code := draft(newDraftRig(t, WithGuardOnAcceptFor([]string{"t_other"}), tools)); code == http.StatusCreated {
		t.Fatalf("another account: %d", code)
	}
	if code := draft(newDraftRig(t, WithGuardOnAccept(true), tools)); code != http.StatusCreated {
		t.Fatalf("every account: %d", code)
	}
}
