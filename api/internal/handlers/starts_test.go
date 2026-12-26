package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/starts"
	"github.com/kiff/cloud/api/internal/tenant"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: a new taf waits from the draft its person signs, before anything is issued, and only for them to start
// Category: authority
// Attack: the draft is confirmed at the version without the wait; the taf's key, Coach's, an account's or a view-only session
// starts it; a draft for a taf at work, or for Coach, makes it wait; the same taf is made to wait again once started
// Refused: each; its person's own session starts it, and starting it again changes nothing
func TestATafWaitsFromItsDraftUntilItsPersonStartsIt(t *testing.T) {
	store := starts.NewMemoryStore()
	r := newDraftRig(t, WithMandatesStarts(store))
	NewAgentsHandler(agents.NewMemoryStore(), WithAgentsStarts(store)).Register(r.mux)
	setup := agentKey(auth.SetupAgentID, "")
	waiting := func(agent string) map[string]any {
		return map[string]any{"agent_id": agent, "label": "Rae", "cards": []any{card(agent+"-refund", agent)}, "waits_for_start": true}
	}
	waits := func() bool { w, _, _ := store.Waits(t.Context(), "t1", "rae"); return w }
	start := func(id auth.Identity, agent string) int {
		return do(t, r.mux, id, http.MethodPost, "/v1/me/agents/"+agent+"/start", nil).Code
	}

	code, d := r.submit(setup, waiting("rae"))
	if code != http.StatusCreated || d["waits_for_start"] != true {
		t.Fatalf("the draft: %d %v", code, d)
	}
	plain := waiting("rae")
	delete(plain, "waits_for_start")
	_, same := r.submit(setup, plain)
	if same["version"] == d["version"] || same["waits_for_start"] != nil {
		t.Errorf("the wait isn't in what they sign: %v", same["version"])
	}
	path := "/v1/me/agent-drafts/" + d["id"].(string) + "/confirm"
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path, map[string]any{"version": same["version"]}); rr.Code == http.StatusOK || waits() {
		t.Fatalf("confirmed at the version without the wait: %d", rr.Code)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path, map[string]any{"version": d["version"]}); rr.Code != http.StatusOK || !waits() || !r.cardActive("rae-refund") {
		t.Fatalf("confirmed: %d %s, waits %v", rr.Code, rr.Body, waits())
	}

	cli := admin()
	cli.Method = auth.MethodDeveloper
	viewOnly := admin()
	viewOnly.ApprovalMode = auth.ApprovalModeView
	account := auth.Identity{Subject: "k", Tenant: "t1", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{"admin"}}
	for name, id := range map[string]auth.Identity{"the taf's own key": agentKey("rae", ""), "Coach's key": setup, "an account key": account, "a view-only session": viewOnly,
		"a developer session with no device's key, which any program on the computer can use": cli} {
		if code := start(id, "rae"); code != http.StatusForbidden || !waits() {
			t.Errorf("%s starts it: %d, waits %v", name, code, waits())
		}
	}
	if code := start(admin(), "nobody"); code != http.StatusNotFound {
		t.Errorf("one that never waited: %d", code)
	}
	phone := cli // the same method, bound to the phone's key
	phone.DeviceKey = []byte("key")
	for _, id := range []auth.Identity{phone, admin()} {
		if code := start(id, "rae"); code != http.StatusOK || waits() {
			t.Fatalf("its person: %d, waits %v", code, waits())
		}
	}

	// A draft never stops a taf at work: one that holds Cards, Coach, or one that held a key and holds no Card now.
	again := waiting("rae")
	again["cards"] = []any{card("rae-more", "rae")}
	if code, out := r.submit(setup, again); code != http.StatusConflict {
		t.Errorf("a taf at work: %d %v", code, out)
	}
	if code, out := r.submit(setup, map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "cards": []any{}, "no_tools": true, "waits_for_start": true}); code != http.StatusConflict {
		t.Errorf("Coach: %d %v", code, out)
	}
	r.mintFrom("old")
	if status, msg := r.h.waitFor(t.Context(), "t1", "old"); status != http.StatusConflict {
		t.Errorf("one that held a key: %d %s", status, msg)
	}
	if w, _, _ := store.Waits(t.Context(), "t1", "old"); w || waits() {
		t.Error("a taf at work waits")
	}
}

