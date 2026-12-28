package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// pickRig is a draft for Rae's refund tool, whose class is a guessed delete
// (its floor one step down, irreversible), submitted by Setup: its id and
// version.
func pickRig(t *testing.T) (*draftRig, string, string) {
	t.Helper()
	tools := classedTools{"refund": tooloutcome.ToolClass{Class: "delete", Floor: "irreversible"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}})
	if code != 201 {
		t.Fatalf("submit: %d %v", code, d)
	}
	return r, d["id"].(string), d["version"].(string)
}

// pickedView is the draft's view with the picks given (kind=<action>:<kind>).
func pickedView(t *testing.T, r *draftRig, id string, picks ...string) (int, map[string]any) {
	t.Helper()
	path := "/v1/me/agent-drafts/" + id
	for i, p := range picks {
		sep := "&"
		if i == 0 {
			sep = "?"
		}
		path += sep + "kind=" + p
	}
	rr := do(t, r.mux, admin(), http.MethodGet, path, nil)
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return rr.Code, out
}

// The person's pick in the one approval is the kind of the Card it issues:
// the preview with the pick says its "You said…" line and its kinds_said,
// and a confirm with both, signed with the approval key, issues the Card
// with that kind, from the person.
func TestAPersonsPickIsIssuedAsTheirKind(t *testing.T) {
	r, id, version := pickRig(t)
	code, v := pickedView(t, r, id, "refund:irreversible")
	if code != http.StatusOK {
		t.Fatalf("the preview with the pick: %d %v", code, v)
	}
	shown := v["cards"].([]any)[0].(map[string]any)
	said, _ := shown["kinds_said"].(string)
	g := jsonObjects(shown["grants"])[0]
	if !strings.HasPrefix(said, "sha256:") || g["kind"] != "irreversible" || g["kind_from"] != "person" {
		t.Fatalf("the preview: kinds_said %q, grant %v", said, g)
	}
	if want := kindsSaid("rae-refund", []kindOf{{"refund", "irreversible", "delete", ""}}); said != want {
		t.Errorf("the preview's kinds_said %q, want the issue route's %q", said, want)
	}
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm",
		map[string]any{"version": version, "kinds": map[string]string{"refund": "irreversible"}, "kinds_said": map[string]string{"rae-refund": said}})
	if rr.Code != http.StatusOK {
		t.Fatalf("confirm with the pick: %d %s", rr.Code, rr.Body.String())
	}
	m := r.cardTerms("rae-refund")
	if m.Grants[0].Kind != "irreversible" || m.Grants[0].KindFrom != "person" {
		t.Errorf("the issued grant: kind %q from %q", m.Grants[0].Kind, m.Grants[0].KindFrom)
	}
	var answer map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &answer)
	if g := jsonObjects(answer["cards"].([]any)[0].(map[string]any)["grants"])[0]; g["kind"] != "irreversible" || g["kind_from"] != "person" {
		t.Errorf("the confirm's answer shows the grant as %v", g)
	}
}

// A confirm with no kinds issues the draft's Cards as drafted, as before.
func TestAConfirmWithNoKindsIsAsBefore(t *testing.T) {
	r, id, version := pickRig(t)
	if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]string{"version": version}); rr.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", rr.Code, rr.Body.String())
	}
	if g := r.cardTerms("rae-refund").Grants[0]; g.Kind != "" || g.KindFrom != "" {
		t.Errorf("a confirm with no kinds signed kind %q from %q", g.Kind, g.KindFrom)
	}
}

