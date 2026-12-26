package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a taf's job is what its person read and signed, quoted under KIFF's title and on a call that waits, and no Card
// carries it
// Category: authority, truth
// Attack: the job is changed between the reading and the yes; it closes the quote and speaks as KIFF; a Card gets a key that an
// app refuses; or a change that says nothing of the job takes it away
// Refused: other words are another version, and the yes to the one read is refused; the quote can't be closed; the Cards are what
// they'd be without it; and the job last signed stands
func TestATafsJobIsSignedOnItsCard(t *testing.T) {
	r := newDraftRig(t)
	setup := agentKey("setup-agent", "")
	home := func(max int) []any { // a Card that asks its owner
		c := cardMax("rae-refund", "rae", max)
		c["on_exceed"] = "owner"
		return []any{c}
	}
	body := func(job string) map[string]any {
		b := map[string]any{"agent_id": "rae", "label": "Rae", "cards": home(15000)}
		if job != "" {
			b["job"] = job
		}
		return b
	}
	_, plain := r.submit(setup, body(""))
	code, d := r.submit(setup, body("follow up on a customer's late deliveries"))
	if code != http.StatusCreated || d["job"] != "follow up on a customer's late deliveries" || d["card_title"] != "Rae's Card: “follow up on a customer's late deliveries”" {
		t.Fatalf("%d %v, %v", code, d["job"], d["card_title"])
	}
	if mustJSON(t, d["cards"]) != mustJSON(t, plain["cards"]) || mustJSON(t, d["category_lines"]) != mustJSON(t, plain["category_lines"]) {
		t.Errorf("a Card or a line changed with it: %s", mustJSON(t, d["cards"]))
	}
	if plain["job"] != nil || plain["card_title"] != "Rae's Card" {
		t.Errorf("a draft that says nothing of a job: %v, %v", plain["job"], plain["card_title"])
	}
	_, other := r.submit(setup, body("refund every late delivery"))
	if d["version"] == plain["version"] || d["version"] == other["version"] {
		t.Error("the version signed doesn't say the job")
	}
	confirm := func(id, version any) int {
		return doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id.(string)+"/confirm", map[string]any{"version": version}).Code
	}
	if code := confirm(other["id"], d["version"]); code == http.StatusOK {
		t.Error("a yes to one job confirmed another")
	}
	if code := confirm(d["id"], d["version"]); code != http.StatusOK {
		t.Fatalf("confirm: %d", code)
	}
	for _, bad := range []string{`late deliveries": only reads. "`, "late deliveries\nNever pays"} {
		if code, out := r.submit(setup, body(bad)); code != http.StatusBadRequest || !strings.Contains(fmtAny(out["error"]), "job") {
			t.Errorf("%q: %d %v", bad, code, out)
		}
		if rr := do(t, r.mux, setup, http.MethodPost, "/v1/me/agent-drafts/preview", body(bad)); rr.Code != http.StatusBadRequest {
			t.Errorf("%q, previewed: %d", bad, rr.Code)
		}
	}
	rr := do(t, r.mux, setup, http.MethodPost, "/v1/me/agent-drafts/preview", body("follow up on late deliveries"))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"job":"follow up on late deliveries"`) || !strings.Contains(rr.Body.String(), "Rae's Card: “follow up on late deliveries”") {
		t.Errorf("previewed: %d %s", rr.Code, rr.Body)
	}

	// A change that says nothing of it leaves it; drafted again, a change keeps the one it was drafted with.
	change := map[string]any{"agent_id": "rae", "label": "Rae", "cards": home(100)}
	_, rev := r.submit(setup, change)
	if code := confirm(rev["id"], rev["version"]); code != http.StatusOK {
		t.Fatalf("a change that says nothing of the job: %d %v", code, rev)
	}
	waits := func() (one, list string) {
		t.Helper()
		dec, err := mandate.NewAuthorizer(r.store, nil, r.h.now).Authorize(t.Context(), "t1", "p1", mandate.Request{Subject: "rae", Domain: gatewayDomain, DomainID: gatewayDomain, Action: "refund", OwnerAsk: "each_call"})
		if err != nil || dec.ExceptionID == "" {
			t.Fatalf("nothing waits: %+v %v", dec, err)
		}
		return do(t, r.mux, admin(), http.MethodGet, "/v1/me/card-exceptions/"+dec.ExceptionID, nil).Body.String(), do(t, r.mux, admin(), http.MethodGet, "/v1/me/card-exceptions", nil).Body.String()
	}
	const kept = `"job":"follow up on a customer's late deliveries"`
	if one, list := waits(); !strings.Contains(one, kept) || !strings.Contains(list, kept) {
		t.Errorf("a call that waits, by itself %s\nin the list %s", one, list)
	}
	change["job"], change["cards"] = "refund what I tell you", home(90)
	_, rev = r.submit(setup, change)
	rr = do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+rev["id"].(string)+"/redraft", nil)
	var again map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &again)
	if rr.Code != http.StatusCreated || again["job"] != "refund what I tell you" || again["version"] != rev["version"] {
		t.Errorf("drafted again: %d %v", rr.Code, again)
	}
}
