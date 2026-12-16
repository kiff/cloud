package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// coachCardsContract is a gateway contract declaring tools as the gateway
// writes a control tool.
func coachCardsContract(tools ...string) string {
	var b strings.Builder
	b.WriteString("domain: gateway\nentity: ToolCall\nevents: [TOOL_CALL_REQUESTED]\nstates: [requested]\ntransitions:\n  - on: TOOL_CALL_REQUESTED\n    from: \"\"\n    to: requested\nactions:\n")
	var perms []string
	for _, t := range tools {
		perms = append(perms, "tools."+t)
		b.WriteString("  - name: " + t + "\n    allowed_states: [requested]\n    required_permissions: [tools." + t + "]\n    risk: medium\n    approval: never\n    executor: cloud.proxy\n    requires_authority: true\n")
	}
	b.WriteString("permissions:\n  roles:\n    gateway_agent: [" + strings.Join(perms, ", ") + "]\n")
	return b.String()
}

// coachOwnCard is Coach's own tools as the owner signed them: a listed
// read, twenty calls a day, with the ceiling "Coach's listed tools".
func coachOwnCard(id string, actions ...string) mandate.Mandate {
	m := mandate.Mandate{
		ID: id, TenantID: "t1", Subject: "agent://coach", Domain: "gateway",
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}},
		OnExceed:   mandate.OnExceedOwner, Title: "Coach's own tools", Ceiling: mandate.CeilingCoachListed,
	}
	for _, a := range actions {
		m.Grants = append(m.Grants, mandate.Grant{Action: a})
	}
	return m
}

// Invariant: once the account connects a tool newly on KIFF's list for
// Coach, Coach's Card signed with the ceiling "Coach's listed tools" gains it
// with no new signature, and gains nothing else: not an unlisted tool, not a
// person's yes, not a stop on a Card that doesn't ask, not a listed tool the
// account hasn't connected, not one another Card already holds for Coach.
// A revoked Card gains nothing. The Card's history says the tool KIFF added,
// in the reader's words.
// Category: authority
// Attack: connect tools on the account, and count on the re-issue to carry every one of them onto Coach's Card
// Refused: only the connected listed tools the ceiling allows are added; the rest stay a person's yes
func TestCoachsCeilingCardGainsOnlyConnectedListedTools(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := mandate.NewMemoryStore()
	source := domain.NewMemorySource()
	if err := source.Create(ctx, "t1", []byte(coachCardsContract("tafs_state", "web_read", "taf_secret", "version_install", "run_stop", "taf_check", "taf_offering", "taf_estimate"))); err != nil {
		t.Fatal(err)
	}
	for _, m := range []mandate.Mandate{
		// The owner signed taf_estimate onto it, then took it off: it isn't
		// put back.
		coachOwnCard("coach-own", "tafs_state", "taf_estimate"),
		coachOwnCard("coach-own", "tafs_state"),
		// Another Card in force holds taf_check for Coach: its terms stay.
		func() mandate.Mandate { m := coachOwnCard("coach-checks", "taf_check"); m.Ceiling = ""; return m }(),
		// A revoked ceiling Card gains nothing, and the tool it held stays
		// the owner's to give again.
		coachOwnCard("coach-old", "taf_offering"),
	} {
		if err := store.Issue(ctx, m, "owner@x"); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Revoke(ctx, "t1", "coach-old", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewCoachCardsHandler(store, source).Register(mux)
	NewMandatesHandler(store, source).Register(mux)

	rr := do(t, mux, admin(), http.MethodPost, "/v1/me/coach-cards", nil)
	var got struct {
		Cards []struct {
			ID    string   `json:"id"`
			Added []string `json:"added"`
		} `json:"cards"`
	}
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &got) != nil {
		t.Fatalf("coach-cards: %d %s", rr.Code, rr.Body.String())
	}
	if len(got.Cards) != 1 || got.Cards[0].ID != "coach-own" || !slices.Equal(got.Cards[0].Added, []string{"web_read"}) {
		t.Fatalf("grew: %+v", got.Cards)
	}
	ms, _ := store.List(ctx, "t1")
	for _, m := range ms {
		var actions []string
		for _, g := range m.Grants {
			actions = append(actions, g.Action)
		}
		want := map[string][]string{"coach-own": {"tafs_state", "web_read"}, "coach-checks": {"taf_check"}, "coach-old": {"taf_offering"}}[m.ID]
		if !slices.Equal(actions, want) {
			t.Errorf("%s: %v, want %v", m.ID, actions, want)
		}
	}

	// Again: nothing more to add.
	rr = do(t, mux, admin(), http.MethodPost, "/v1/me/coach-cards", nil)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"cards":[]`) {
		t.Fatalf("again: %d %s", rr.Code, rr.Body.String())
	}

	// The history says it, in the reader's words.
	rr = do(t, mux, admin(), http.MethodGet, "/v1/me/mandates/coach-own/statement", nil)
	var st struct {
		Revisions []struct {
			By      string              `json:"changed_by"`
			Ceiling string              `json:"ceiling"`
			Added   []map[string]string `json:"added"`
		} `json:"revisions"`
	}
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &st) != nil || len(st.Revisions) != 3 {
		t.Fatalf("statement: %d %s", rr.Code, rr.Body.String())
	}
	last := st.Revisions[2]
	if last.By != mandate.CoachReissuedBy || last.Ceiling != mandate.CeilingCoachListed || len(last.Added) != 1 ||
		last.Added[0]["tool"] != "web_read" || !strings.Contains(last.Added[0]["line"], "web_read") || !strings.Contains(last.Added[0]["line"], "no new signature") {
		t.Fatalf("the history: %+v", st.Revisions)
	}
	if st.Revisions[0].Added != nil || st.Revisions[1].Added != nil {
		t.Fatalf("a signed revision reads as added: %+v", st.Revisions[:2])
	}

	// An agent's own key can't grow its Cards.
	agent := admin()
	agent.AgentID = "coach"
	if rr := do(t, mux, agent, http.MethodPost, "/v1/me/coach-cards", nil); rr.Code != http.StatusForbidden {
		t.Fatalf("an agent: %d", rr.Code)
	}
}