// Each way a pick could say more than the person read, or lower more than
// KIFF allows, is refused and issues nothing.
// Category: authority
// Attack: a confirm lowers a kind below the floor, signs a read where none is allowed, names a tool the draft doesn't grant, carries lines the person didn't read, or is tapped through without the fingerprint
// Refused: 400 below the floor, a read without a read floor and a tool not granted; 409 read again for a stale or missing kinds_said; 403 critical_key_required for a lowering without the approval key; a trial takes no kinds
func TestAPickIsHeldToWhatThePersonMaySign(t *testing.T) {
	said := kindsSaid("rae-refund", []kindOf{{"refund", "irreversible", "delete", ""}})
	for _, c := range []struct {
		name     string
		body     map[string]any
		approved bool
		code     int
		says     string
	}{
		{"below the floor", map[string]any{"kinds": map[string]string{"refund": "write"}}, true, http.StatusBadRequest, "below the lowest a Card may sign"},
		{"a read with no read floor", map[string]any{"kinds": map[string]string{"refund": "read"}}, true, http.StatusBadRequest, "below the lowest a Card may sign"},
		{"money", map[string]any{"kinds": map[string]string{"refund": "money"}}, true, http.StatusBadRequest, "a person picks read, write, irreversible or delete"},
		{"a tool the draft doesn't grant", map[string]any{"kinds": map[string]string{"payout": "delete"}}, true, http.StatusBadRequest, "grants no tool named payout"},
		{"the same tool twice", map[string]any{"kinds": map[string]string{"refund": "delete", "REFUND": "irreversible"}}, true, http.StatusBadRequest, "once"},
		{"no kinds_said", map[string]any{"kinds": map[string]string{"refund": "irreversible"}}, true, http.StatusConflict, errReadAgain},
		{"a stale kinds_said", map[string]any{"kinds": map[string]string{"refund": "irreversible"}, "kinds_said": map[string]string{"rae-refund": "sha256:00"}}, true, http.StatusConflict, errReadAgain},
		{"kinds_said with no kinds", map[string]any{"kinds_said": map[string]string{"rae-refund": said}}, true, http.StatusBadRequest, "kinds_said goes with"},
		{"a lowering without the approval key", map[string]any{"kinds": map[string]string{"refund": "irreversible"}, "kinds_said": map[string]string{"rae-refund": said}}, false, http.StatusForbidden, "critical_key_required"},
		{"a trial", map[string]any{"as": "trial", "kinds": map[string]string{"refund": "delete"}}, true, http.StatusBadRequest, "only in a plain confirm"},
	} {
		r, id, version := pickRig(t)
		c.body["version"] = version
		send := do
		if c.approved {
			send = doApproved
		}
		rr := send(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", c.body)
		if rr.Code != c.code || !strings.Contains(rr.Body.String(), c.says) {
			t.Errorf("%s: %d %s, want %d %q", c.name, rr.Code, rr.Body.String(), c.code, c.says)
		}
		if r.cardActive("rae-refund") {
			t.Errorf("%s: a Card was issued", c.name)
		}
	}
}

// A pick at the tool's class lowers nothing, so it needs no lines and no
// approval key: a tap confirms it, as it confirms the draft.
func TestAPickAtTheClassNeedsNoFingerprint(t *testing.T) {
	r, id, version := pickRig(t)
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm",
		map[string]any{"version": version, "kinds": map[string]string{"REFUND": "delete"}})
	if rr.Code != http.StatusOK {
		t.Fatalf("a pick at the class: %d %s", rr.Code, rr.Body.String())
	}
	if g := r.cardTerms("rae-refund").Grants[0]; g.Kind != "delete" || g.KindFrom != "person" {
		t.Errorf("the issued grant: kind %q from %q", g.Kind, g.KindFrom)
	}
}

// The preview refuses a pick it can't show: a tool the draft doesn't grant,
// or a kind no person signs.
func TestThePreviewRefusesAPickItCantShow(t *testing.T) {
	r, id, _ := pickRig(t)
	for _, p := range [][]string{{"payout:delete"}, {"refund:money"}, {"refund"}, {"refund:delete", "refund:write"}} {
		if code, out := pickedView(t, r, id, p...); code != http.StatusBadRequest {
			t.Errorf("the preview with %v: %d %v", p, code, out)
		}
	}
	if code, out := pickedView(t, r, id); code != http.StatusOK || jsonObjects(out["cards"].([]any)[0].(map[string]any)["grants"])[0]["kind"] != nil {
		t.Errorf("the preview with no picks: %d %v", code, out)
	}
}

