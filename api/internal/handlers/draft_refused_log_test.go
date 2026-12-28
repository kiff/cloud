package handlers

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

// Invariant: a draft that KIFF turns down leaves in its log the rule that did, and nothing of the draft
// Category: privacy
// Attack: a refusal's sentence names a tool, a label, a figure or an address of somebody's, and the log keeps it
// Refused: each is a "…" or a "#" there, and with a body that can't be read whole no sentence is kept at all
func TestARefusedDraftLeavesItsRuleInTheLogAndNothingOfItsOwn(t *testing.T) {
	const job = "Refund every guest of the Hotel Example who wrote to Anna Schmidt about the noise of last weekend."
	sent := `{"agent_id":"rae","label":"Anna's refunds","job":"` + job + `","cards":[{"id":"card_7","grants":[{"action":"refund_guest","per_action_max":[{"parameter":"amount","max":4210}]}],
		"kinds":{"notify_schmidt":"write"}}],"deliver_to":{"line1":"12 rue Haute"}}`
	for sentence, want := range map[string]string{
		"card 0: limit the amount of refund_guest(amount) with per_action_max or an aggregate on sum(<amount>)": "… #: limit the … of …_…(…) with per_action_max or an aggregate on sum(<…>)",
		"the Card card_7 isn't this agent's alone and in force":                                                 "the … …_# isn't this agent's alone and in force",
		`the body must be {agent_id, label, cards}: json: unknown field "anna"`:                                 "the body must be {agent_id, label, cards}: json: unknown field …",
		"notify_schmidt is held to more than 4210 at 12 rue Haute":                                              "…_… is held to more than # at … … …",
		"job: " + job + " says too much":                                                                        "job: … says too much",
		"a draft with no_tools has no Cards":                                                                    "a draft with no_tools has no Cards",
		`no rule is for "Write to every guest called \"Anna Lindqvist from Berlin\" about the noise"`:           "no rule is for …",
		"the title Zürich isn't one KIFF reads":                                                                 "the title … isn't one KIFF reads",
	} {
		if got := ruleSaid(sentence, []byte(sent)); got != want {
			t.Errorf("%s:\n got %s\nwant %s", sentence, got, want)
		}
	}
	for name, body := range map[string][]byte{"no JSON": []byte(`{"label":"Anna`), "a restore, which holds no Card": []byte(`{"draft_id":"drf_1","revision":2}`), "longer than what's kept": []byte(`{"label":"` + strings.Repeat("a", maxDraftKept) + `"}`)} {
		if got := ruleSaid("the label Anna is taken", body); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}

	var log bytes.Buffer
	r := newDraftRig(t)
	r.h.logger = slog.New(slog.NewTextHandler(&log, nil))
	refused := card("rae-look", "somebody_else")
	rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{refused}})
	line := ""
	for l := range strings.Lines(log.String()) {
		if strings.Contains(l, "agent draft: refused") {
			line = l
		}
	}
	if rr.Code != http.StatusBadRequest || !strings.Contains(line, "reason=unnamed") || !strings.Contains(line, `rule="card #: a draft's Cards are held by its agent alone"`) || strings.Contains(line, "somebody") {
		t.Errorf("%d %s\nin the log: %q", rr.Code, rr.Body.String(), line)
	}
}
