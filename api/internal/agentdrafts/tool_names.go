package agentdrafts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// ToolName is the name one of a draft's tools was read by on its lines: what its person signed, whatever its connection is
// called later. It says which of two accounts a tool is for, to the agent and on a call that waits, and decides nothing.
type ToolName struct {
	Action string `json:"action"`
	Name   string `json:"name"`
}

// VersionNaming is version for a draft whose tools were read by names, so its person signs those too.
func VersionNaming(version string, names []ToolName) string {
	if len(names) == 0 {
		return version
	}
	b, _ := json.Marshal(names)
	sum := sha256.Sum256([]byte(version + "\x00tool_names.v1\x00" + string(b)))
	return hex.EncodeToString(sum[:])
}

// NamesByAgent is each agent's tools by the names their person signed, an action in lower case; the newest draft's counts.
type NamesByAgent map[string]map[string]string

// Of is the name agent's person signed action by, or "".
func (n NamesByAgent) Of(agent, action string) string { return n[agent][strings.ToLower(action)] }

func (n NamesByAgent) add(agent string, names []ToolName) {
	if n[agent] == nil {
		n[agent] = map[string]string{}
	}
	for _, t := range names {
		n[agent][strings.ToLower(t.Action)] = t.Name
	}
}

// toolNamesColumn is names as their column keeps them: NULL for none.
func toolNamesColumn(names []ToolName) []byte {
	if len(names) == 0 {
		return nil
	}
	b, _ := json.Marshal(names)
	return b
}