// A drafted grant says when its tool is one no rule knows (kind_unknown),
// so the apps draw its kind "not known", apart from a tool whose write no
// review proves, which reads "guessed". Display only: nothing else moves.
func TestADraftedGrantSaysWhenItsToolIsUnknown(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"ACME_LOOKUP": {Class: "irreversible", Floor: "read", Unknown: true, App: "acme"},
		"ACME_SYNC":   {Class: "irreversible", Floor: "irreversible", Unproved: true, App: "acme"},
	}
	shown := map[string]any{"domain": "gateway", "grants": []any{map[string]any{"action": "ACME_LOOKUP"}, map[string]any{"action": "ACME_SYNC"}}}
	withKindFloors(shown, classes)
	g := jsonObjects(shown["grants"])
	if g[0]["kind_unknown"] != true || g[1]["kind_unknown"] != nil {
		t.Errorf("kind_unknown: %v and %v, want true and none", g[0]["kind_unknown"], g[1]["kind_unknown"])
	}
	if g[0]["tool_class"] != "irreversible" || g[1]["tool_class"] != "irreversible" {
		t.Errorf("the classes moved: %v %v", g[0]["tool_class"], g[1]["tool_class"])
	}
}

// Invariant: who sees a tool is said of one that its owner says only changes something, once
// Category: correctness
// Attack: the word beside a look, a delete or no kind at all, or given twice for one tool under two spellings, is taken as if it said something
// Refused: with the reason that says how it's given; beside the kind write, once, it's taken
func TestWhoSeesAToolIsSaidBesideAChange(t *testing.T) {
	for name, c := range map[string]struct {
		kinds map[string]string
		alone []string
		taken bool
	}{
		"beside a change":              {map[string]string{"log": "write"}, []string{"log"}, true},
		"its name in other letters":    {map[string]string{"log": "write"}, []string{" LOG "}, true},
		"beside a look":                {map[string]string{"log": "read"}, []string{"log"}, false},
		"beside what can't be undone":  {map[string]string{"log": "irreversible"}, []string{"log"}, false},
		"beside a delete":              {map[string]string{"log": "delete"}, []string{"log"}, false},
		"beside another tool's change": {map[string]string{"log": "write"}, []string{"post"}, false},
		"with no kind":                 {nil, []string{"log"}, false},
		"twice":                        {map[string]string{"log": "write"}, []string{"log", "Log"}, false},
	} {
		out, why := pickedKinds(c.kinds, nil, c.alone)
		if c.taken && (why != "" || !out.alone["log"]) || !c.taken && why != errAloneAlone {
			t.Errorf("%s: %+v, %q", name, out, why)
		}
	}
}

// Invariant: a grant is the same only with its owner's same word on the same tool
// Category: correctness
// Attack: a tool that's gone from the account is written again without what its owner said of it, or with a word on another tool, and passes as the one they signed
// Refused: the word is carried, and one that differs isn't the same grant
func TestTheOwnersWordIsPartOfWhatStays(t *testing.T) {
	g := mandate.Grant{Action: "log", Kind: mandate.ClassWrite, KindFrom: "person", SaidOf: "sha256:a"}
	card := contract.Card{Grants: []contract.CardGrant{{Action: "log"}}}
	if left := carryGone(&card, cardrules.From{Gone: func(string) bool { return true }}, mandate.Mandate{Grants: []mandate.Grant{g}}); left != "" || card.Grants[0].SaidOf != g.SaidOf {
		t.Errorf("carried as %+v, %q", card.Grants[0], left)
	}
	other, none := g, g
	other.SaidOf, none.SaidOf = "sha256:b", ""
	if !sameGrant(g, g) || sameGrant(g, other) || sameGrant(g, none) {
		t.Error("a grant with another word, or none, is the same one")
	}
}
