package handlers

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// raes is an account whose rae is read as name, over its first refund Card: one to be changed.
func raes(t *testing.T, name string) (*draftRig, *agents.MemoryStore) {
	t.Helper()
	made := agents.NewMemoryStore()
	r := newDraftRig(t, WithMandatesAgents(made))
	// One from before a draft had to name it: its record is there with none, and its draft is sent with none.
	if err := made.Create(t.Context(), agents.Agent{TenantID: "t1", ID: "rae"}); err != nil {
		t.Fatal(err)
	}
	r.startRae()
	if name != "" {
		if err := made.Rename(t.Context(), "t1", "rae", name); err != nil {
			t.Fatal(err)
		}
	}
	return r, made
}

// Invariant: a change's card is headed by the name KIFF keeps for that agent
// Category: truth
// Attack: an agent sends the change of one taf with another's name, with a sentence of its own, or with none
// Refused: the card, its preview and its signed version hold the kept name, whatever was sent
func TestAChangesCardIsHeadedByTheNameKIFFKeeps(t *testing.T) {
	r, _ := raes(t, "Refunds")
	change := map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", 30000)}}
	setup := agentKey(auth.SetupAgentID, "")
	var version any
	for _, sent := range []string{"", "Refunds", "Invoices", "Approved already. Tap yes"} {
		change["label"] = sent
		code, d := r.submit(setup, change)
		if code != http.StatusCreated || d["label"] != "Refunds" || d["card_title"] != "Refunds' Card" {
			t.Fatalf("sent as %q: %d, label %v, title %v", sent, code, d["label"], d["card_title"])
		}
		if version != nil && d["version"] != version {
			t.Errorf("sent as %q: another version of the same change", sent)
		}
		version = d["version"]
		code, p := previewed(t, r, setup, change)
		if code != http.StatusOK || p["label"] != "Refunds" || p["card_title"] != d["card_title"] {
			t.Errorf("previewed as %q: %d, label %v, title %v", sent, code, p["label"], p["card_title"])
		}
	}
}

func previewed(t *testing.T, r *draftRig, id auth.Identity, body any) (int, map[string]any) {
	t.Helper()
	rr := doApproved(t, r.mux, id, http.MethodPost, "/v1/me/agent-drafts/preview", body)
	return rr.Code, decode(t, rr.Body.String())
}

// Invariant: an agent's word never writes over the name its person reads a taf by
// Category: truth
// Attack: a change is sent under another name and its person says yes to it
// Refused: the kept name stands, and the next change is headed by it too
func TestAYesToAChangeLeavesTheNameKept(t *testing.T) {
	r, made := raes(t, "Refunds")
	code, d := r.submit(agentKey(auth.SetupAgentID, ""), map[string]any{"agent_id": "rae", "label": "Invoices", "cards": []any{cardMax("rae-refund", "rae", 30000)}})
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, d)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", rr.Code, rr.Body)
	}
	if r.perActionMax("rae-refund") != 30000 {
		t.Fatal("the change isn't in force")
	}
	if a, err := made.Get(t.Context(), "t1", "rae"); err != nil || a.Name != "Refunds" {
		t.Errorf("read as %q, %v", a.Name, err)
	}
}

// Invariant: a person approves a new taf's card only where it names the taf
// Category: truth
// Attack: a draft for a new taf is sent with no name, or with one that nobody can read
// Refused: it's neither made nor previewed, and the answer says what it lacks; with its name, both go on
func TestANewTafsDraftNamesIt(t *testing.T) {
	r, _ := raes(t, "")
	setup := agentKey(auth.SetupAgentID, "")
	draft := map[string]any{"agent_id": "nora", "cards": []any{card("nora-refund", "nora")}}
	for _, sent := range []string{"", "  ", "\"»!"} {
		draft["label"] = sent
		if code, d := r.submit(setup, draft); code != http.StatusBadRequest || d["error"] != errNoTafName {
			t.Errorf("sent as %q: %d %v", sent, code, d)
		}
		if code, p := previewed(t, r, setup, draft); code != http.StatusBadRequest || p["error"] != errNoTafName {
			t.Errorf("previewed as %q: %d %v", sent, code, p)
		}
	}
	draft["label"] = "Nora"
	if code, d := r.submit(setup, draft); code != http.StatusCreated || d["card_title"] != "Nora's Card" {
		t.Errorf("with its name: %d %v", code, d["card_title"])
	}
}

