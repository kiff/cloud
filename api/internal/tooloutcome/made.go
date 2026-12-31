package tooloutcome

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/kiff/cloud/contract"
)

// madeNamed is how many of a held call's values are looked for as the id of a record: a call with more names none.
const madeNamed = 64

// madeRows is how many calls one read looks at.
const madeRows = 1000

// Made is a record that a held call names, and that an earlier call of the same agent on the same connection made.
type Made struct {
	// Arg is the argument of the held call that names it, by its last name, and ID the value it gives.
	Arg, ID string
	// Tool made it, At.
	Tool string
	At   time.Time
	// Pins are the values that call's connection fixed, as KIFF bound them when it was asked and as its permit signed them: never
	// what the app answered. What the agent gave itself isn't kept.
	Pins []contract.Pin
	// Unsure: more than one call answered with it, so which of them made it can't be told, and no values are given.
	Unsure bool
}

// ErrMadeUnread is the read of more calls than one read looks at: which record a call made isn't known from some of them.
var ErrMadeUnread = errors.New("more calls made what these held calls name than one read looks at")

// MadeReader reads what each held call's arguments name that an earlier call made.
type MadeReader interface {
	Made(ctx context.Context, tenantID string, args map[string]json.RawMessage) (map[string][]Made, error)
}

// Made reads them for the held calls args, by proposal id. A record is said to be made by one call alone (contract.MadeRecord):
// one that KIFF let through (its permit was minted) and that went through, before the held call, by the same agent, to the same
// audience. Where two did, it's Unsure. Anything else names nothing. Where the tables or the column don't exist yet, there are none.
func (p *Postgres) Made(ctx context.Context, tenantID string, args map[string]json.RawMessage) (map[string][]Made, error) {
	out := map[string][]Made{}
	if p == nil || p.pool == nil || len(args) == 0 {
		return out, nil
	}
	type named struct{ op, arg, id string }
	by := map[string][]named{}
	for _, op := range slices.Sorted(maps.Keys(args)) {
		for _, n := range idsIn(args[op]) {
			h := contract.MadeRecord(tenantID, n.id)
			by[h] = append(by[h], named{op: op, arg: n.arg, id: n.id})
		}
	}
	if len(by) == 0 {
		return out, nil
	}
	has, err := p.column(ctx, "made", &p.hasMade)
	if err != nil || !has {
		return out, err
	}
	var bound bool
	if err := p.pool.QueryRow(ctx, `SELECT to_regclass('cloud_meta.permit_bindings') IS NOT NULL`).Scan(&bound); err != nil || !bound {
		return out, err
	}
	rows, err := p.pool.Query(ctx, `
		SELECT h.key, m.made, m.tool, m.updated_at, COALESCE(mb.pins, ''),
		       mb.minted_at IS NOT NULL AND mb.audience <> '' AND mb.audience = hb.audience AND m.updated_at <= h.created_at
		  FROM gateway.invocations h
		  JOIN gateway.invocations m ON m.tenant_id = h.tenant_id AND m.agent_id = h.agent_id AND m.made = ANY($3) AND m.made <> ''
		   AND m.state = 'forwarded' AND m.key <> h.key
		  LEFT JOIN cloud_meta.permit_bindings hb ON hb.tenant_id = h.tenant_id AND hb.op = h.key
		  LEFT JOIN cloud_meta.permit_bindings mb ON mb.tenant_id = m.tenant_id AND mb.op = m.key
		 WHERE h.tenant_id = $1 AND h.key = ANY($2) AND h.agent_id <> ''
		 LIMIT $4`, tenantID, slices.Sorted(maps.Keys(args)), slices.Sorted(maps.Keys(by)), madeRows)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type maker struct {
		Made
		n  int
		ok bool
	}
	made, read := map[[2]string]*maker{}, 0
	for rows.Next() {
		read++
		var op, h, kept string
		var m maker
		var says *bool
		if err := rows.Scan(&op, &h, &m.Tool, &m.At, &kept, &says); err != nil {
			return nil, err
		}
		m.ok = says != nil && *says
		var pins []contract.Pin
		if kept != "" {
			if err := json.Unmarshal([]byte(kept), &pins); err != nil {
				return nil, fmt.Errorf("the pins of a call that made a record: %w", err)
			}
		}
		for _, pin := range pins {
			if pin.Fixed {
				m.Pins = append(m.Pins, pin)
			}
		}
		at := [2]string{op, h}
		if had := made[at]; had != nil {
			had.n++ // two calls answered this id: neither is said to have made it
			had.ok = had.ok || m.ok
			continue
		}
		m.n = 1
		made[at] = &m
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if read == madeRows {
		return nil, ErrMadeUnread // not all of them were read, so none is known to be the only one
	}
	for _, h := range slices.Sorted(maps.Keys(by)) {
		for _, n := range by[h] {
			if m := made[[2]string{n.op, h}]; m != nil && m.ok {
				one := m.Made
				if m.n > 1 {
					one.Unsure, one.Pins = true, nil
				}
				one.Arg, one.ID = n.arg, n.id
				out[n.op] = append(out[n.op], one)
			}
		}
	}
	for _, list := range out {
		slices.SortStableFunc(list, func(a, b Made) int { return bytes.Compare([]byte(a.Arg+"\x00"+a.ID), []byte(b.Arg+"\x00"+b.ID)) })
	}
	return out, nil
}

// Named are the values in a held call's arguments that can be a record's id, each with the argument that gives it: what Made looks
// for, and what a card says it couldn't read.
func Named(raw json.RawMessage) []Made {
	var out []Made
	for _, n := range idsIn(raw) {
		out = append(out, Made{Arg: n.arg, ID: n.id})
	}
	return out
}

type namedID struct{ arg, id string }

// idsIn are the values in a call's arguments that can be a record's id (contract.MadeID), each once, with the argument it's in.
// None for one with more than madeNamed.
func idsIn(raw json.RawMessage) []namedID {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil
	}
	var out []namedID
	seen := map[string]bool{}
	var in func(arg string, v any)
	in = func(arg string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(x)) {
				in(k, x[k])
			}
		case []any:
			for _, e := range x {
				in(arg, e)
			}
		default:
			if id := contract.MadeID(v); id != "" && !seen[id] {
				seen[id] = true
				out = append(out, namedID{arg: arg, id: id})
			}
		}
	}
	in("", v)
	if len(out) > madeNamed {
		return nil
	}
	return out
}
