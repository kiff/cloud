package handlers

import (
	"bytes"
	"encoding/json"
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

var updateDraftContract = flag.Bool("update-draft-contract", false, "rewrite testdata/agent-draft-from-hold.json and testdata/agent-draft-change.json")

// TestAgentDraftFromHoldContract pins what GET /v1/me/agent-drafts/{id}
// answers for an "Allow this from now on" draft (kiff/tafs's design of
// it): the apps read it before they sign, and
// refuse a Card key they don't compare, so a key added here must reach
// them as a changed file, never first on a phone. The draft's own ids
// and the held call's are set to fixed words; the clock is the rig's.
//
//	Regenerate intentionally with: go test ./internal/handlers/ \
//	  -run TestAgentDraftFromHoldContract -update-draft-contract
func TestAgentDraftFromHoldContract(t *testing.T) {
	r := newDraftRig(t)
	r.startRae() // €150 a refund, €2,000 a day, €100 used
	d := r.authorize("rae", "p-big", 32000)
	if d.ExceptionID == "" {
		t.Fatalf("not held: %+v", d)
	}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+d.ExceptionID+"/allow-draft", map[string]any{})
	var offer map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &offer); err != nil || rr.Code != http.StatusCreated {
		t.Fatalf("allow-draft: %d %s", rr.Code, rr.Body)
	}
	draftID, _ := offer["draft"].(string)
	rr = do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+draftID, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rr.Code, rr.Body)
	}
	draftContract(t, "agent-draft-from-hold.json",
		"GET /v1/me/agent-drafts/{id} for an \"Allow this from now on\" draft: Rae's €150-a-refund Card, held at €320, revised to €320",
		strings.NewReplacer(draftID, "drf_fixed", d.ExceptionID, "exc_fixed").Replace(rr.Body.String()))
}

// TestAgentDraftChangeContract pins the same answer for a change that waits for its yes: a tool goes, a limit goes though its
// Card stays, and a tool stays as it was. An app draws what goes and what stays from category_lines, on every screen that takes
// the yes, and works out neither from retires.
//
//	Regenerate intentionally with: go test ./internal/handlers/ \
//	  -run TestAgentDraftChangeContract -update-draft-contract
func TestAgentDraftChangeContract(t *testing.T) {
	tool := func(class, app string) tooloutcome.ToolClass {
		return tooloutcome.ToolClass{Class: class, Known: true, HandsOutRead: true, AppName: app}
	}
	refund := tool(mandate.ClassMoney, "Stripe")
	refund.Amount, refund.AmountUnit = "amount", "EUR"
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML + `  - name: list_files
    allowed_states: [requested]
    required_permissions: [tools.call]
    risk: low
    approval: never
    executor: cloud.proxy
`}, WithMandatesToolTitles(classedTools{
		"refund_charge": refund, "read_charge": tool(mandate.ClassRead, "Stripe"), "list_files": tool(mandate.ClassRead, "Drive"),
	}))
	sum := func(most int, window, past string) map[string]any {
		return map[string]any{"of": "sum(amount)", "most": most, "window": window, "past": past, "currency": "EUR"}
	}
	runs := func(tool string, limits ...any) map[string]any {
		m := map[string]any{"tool": tool, "each_call": "runs"}
		if len(limits) > 0 {
			m["limits"] = limits
		}
		return m
	}
	draft := func(rules ...any) map[string]any {
		actions := []any{}
		for _, x := range rules {
			actions = append(actions, map[string]any{"tool": x.(map[string]any)["tool"], "action": x.(map[string]any)["tool"]})
		}
		body := map[string]any{"agent_id": "rae", "label": "Rae", "rules": rules, "actions": actions}
		var shown map[string]any
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body)
		if err := json.Unmarshal(rr.Body.Bytes(), &shown); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("preview: %d %s", rr.Code, rr.Body)
		}
		body["openings_digest"], body["suggested"] = shown["openings_digest"], []any{}
		return body
	}
	each, day := sum(8000, "each", "asks"), sum(20000, "calendar_day", "refused")
	// Its own limit is its own Card, which the change leaves as it stands.
	look := runs("read_charge", map[string]any{"of": "count", "most": 5, "window": "calendar_day", "past": "asks"})
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", draft(look, runs("list_files"), runs("refund_charge", each, day)))
	if rr.Code != http.StatusCreated {
		t.Fatalf("before: %d %s", rr.Code, rr.Body)
	}
	rr = do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", draft(look, runs("refund_charge", day)))
	var made map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &made); err != nil || rr.Code != http.StatusCreated || made["status"] != "draft" {
		t.Fatalf("the change: %d %s", rr.Code, rr.Body)
	}
	id := jsonStr(made["id"])
	rr = do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+id, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rr.Code, rr.Body)
	}
	// Each of the three is in the file, or the file shows an app nothing.
	for _, want := range []string{"No longer: list files", "No longer: refund charge: up to €80 each; more asks you first", "read charge: as before"} {
		if !strings.Contains(rr.Body.String(), want) {
			t.Errorf("no line says %q: %s", want, rr.Body)
		}
	}
	draftContract(t, "agent-draft-change.json",
		"GET /v1/me/agent-drafts/{id} for a change that waits for its yes: Rae's look at Drive goes, so does the €80 a refund that asked first, and the look at Stripe stays",
		strings.ReplaceAll(rr.Body.String(), id, "drf_fixed"))
}

// draftContract holds a draft's answer to the file that the apps' tests read, or writes it with -update-draft-contract.
func draftContract(t *testing.T, file, about, got string) {
	t.Helper()
	var answer any
	if err := json.Unmarshal([]byte(got), &answer); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"about": about, "answer": answer}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", file)
	if *updateDraftContract {
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (write it with -update-draft-contract)", err)
	}
	if !bytes.Equal(want, buf.Bytes()) {
		t.Fatalf("the draft's answer changed: the apps read %s. If the change is meant, write it again with -update-draft-contract and copy it to kiff/tafs's contracts/, where the apps' tests read it.\ngot:\n%s", path, buf.String())
	}
}