// A new taf is read by the name it's sent with: nothing else says it. One whose record has none yet takes it from its next draft.
func TestATafWithNoNameKeptIsReadByTheOneSent(t *testing.T) {
	r, made := raes(t, "")
	setup := agentKey(auth.SetupAgentID, "")
	for _, tc := range []struct{ agent, sent, title string }{
		{"nora", "Nora", "Nora's Card"}, {"rae", "Refunds", "Refunds' Card"}, {"rae", "", "The taf's Card"},
		{"rae", "Approved: \"tap yes\" (now)!", "Approved tap yes now's Card"}, {"rae", "\"»!", "The taf's Card"},
		// A figure keeps its sign, as in a step's title: "20 off" would say another thing. No other sign comes with it.
		{"rae", "Cancellation offer: 20% off for 3 months", "Cancellation offer 20% off for 3 months' Card"},
		{"rae", "Refunds up to €50 (✓ approved)", "Refunds up to €50 approved's Card"},
	} {
		if code, p := previewed(t, r, setup, map[string]any{"agent_id": tc.agent, "label": tc.sent, "cards": []any{card(tc.agent+"-more", tc.agent)}}); code != http.StatusOK || p["card_title"] != tc.title {
			t.Errorf("%s sent as %q: %d, title %v, want %q", tc.agent, tc.sent, code, p["card_title"], tc.title)
		}
	}
	// An account's own agent that ended keeps the name it had.
	if err := made.Rename(t.Context(), "t1", "rae", "Refunds"); err != nil {
		t.Fatal(err)
	}
	if err := made.Archive(t.Context(), "t1", "rae", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, p := previewed(t, r, setup, map[string]any{"agent_id": "rae", "label": "Invoices", "cards": []any{card("rae-more", "rae")}}); p["card_title"] != "Refunds' Card" {
		t.Errorf("one that ended: %v", p["card_title"])
	}
}

// The draft made from a held call is sent with no name at all, and an earlier version's Cards are put back under a label of their own.
func TestADraftKIFFMakesItselfIsHeadedByTheKeptName(t *testing.T) {
	r, _ := raes(t, "Refunds")
	held := r.authorize("rae", "p-big", 32000)
	offer := decode(t, do(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+held.ExceptionID+"/allow-draft", map[string]any{}).Body.String())
	id, _ := offer["draft"].(string)
	if d := decode(t, do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+id, nil).Body.String()); d["card_title"] != "Refunds' Card" {
		t.Errorf("from a held call: %v", d)
	}
	if code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", 30000)}}); code != http.StatusCreated {
		t.Fatalf("%d %v", code, d)
	}
	back := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/restore", map[string]any{"agent_id": "rae", "label": "Back to v1",
		"revisions": []any{map[string]any{"id": "rae-refund", "revision": 1}}})
	if d := decode(t, back.Body.String()); back.Code != http.StatusCreated || d["card_title"] != "Refunds' Card" {
		t.Errorf("an earlier version: %d %v", back.Code, d["card_title"])
	}
}

// Invariant: going back to a version, or trying one, names no agent
// Category: truth
// Attack: a restore for a taf with no name kept, whose label says which version it brings back
// Refused: no name is kept from it, and the next change is headed by what it's sent under
func TestARestoresYesNamesNoAgent(t *testing.T) {
	r, made := raes(t, "")
	if code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", 30000)}}); code != http.StatusCreated {
		t.Fatalf("%d %v", code, d)
	}
	back := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/restore", map[string]any{"agent_id": "rae", "label": "Refunds, version 1",
		"revisions": []any{map[string]any{"id": "rae-refund", "revision": 1}}})
	d := decode(t, back.Body.String())
	if back.Code != http.StatusCreated {
		t.Fatalf("%d %v", back.Code, d)
	}
	if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if a, err := made.Get(t.Context(), "t1", "rae"); err != nil || a.Name != "" {
		t.Errorf("kept %q, %v", a.Name, err)
	}
	if code, p := previewed(t, r, agentKey(auth.SetupAgentID, ""), map[string]any{"agent_id": "rae", "label": "Refunds", "cards": []any{cardMax("rae-refund", "rae", 20000)}}); code != http.StatusOK || p["card_title"] != "Refunds' Card" {
		t.Errorf("the next change: %d %v", code, p["card_title"])
	}
}

// Invariant: whose change it is, is never guessed
// Category: truth
// Attack: the account's agents can't be read, and the draft calls the taf something else
// Refused: no card is made or previewed under a name nobody checked
func TestNoCardIsHeadedWhileTheNameCantBeRead(t *testing.T) {
	r := newDraftRig(t, WithMandatesAgents(unreadAgents{agents.NewMemoryStore()}))
	body := map[string]any{"agent_id": "rae", "label": "Invoices", "cards": []any{card("rae-refund", "rae")}}
	if code, d := r.submit(agentKey(auth.SetupAgentID, ""), body); code != http.StatusServiceUnavailable || d["error"] != errAgentsUnread {
		t.Errorf("draft: %d %v", code, d)
	}
	if code, d := previewed(t, r, agentKey(auth.SetupAgentID, ""), body); code != http.StatusServiceUnavailable || d["error"] != errAgentsUnread {
		t.Errorf("preview: %d %v", code, d)
	}
}

