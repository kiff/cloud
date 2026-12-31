package handlers

import (
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a row added whose text may run as a formula is read as that, before a yes and beside its title, and stands where a delete would
// Category: honesty
// Attack: a taf that adds rows is signed as one that deletes; or, called something else, its step goes ahead where a delete asks or is shut
// Refused: the two tools are of one class, get one group on each Card, and only their words differ
func TestARowWithFormulasIsReadAsOneAndGroupedAsItsClass(t *testing.T) {
	t.Parallel()
	const row, clearRows = "add_quote_row", "clear_rows"
	gone := tooloutcome.ToolClass{Class: "delete", Known: true, HandsOutRead: true, AppName: "Google Sheets"}
	runs := gone
	runs.RunsText = true
	tools := jobTools{classedTools{row: runs, clearRows: gone}, fakeTitles{row: "Add a row to your Quotes sheet", clearRows: "Clear old rows"}}
	yaml := ""
	for _, name := range []string{row, clearRows} {
		yaml += "  - name: " + name + "\n    allowed_states: [requested]\n    required_permissions: [tools.refund]\n    risk: medium\n    approval: never\n    executor: cloud.proxy\n"
	}
	r := &connectRig{draftRig: newDraftRigOn(t, stubDomainSource{yaml: strings.Replace(refundCentsYAML, "\npermissions:", "\n"+yaml+"permissions:", 1)}, WithMandatesToolTitles(tools)), t: t}
	for name, c := range map[string]struct {
		opens []map[string]any
		limit int
		group string
	}{
		"asked each time": {[]map[string]any{{"class": "delete"}}, 0, "asks_first"},
		"not opened":      {nil, 10, "cant"},
		"within a count":  {[]map[string]any{{"class": "delete"}}, 10, "goes_ahead"},
	} {
		id := "rae-" + strings.ReplaceAll(name, " ", "-")
		grants := []map[string]any{}
		for _, tool := range []string{row, clearRows} {
			g := map[string]any{"action": tool}
			if c.opens != nil {
				g["opens"] = c.opens
			}
			grants = append(grants, g)
		}
		code, d := r.submit(agentKey(auth.SetupAgentID, ""), map[string]any{"agent_id": id, "label": "Rae", "cards": []any{map[string]any{"id": id, "subject": id, "domain": "gateway", "on_exceed": "owner", "grants": grants,
			"aggregates": []map[string]any{{"quantity": "count", "limit": c.limit, "window": "calendar_day"}}}},
			"connections": []agentdrafts.Connect{{Grant: "grt_sheet", Digest: strings.Repeat("b", 64), App: "Google Sheets", Account: "ana@example.com", Tools: []string{row, clearRows}}}})
		if code != http.StatusCreated {
			t.Fatalf("%s: %d %v", name, code, d)
		}
		for lang, want := range map[string]string{
			"en": "Add a row to your Quotes sheet (Add text that may run as a formula), Clear old rows (Delete something)",
			"fr": "Add a row to your Quotes sheet (Ajouter du texte qui peut s'exécuter comme une formule), Clear old rows (Supprimer quelque chose)",
		} {
			view := doIn(t, r.mux, admin(), lang, http.MethodGet, "/v1/me/agent-drafts/"+d["id"].(string), nil)
			if got := strings.Join(connectionWords(view), "\n"); !strings.Contains(got, c.group+": "+want) {
				t.Errorf("%s, %s: %q, want %s: %q", name, lang, got, c.group, want)
			}
			acts := map[string]string{}
			for _, l := range jsonObjects(view["category_lines"]) {
				if act, _ := l["act"].(string); act != "" {
					acts[act], _ = l["group"].(string)
				}
			}
			if len(acts) != 2 || acts["formula"] != c.group || acts["delete"] != c.group {
				t.Errorf("%s, %s: the lines %v, want both in %s", name, lang, acts, c.group)
			}
		}
	}
}