// Invariant: a draft that says its taf waits is never made or confirmed where KIFF can't keep the wait
// Category: authority
// Attack: the wait is dropped because KIFF has nowhere to keep it, and the new taf runs
// Refused: the confirmation is refused and nothing is issued
func TestAWaitKIFFCantKeepMakesNoTaf(t *testing.T) {
	r := newDraftRig(t)
	_, d := r.submit(agentKey(auth.SetupAgentID, ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}, "waits_for_start": true})
	id, _ := d["id"].(string)
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": d["version"]})
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if rr.Code != http.StatusServiceUnavailable || r.cardActive("rae-refund") {
		t.Errorf("%d %v, its Card in force: %v", rr.Code, out, r.cardActive("rae-refund"))
	}
}

// downStarts can't be read.
type downStarts struct{ starts.Store }

func (downStarts) Waits(context.Context, string, string) (bool, bool, error) {
	return false, false, errors.New("down")
}

// Invariant: KIFF never tells the gateway a taf runs when it couldn't read whether it waits
// Category: authority
// Attack: the wait can't be read, so the gateway is told nothing and sends the taf's calls
// Refused: GET /v1/me with the taf's key fails; a wait it reads is said, to the taf's key only
func TestMeSaysATafWaitsOrFails(t *testing.T) {
	store, tid := tenant.NewMemoryStore(), tenant.NewID()
	if err := store.Create(t.Context(), tenant.Tenant{ID: tid, Slug: "waits", Status: tenant.StatusActive}); err != nil {
		t.Fatal(err)
	}
	waiting := starts.NewMemoryStore()
	if err := waiting.Wait(t.Context(), tid, "rae", time.Now()); err != nil {
		t.Fatal(err)
	}
	me := func(s starts.Store, id auth.Identity) (int, bool) {
		id.Tenant = tid
		mux := http.NewServeMux()
		NewMeHandler(store, WithMeStarts(s)).Register(mux)
		rr := do(t, mux, id, http.MethodGet, "/v1/me", nil)
		var out MeResponse
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out.WaitsForStart
	}
	if code, waits := me(waiting, agentKey("rae", "")); code != http.StatusOK || !waits {
		t.Errorf("a taf that waits: %d %v", code, waits)
	}
	if code, waits := me(waiting, agentKey("another", "")); code != http.StatusOK || waits {
		t.Errorf("another agent: %d %v", code, waits)
	}
	if code, _ := me(downStarts{}, agentKey("rae", "")); code != http.StatusInternalServerError {
		t.Errorf("unreadable: %d", code)
	}
}

// Invariant: a taf that waits can't vouch for its own practice read: only the gateway's signature does
// Category: authority
// Attack: the taf's key sends a call that says practice and class read itself, on any domain
// Refused: waits_for_start; the same call as the gateway signed it goes on to its Cards
func TestAWaitingTafCantVouchForItsOwnPracticeRead(t *testing.T) {
	store := starts.NewMemoryStore()
	if err := store.Wait(t.Context(), "t1", "rae", time.Now()); err != nil {
		t.Fatal(err)
	}
	h := &ProposalsHandler{starts: store, tenants: noRuntimes{}, logger: testLogger()}
	prop := kiffproposal.ActionProposal{ID: "p1", ActionName: "read_mail", ActorID: "rae", Parameters: map[string]any{GatewayClassParam: "read"}}
	said := withPractice(t.Context(), "matched")
	if resp, refused := h.startRefusal(said, agentKey("rae", ""), prop); !refused || !slices.Contains(resp.Reasons, reasonWaitsForStart) {
		t.Errorf("its own word: refused %v, %+v", refused, resp)
	}
	if resp, refused := h.startRefusal(withGatewaySigned(said), agentKey("rae", ""), prop); refused {
		t.Errorf("as the gateway signed it: %+v", resp)
	}
}