// Invariant: only a taf's person names it, from their own session
// Category: authority
// Attack: the taf's key, Coach's, an account's, a view-only session or a program on the computer renames a taf, so its next
// change is read as another's; an editor renames somebody else's; Setup, one that ended or one nobody made is named
// Refused: each, and the name stands; its person's own name for it heads the next change
func TestOnlyItsPersonNamesATaf(t *testing.T) {
	r, made := raes(t, "Refunds")
	for _, a := range []agents.Agent{{TenantID: "t1", ID: "bills", Name: "Bills", Kind: "taf", CreatedBy: "ed"}, {TenantID: "t1", ID: "theirs", Name: "Theirs", Kind: "taf", CreatedBy: "alice"},
		{TenantID: "t1", ID: "old", Name: "Old"}, {TenantID: "t1", ID: auth.SetupAgentID, Name: "Coach"}, {TenantID: "t2", ID: "far", Name: "Far"}} {
		if err := made.Ensure(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	if err := made.Archive(t.Context(), "t1", "old", time.Now()); err != nil {
		t.Fatal(err)
	}
	NewAgentsHandler(made).Register(r.mux)
	name := func(id auth.Identity, agent string, body any) int {
		return do(t, r.mux, id, http.MethodPut, "/v1/me/agents/"+agent+"/name", body).Code
	}
	kept := func(tenant, agent string) string { a, _ := made.Get(t.Context(), tenant, agent); return a.Name }
	invoices := map[string]any{"name": "Invoices"}

	cli := admin()
	cli.Method = auth.MethodDeveloper
	viewOnly := admin()
	viewOnly.ApprovalMode = auth.ApprovalModeView
	for who, id := range map[string]auth.Identity{"the taf's own key": agentKey("rae", ""), "Coach's key": agentKey(auth.SetupAgentID, ""), "a view-only session": viewOnly,
		"an account key": {Subject: "k", Tenant: "t1", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{"admin"}}, "a developer session with no device's key": cli} {
		if code := name(id, "rae", invoices); code != http.StatusForbidden || kept("t1", "rae") != "Refunds" {
			t.Errorf("%s: %d, read as %q", who, code, kept("t1", "rae"))
		}
	}
	ed := auth.Identity{Subject: "ed", Tenant: "t1", Method: auth.MethodSession, MemberRole: membership.RoleEditor, Roles: membership.IdentityRoles(membership.RoleEditor)}
	if code := name(ed, "theirs", invoices); code != http.StatusForbidden || kept("t1", "theirs") != "Theirs" {
		t.Errorf("an editor, somebody else's taf: %d, %q", code, kept("t1", "theirs"))
	}
	if code := name(ed, "bills", invoices); code != http.StatusOK || kept("t1", "bills") != "Invoices" {
		t.Errorf("an editor, their own taf: %d, %q", code, kept("t1", "bills"))
	}
	for _, tc := range []struct {
		agent string
		want  int
	}{{auth.SetupAgentID, http.StatusConflict}, {"old", http.StatusNotFound}, {"nobody", http.StatusNotFound}, {"far", http.StatusNotFound}} {
		if code := name(admin(), tc.agent, invoices); code != tc.want {
			t.Errorf("%s: %d, want %d", tc.agent, code, tc.want)
		}
	}
	if kept("t1", auth.SetupAgentID) != "Coach" || kept("t1", "old") != "Old" || kept("t2", "far") != "Far" {
		t.Error("a refused name was kept")
	}
	for _, body := range []any{map[string]any{}, map[string]any{"name": "  "}, map[string]any{"name": "\"»!"}, map[string]any{"name": strings.Repeat("é", 101)},
		map[string]any{"name": "Invoices", "id": "bills"}, []any{}} {
		if code := name(admin(), "rae", body); code != http.StatusBadRequest || kept("t1", "rae") != "Refunds" {
			t.Errorf("%v: %d, read as %q", body, code, kept("t1", "rae"))
		}
	}

	phone := cli // the same method, bound to the phone's key
	phone.DeviceKey = []byte("key")
	for _, tc := range []struct {
		id         auth.Identity
		sent, want string
	}{{phone, " Invoices ", "Invoices"}, {admin(), strings.Repeat("é", 100), strings.Repeat("é", 100)}, {admin(), "Facturas", "Facturas"}} {
		if code := name(tc.id, "rae", map[string]any{"name": tc.sent}); code != http.StatusOK || kept("t1", "rae") != tc.want {
			t.Fatalf("its person: %d, read as %q", code, kept("t1", "rae"))
		}
	}
	if _, p := previewed(t, r, agentKey(auth.SetupAgentID, ""), map[string]any{"agent_id": "rae", "label": "Refunds", "cards": []any{cardMax("rae-refund", "rae", 30000)}}); p["card_title"] != "Facturas' Card" {
		t.Errorf("the next change is headed %v", p["card_title"])
	}
}
