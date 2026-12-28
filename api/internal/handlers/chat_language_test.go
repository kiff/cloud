package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a Card is read in one language, its person's own chat's, and by anybody else in theirs
// Category: words
// Attack: somebody writes to their assistant in French on a phone set to English, and approves half a Card in each; or a second person
// on the account is asked for a yes in a language they don't read; or a key says what language somebody reads
// Refused: that person reads the chat's language on the approval, in the list and on the Card in force, whatever their phone says; anybody else, and
// every key, reads the app's; a language KIFF has no lines in is as none; and what's signed is the same with it or without
func TestACardIsReadInItsPersonsChatLanguage(t *testing.T) {
	t.Parallel()
	bob := admin()
	bob.Subject = "bob"
	const ahead, fr = "10 calls a day", "10 appels par jour"
	versions := map[string]string{}
	for _, c := range []struct {
		name, chat string
		by         auth.Identity
		want       string
	}{{"in French", "fr", admin(), fr}, {"by its region", "fr-CA", admin(), fr}, {"none said", "", admin(), ahead}, {"one KIFF has no lines in", "tlh", admin(), ahead}, {"somebody else's chat", "fr", bob, ahead}} {
		tools := classedTools{"post_message": tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true}}
		r := newDraftRigOn(t, namedGateway{stubDomainSource{yaml: rulesYAML}}, WithMandatesToolTitles(tools))
		coach := agentKey(auth.SetupAgentID, "")
		coach.Roles = append(coach.Roles, auth.RoleSetupReader)
		rr := do(t, r.mux, coach, http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae",
			"actions": []any{map[string]any{"tool": "post_message", "action": "post_message"}},
			"rules":   []any{map[string]any{"tool": "post_message", "each_call": "runs", "limits": []any{map[string]any{"of": "count", "most": 10, "window": "calendar_day", "past": "asks"}}}}})
		var d map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", c.name, rr.Code, rr.Body)
		}
		path := "/v1/me/agent-drafts/" + fmtAny(d["id"])
		body := map[string]any{"version": d["version"], "suggested": []any{}}
		if c.chat != "" {
			body["chat_lang"] = c.chat
		}
		d = doIn(t, r.mux, c.by, "en", http.MethodPost, path+"/complete", body)
		versions[c.name] = strings.ReplaceAll(fmtAny(d["version"]), fmtAny(d["id"]), "")
		says := func(where string, v map[string]any, want string) {
			t.Helper()
			var said []string
			for _, l := range jsonObjects(v["category_lines"]) {
				said = append(said, jsonStr(l["words"]))
			}
			if other := map[string]string{ahead: fr, fr: ahead}[want]; !slices.ContainsFunc(said, func(l string) bool { return strings.Contains(l, want) }) || strings.Contains(strings.Join(said, " "), other) {
				t.Errorf("%s, %s: %q, want %q", c.name, where, said, want)
			}
		}
		says("its approval", doIn(t, r.mux, admin(), "en", http.MethodGet, path, nil), c.want)
		says("the list", jsonObjects(doIn(t, r.mux, admin(), "en", http.MethodGet, "/v1/me/agent-drafts", nil)["drafts"])[0], c.want)
		theirs := map[bool]string{true: fr, false: ahead}[c.by.Subject == "bob"]
		says("somebody else", doIn(t, r.mux, bob, "en", http.MethodGet, path, nil), theirs)
		key := doIn(t, r.mux, agentKey("rae", ""), "en", http.MethodGet, path, nil)
		says("its agent's key", key, ahead)
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusOK {
			t.Fatalf("%s, the yes: %d %s", c.name, rr.Code, rr.Body)
		}
		says("its Card in force", doIn(t, r.mux, admin(), "en", http.MethodGet, "/v1/me/agents/rae/card-lines", nil), c.want)
		says("its Card in force, somebody else", doIn(t, r.mux, bob, "en", http.MethodGet, "/v1/me/agents/rae/card-lines", nil), theirs)
	}
	for name, v := range versions {
		if v != versions["none said"] {
			t.Errorf("%s changes what's signed: %s, want %s", name, v, versions["none said"])
		}
	}
	// A key carries the id of whoever made it, and is nobody who reads.
	key := agentKey("rae", "")
	key.Subject = "alice"
	if got := readerSaid(key, "fr"); got.Lang != "" {
		t.Errorf("a key says what somebody reads: %+v", got)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r = r.WithContext(auth.WithIdentity(r.Context(), key))
	r.Header.Set("Accept-Language", "en")
	if got := replyLanguage(inChatsLanguage(r, agentdrafts.Reader{Lang: "fr", User: "alice"})); got != "en" {
		t.Errorf("its maker's key reads in %s", got)
	}
}
