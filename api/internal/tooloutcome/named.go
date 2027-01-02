package tooloutcome

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// namedLooks is how many of a taf's newest answers one held call's ids are looked for in.
const namedLooks = 100

// nameFields are where an app's answer says what a thing is called, without case or underscores. They choose a line that's drawn and
// decide nothing: a thing whose name stands under another one has no name that KIFF can tell.
var nameFields = map[string]bool{"name": true, "displayname": true, "title": true, "summary": true, "subject": true}

// Called is what an app calls a thing that a held call gives by its id, by an answer that the same agent had before it.
type Called struct {
	// Arg is the argument of the held call that gives the id, by its last name, and ID the value.
	Arg, ID string
	// Name is the app's own text: whoever can write in that app may have written it. At is when the answer came.
	Name string
	At   time.Time
	// Unsure: an answer holds the thing, and its name can't be told from it.
	Unsure bool
}

// CalledReader reads what an app calls the things that held calls give by their ids.
type CalledReader interface {
	Called(ctx context.Context, tenantID string, args map[string]json.RawMessage) (map[string][]Called, error)
}

// Called reads them for the held calls args, by proposal id, from what the same agent was answered on the same connection before the
// held call: the newest answer that holds a thing says its name, or that it can't be told. An id that no answer holds as a thing's own isn't in
// what it returns. Where the tables don't exist yet, there are none.
func (p *Postgres) Called(ctx context.Context, tenantID string, args map[string]json.RawMessage) (map[string][]Called, error) {
	out := map[string][]Called{}
	if p == nil || p.pool == nil {
		return out, nil
	}
	ids, all := map[string][]namedID{}, map[string]bool{}
	for op, raw := range args {
		for _, n := range idsIn(raw) {
			ids[op], all[n.id] = append(ids[op], n), true
		}
	}
	if len(all) == 0 {
		return out, nil
	}
	var bound bool
	if err := p.pool.QueryRow(ctx, `SELECT to_regclass('cloud_meta.permit_bindings') IS NOT NULL`).Scan(&bound); err != nil || !bound {
		return out, err
	}
	rows, err := p.pool.Query(ctx, `
		SELECT h.key, m.result::text, m.updated_at
		  FROM gateway.invocations h
		  JOIN cloud_meta.permit_bindings hb ON hb.tenant_id = h.tenant_id AND hb.op = h.key AND hb.audience <> ''
		 CROSS JOIN LATERAL (
			SELECT i.result, i.updated_at
			  FROM gateway.invocations i
			  JOIN cloud_meta.permit_bindings ib ON ib.tenant_id = i.tenant_id AND ib.op = i.key AND ib.audience = hb.audience AND ib.minted_at IS NOT NULL
			 WHERE i.tenant_id = h.tenant_id AND i.agent_id = h.agent_id AND i.state = 'forwarded' AND i.key <> h.key
			   AND i.updated_at <= h.created_at AND i.result IS NOT NULL
			 ORDER BY i.updated_at DESC
			 LIMIT $4) m
		 WHERE h.tenant_id = $1 AND h.key = ANY($2) AND h.agent_id <> ''
		   AND EXISTS (SELECT 1 FROM unnest($3::text[]) id WHERE strpos(m.result::text, id) > 0)
		 ORDER BY h.key, m.updated_at DESC`, tenantID, slices.Sorted(maps.Keys(ids)), slices.Sorted(maps.Keys(all)), namedLooks)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[string]map[namedID]Called{}
	for rows.Next() {
		var op, answer string
		var at time.Time
		if err := rows.Scan(&op, &answer, &at); err != nil {
			return nil, fmt.Errorf("what an app calls what a held call names: %w", err)
		}
		if found[op] == nil {
			found[op] = map[namedID]Called{}
		}
		calledBy(found[op], ids[op], answer, at)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for op, list := range ids {
		for _, n := range list {
			if one, ok := found[op][n]; ok {
				out[op] = append(out[op], one)
			}
		}
	}
	return out, nil
}

// calledBy adds to found what one answer calls each of ids. Answers are given newest first, and the first that holds a thing decides,
// named or not: an older name is never said over a newer answer that can't tell it.
func calledBy(found map[namedID]Called, ids []namedID, answer string, at time.Time) {
	docs, cut := answerDocs(answer)
	for _, n := range ids {
		if _, ok := found[n]; ok {
			continue
		}
		name, held := nameIn(docs, n.id)
		if held || slices.ContainsFunc(cut, func(text string) bool { return strings.Contains(text, n.id) }) {
			found[n] = Called{Arg: n.arg, ID: n.id, Name: name, At: at, Unsure: name == ""}
		}
	}
}

// answerDocs are the JSON values in a tool's answer, and those of its texts that begin as one and can't be read as one: cut short.
// A text that isn't JSON at all is neither: which thing an id in a sentence belongs to can't be told.
func answerDocs(answer string) (docs []any, cut []string) {
	var res struct {
		Structured map[string]any          `json:"structuredContent"`
		Content    []struct{ Text string } `json:"content"`
	}
	if numbered(answer, &res) != nil {
		return nil, []string{answer}
	}
	if res.Structured != nil {
		docs = append(docs, res.Structured)
	}
	for _, c := range res.Content {
		text := strings.TrimSpace(c.Text)
		if !strings.HasPrefix(text, "{") && !strings.HasPrefix(text, "[") {
			continue
		}
		var v any
		if numbered(text, &v) != nil {
			cut = append(cut, text)
			continue
		}
		docs = append(docs, v)
	}
	return docs, cut
}

// numbered reads JSON with its numbers as they're written, so that a long id keeps each digit.
func numbered(text string, into any) error {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	return dec.Decode(into)
}

// nameIn is the one name that docs give the thing whose own id is id. held says that they hold the thing, named or not. An object
// that holds id under any other field, as a page does its section's, isn't that thing, and two names are none.
func nameIn(docs []any, id string) (name string, held bool) {
	names := map[string]bool{}
	var in func(any)
	in = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if ownID(x) == id {
				held = true
				for k, e := range x {
					if s, ok := e.(string); ok && nameFields[strings.ToLower(strings.ReplaceAll(k, "_", ""))] && strings.TrimSpace(s) != "" {
						names[strings.TrimSpace(s)] = true
					}
				}
			}
			for _, e := range x {
				in(e)
			}
		case []any:
			for _, e := range x {
				in(e)
			}
		}
	}
	for _, d := range docs {
		in(d)
	}
	if len(names) != 1 {
		return "", held
	}
	for n := range names {
		name = n
	}
	return name, held
}

// ownID is the id of the thing that an object is, or "": its field called id, and no other, since a field such as section_id or
// parentId is of another thing. Two that differ say nothing.
func ownID(x map[string]any) string {
	own := ""
	for k, v := range x {
		if !strings.EqualFold(k, "id") {
			continue
		}
		id := ""
		switch s := v.(type) {
		case string:
			id = s
		case json.Number:
			id = s.String()
		}
		if id == "" || own != "" && own != id {
			return ""
		}
		own = id
	}
	return own
}
