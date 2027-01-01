package connection

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/kiff/cloud/contract"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// ownWordsKey names, in a tool's record of changes, that KIFF read them itself, where a relay's own change has its key's id.
const ownWordsKey = "kiff:own-words"

// wordsState is a tool's words in its record of changes: digests, since the words are the relay's code's and stand in the row.
type wordsState struct {
	Schema      string `json:"input_schema_sha256"`
	Description string `json:"description_sha256"`
	// Came and Went are the arguments, at any depth, that the new schema has and the old one hadn't, and the other way: on the
	// change's new side only.
	Came []string `json:"came,omitempty"`
	Went []string `json:"went,omitempty"`
}

func wordsStateOf(c Connection) wordsState {
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	return wordsState{Schema: sum(c.InputSchema), Description: sum([]byte(c.Description))}
}

// OwnWords is gateway.OwnWords: the relay's list as KIFF's probe reads it when a connection is made, with the tool's own
// credential, and no connection of the pool held while it answers. Only a tool's description and input schema are ever taken,
// each only where the relay lists the tool as its own (contract.MetaOwnTool), and never one that would make the tool a lesser class than it was. The account's
// contract reads neither, so nothing of it moves.
func (h *Handler) OwnWords(ctx context.Context, tenantID, url string, tools []gateway.Tool) (map[string]gateway.Definition, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	cred, _, err := h.Store.openCredential(ctx, tenantID, tools[0].Name)
	if err != nil {
		return nil, err
	}
	listed, err := h.listTools(ctx, url, cred)
	if err != nil {
		return nil, err
	}
	now := map[string]gateway.Definition{}
	for _, l := range listed {
		if l.Meta[contract.MetaOwnTool] == true && len(l.InputSchema) > 0 && strings.TrimSpace(l.Description) != "" {
			now[l.Name] = gateway.Definition{Description: strings.TrimSpace(l.Description), InputSchema: l.InputSchema}
		}
	}
	out := map[string]gateway.Definition{}
	again := false
	for _, t := range tools {
		d, ok := now[t.UpstreamTool]
		if !ok || t.UpstreamURL != url || t.Description == d.Description && sameSchema(t.InputSchema, d.InputSchema) {
			continue
		}
		was, err := h.Store.Get(ctx, tenantID, t.Name)
		if err != nil {
			return out, err
		}
		is := was
		is.Description, is.InputSchema = d.Description, d.InputSchema
		before, after := recordOf(tenantID, was), recordOf(tenantID, is)
		if lessThan(after.Class, before.Class) || lessThan(after.Floor, before.Floor) {
			if h.Logger != nil {
				h.Logger.WarnContext(ctx, "connections: a relay's own tool wasn't taken as it's listed now: its class would be less",
					slog.String("tenant", tenantID), slog.String("tool", t.Name), slog.String("from", before.Class), slog.String("to", after.Class))
			}
			continue
		}
		kept, err := h.Store.keepWords(ctx, tenantID, was, is)
		if err != nil {
			return out, err
		}
		if !kept {
			continue // changed or removed since: the next list reads it as it is
		}
		out[t.Name] = d
		again = again || !sameRecord(before, after)
		if h.Logger != nil {
			came, went := argumentsMoved(was.InputSchema, is.InputSchema)
			h.Logger.InfoContext(ctx, "connections: a relay's own tool is as it's listed now", slog.String("tenant", tenantID), slog.String("tool", t.Name),
				slog.Any("came", came), slog.Any("went", went))
			if words := gateway.UnreadWords(is.InputSchema); len(words) > 0 {
				h.Logger.WarnContext(ctx, "connections: a relay's own tool has words in its schema that KIFF doesn't know, so its calls aren't checked against it",
					slog.String("tool", t.Name), slog.Any("words", words))
			}
		}
	}
	if again {
		if err := h.recordClasses(ctx, tenantID); err != nil {
			return out, err
		}
	}
	return out, nil
}

// sameRecord says whether two class records say the same.
func sameRecord(a, b gateway.ClassRecord) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// keepWords writes is's description and input schema over was's, with the change's record beside them, where the tool is still
// the one was reads: the same address, and the words it had. false where it isn't.
func (s *Store) keepWords(ctx context.Context, tenantID string, was, is Connection) (bool, error) {
	o, _ := json.Marshal(wordsStateOf(was))
	next := wordsStateOf(is)
	next.Came, next.Went = argumentsMoved(was.InputSchema, is.InputSchema)
	n, _ := json.Marshal(next)
	tag, err := s.Pool.Exec(ctx, `WITH kept AS (
		UPDATE gateway.tools SET description = $3, input_schema = $4, updated_at = now()
		WHERE tenant_id = $1 AND name = $2 AND upstream_url = $5 AND upstream_tool = $6 AND description = $7 AND input_schema = $8 RETURNING name)
		INSERT INTO gateway.tool_patches (tenant_id, name, key_id, old, new) SELECT $1, name, $9, $10::jsonb, $11::jsonb FROM kept`,
		tenantID, was.Name, is.Description, []byte(is.InputSchema), was.URL, was.UpstreamTool, was.Description, []byte(was.InputSchema), ownWordsKey, o, n)
	return err == nil && tag.RowsAffected() == 1, err
}

// argumentsMoved are the arguments, at any depth and in any of a schema's forms, that is has and was hasn't, and the other way.
func argumentsMoved(was, is json.RawMessage) (came, went []string) {
	a, b := argumentsOf(was), argumentsOf(is)
	for _, n := range slices.Sorted(maps.Keys(b)) {
		if !a[n] {
			came = append(came, n)
		}
	}
	for _, n := range slices.Sorted(maps.Keys(a)) {
		if !b[n] {
			went = append(went, n)
		}
	}
	return came, went
}

// argumentsOf names every argument schema lists, by its path: steps[].form.fields.
func argumentsOf(schema json.RawMessage) map[string]bool {
	var root any
	_ = json.Unmarshal(schema, &root)
	names := map[string]bool{}
	var walk func(s any, at string)
	walk = func(s any, at string) {
		m, _ := s.(map[string]any)
		props, _ := m["properties"].(map[string]any)
		for n, p := range props {
			names[at+n] = true
			walk(p, at+n+".")
		}
		if items, ok := m["items"]; ok {
			walk(items, strings.TrimSuffix(at, ".")+"[].")
		}
		for _, k := range []string{"oneOf", "anyOf", "allOf"} {
			forms, _ := m[k].([]any)
			for _, f := range forms {
				walk(f, at)
			}
		}
	}
	walk(root, "")
	return names
}
