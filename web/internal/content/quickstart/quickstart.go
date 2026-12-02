// Package quickstart holds the landing page's connect prompt: the
// paste-into-your-assistant instruction for wiring an agent through the
// KIFF proposal gate.
package quickstart

import (
	"strings"
)

// ConnectPrompt is the paste-into-your-assistant instruction for wiring
// an existing agent through the KIFF proposal gate. It is grounded in
// the real decide route and the outcome contract so a coding assistant
// (Cursor, Claude Code, Codex, …) can implement the integration
// directly, with the API endpoint filled in. apiBase falls back to the
// public cloud when empty.
func ConnectPrompt(apiBase string) string {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = "https://api.kiff.dev"
	}
	return "Wire this agent's consequential action (the one that moves money or " +
		"changes state) through KIFF before it runs. Immediately before the side " +
		"effect executes, POST to " + base + "/v1/proposals/decide with header " +
		"`Authorization: Bearer $KIFF_API_KEY` and a JSON body of {id, entity_type, " +
		"entity_id, action_name, actor_id, parameters}. Then branch on the response " +
		"field `outcome`: run the action only when it is `allowed`; on " +
		"`approval_required` queue it for a human and stop; on `blocked` or `invalid` " +
		"do not run it and surface `message`. Keep the KIFF call in front of the side " +
		"effect, never after, and read the KIFF_API_KEY from the environment. See " +
		"https://kiff.dev/llms-full.txt for the decision contract and outcome semantics."
}
