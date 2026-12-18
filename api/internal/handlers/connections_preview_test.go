package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// Invariant: a batch asked alone (the account's Cards already in force) is
// worded by KIFF over the contract the batch would apply: each tool it
// connects by its title, with the Cards in force it comes under. A tool no
// Card in force names comes under none, so each of its calls asks. Nothing
// is stored, and the contract digest is the one a draft worded over the same
// contract would carry.
// Category: words
// Attack: a phone framing a batch with the app's own reading of it, or a tool shown under a Card that doesn't hold it
// Refused: a tool the contract doesn't hold, no tools, a missing contract, a caller who can't change the gateway's domain
func TestABatchAskedAloneIsWordedByKIFFWithTheCardsItsToolsComeUnder(t *testing.T) {
	r := newDraftRig(t, WithMandatesToolTitles(fakeTitles{"refund": "Refund a payment"}))
	r.startRae()
	preview := func(body map[string]any) (int, map[string]any) {
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/connections/preview", body)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	before, _ := r.store.List(context.Background(), "t1")

	body := map[string]any{"contract": replyYAML, "titles": map[string]string{"post_reply": "Post a reply"}, "tools": []string{"post_reply", "refund"}}
	code, out := preview(body)
	if code != http.StatusOK {
		t.Fatalf("a batch alone: %d %v", code, out)
	}
	var got struct {
		Tools []struct {
			Name  string `json:"name"`
			Title string `json:"title"`
			Cards []struct {
				ID    string `json:"id"`
				Title string `json:"title"`
			} `json:"cards"`
		} `json:"tools"`
		ContractDigest string `json:"contract_digest"`
	}
	raw, _ := json.Marshal(out)
	if err := json.Unmarshal(raw, &got); err != nil || len(got.Tools) != 2 {
		t.Fatalf("the tools: %v %s", err, raw)
	}
	reply, refund := got.Tools[0], got.Tools[1]
	if reply.Name != "post_reply" || reply.Title != "Post a reply" || len(reply.Cards) != 0 {
		t.Errorf("a tool no Card names comes under none: %+v", reply)
	}
	if refund.Name != "refund" || refund.Title != "Refund a payment" || len(refund.Cards) != 1 || refund.Cards[0].ID != "rae-refund" || refund.Cards[0].Title == "" {
		t.Errorf("a tool comes under the Card in force that holds it: %+v", refund)
	}

	// The digest is the one a draft worded over the same contract carries.
	_, drafted := func() (int, map[string]any) {
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview",
			map[string]any{"agent_id": "setup", "label": "Coach", "cards": []any{replyCard()}, "contract": replyYAML, "titles": map[string]string{"post_reply": "Post a reply"}})
		var o map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &o)
		return rr.Code, o
	}()
	if got.ContractDigest == "" || got.ContractDigest != drafted["contract_digest"] {
		t.Errorf("the contract digest %q, a draft's over the same contract %v", got.ContractDigest, drafted["contract_digest"])
	}

	// A Card that isn't in force holds nothing.
	if err := r.store.Revoke(context.Background(), "t1", "rae-refund", r.now); err != nil {
		t.Fatal(err)
	}
	if _, out := preview(body); mustJSON(t, out["tools"]) != `[{"cards":[],"name":"post_reply","title":"Post a reply"},{"cards":[],"name":"refund","title":"Refund a payment"}]` {
		t.Errorf("a revoked Card still holds its tool: %s", mustJSON(t, out["tools"]))
	}

	// Refused, and nothing worded.
	for name, b := range map[string]map[string]any{
		"a tool the contract doesn't hold": {"contract": replyYAML, "tools": []string{"post_reply", "no_such_tool"}},
		"no tools":                         {"contract": replyYAML, "tools": []string{}},
		"a tool twice":                     {"contract": replyYAML, "tools": []string{"refund", "refund"}},
		"no contract":                      {"tools": []string{"refund"}},
		"another field":                    {"contract": replyYAML, "tools": []string{"refund"}, "draft": map[string]any{}},
	} {
		if code, out := preview(b); code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	viewer := auth.Identity{Subject: "vic", Tenant: "t1", Method: auth.MethodSession, MemberRole: membership.RoleViewer, Roles: membership.IdentityRoles(membership.RoleViewer)}
	if rr := do(t, r.mux, viewer, http.MethodPost, "/v1/me/connections/preview", body); rr.Code != http.StatusForbidden {
		t.Errorf("a member who can't change the gateway's domain: %d %s", rr.Code, rr.Body.String())
	}
	after, _ := r.store.List(context.Background(), "t1")
	if len(after) != len(before) {
		t.Errorf("a preview changed the Cards: %d then %d", len(before), len(after))
	}
}
