package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: what a change opens is said by the tool's own title, with the tool and where its calls stand on the Card as fields
// Category: truth of what's signed
// Attack: a change adds a tool, and its line names it by an id nobody can read, so its person can't tell which tool it is, nor
// whether it goes ahead
// Refused: the line has the title the Card's own lines have, in the reader's language, and says which of them it's about
func TestWhatAChangeOpensIsSaidByTheToolsTitle(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(titledTools{classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}, map[string]string{"refund_charge": "Refund a payment", "read_charge": "Look up a payment", "post_message": "Post in a channel"}}))
	refund := func(each int) any {
		return map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{
			map[string]any{"of": "sum(amount)", "most": each, "currency": "EUR", "window": "each", "past": "asks"},
			map[string]any{"of": "sum(amount)", "most": 20000, "currency": "EUR", "window": "calendar_day", "past": "refused"}}}
	}
	runs := func(tool string) any { return map[string]any{"tool": tool, "each_call": "runs"} }
	body := func(rules ...any) map[string]any {
		actions := []any{}
		for _, x := range rules {
			actions = append(actions, map[string]any{"tool": x.(map[string]any)["tool"], "action": x.(map[string]any)["tool"]})
		}
		return map[string]any{"agent_id": "rae", "label": "Rae", "rules": rules, "actions": actions}
	}
	first := body(refund(5000), runs("read_charge"))
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", first)
	var shown map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &shown)
	first["openings_digest"], first["suggested"] = shown["openings_digest"], []any{}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", first); rr.Code != http.StatusCreated {
		t.Fatalf("its first Cards: %d %s", rr.Code, rr.Body)
	}
	rr = do(t, r.mux, agentKey(auth.SetupAgentID, ""), http.MethodPost, "/v1/me/agent-drafts", body(refund(9000), runs("read_charge"), runs("post_message")))
	var d map[string]any
	if _ = json.Unmarshal(rr.Body.Bytes(), &d); rr.Code/100 != 2 || d["status"] != "draft" {
		t.Fatalf("the change: %d %s", rr.Code, rr.Body)
	}
	for lang, adds := range map[string]string{"en": "Adds the action Post in a channel", "fr": "Ajoute l'action Post in a channel"} {
		v := doIn(t, r.mux, admin(), lang, http.MethodGet, "/v1/me/agent-drafts/"+d["id"].(string), nil)
		var added, raised map[string]any
		for _, w := range jsonObjects(v["widens"]) {
			if strings.Contains(jsonStr(w["words"]), "_") {
				t.Errorf("%s: a line names a tool by its id: %v", lang, w)
			}
			switch w["kind"] {
			case "action":
				added = w
			case "per_action":
				raised = w
			}
		}
		if added["words"] != adds || added["action"] != "post_message" || added["group"] != "goes_ahead" || added["category"] == nil || added["category"] == "money" {
			t.Errorf("%s: the tool that's added: %v of %s", lang, added, mustJSON(t, v["widens"]))
		}
		if !strings.Contains(jsonStr(raised["words"]), "Refund a payment") || raised["action"] != "refund_charge" || raised["group"] != "goes_ahead" || raised["category"] != "money" {
			t.Errorf("%s: the figure that's raised: %v of %s", lang, raised, mustJSON(t, v["widens"]))
		}
	}
}

// A purchase's line says a kind of shop as the Card does, and never by KIFF's id for it.
func TestAShopThatsAddedIsSaidByItsName(t *testing.T) {
	buys := func(shops ...string) mandate.Mandate {
		return mandate.Mandate{ID: "c1", TenantID: "t1", Subject: "rae", Domain: "gateway", Grants: []mandate.Grant{{Action: "browse_pay_k3x9",
			Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseAskEachTime, Currency: "EUR", Categories: shops}}}}
	}
	was, now := buys("book_stores"), buys("book_stores", "stationery_stores_office_and_school_supply_stores")
	var ws []cardWidening
	for _, w := range mandate.Widens(&was, now) {
		ws = append(ws, cardWidening{Card: "c1", Widening: w})
	}
	for _, lang := range []string{"en", "de", "it"} {
		wd := wordsIn(lang)
		got := widenWords(lang, widensByName(append([]cardWidening(nil), ws...), map[string]string{"browse_pay_k3x9": "Pay at a shop"}, wd))
		if len(got) != 1 || !strings.Contains(got[0].Words, wd.ShopKinds["stationery_stores_office_and_school_supply_stores"]) || !strings.Contains(got[0].Words, "Pay at a shop") || got[0].Tool != "browse_pay_k3x9" {
			t.Errorf("%s: %+v", lang, got)
		}
	}
	if words.Of(words.EN).ShopKinds["stationery_stores_office_and_school_supply_stores"] == "" {
		t.Fatal("the kind of shop has no name")
	}
}
