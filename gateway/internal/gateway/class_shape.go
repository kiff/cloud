package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// A read whose answer hands out access is no read, whatever its name and its
// read-only mark say: what decides is what the call returns, read from the
// output schema its server lists (design/class-by-kind.md, rule 2). A read
// verb with the read-only mark makes a read only when the output schema names
// nothing that carries access. The schema only raises: a tool with no schema
// stored, or one that names nothing, classes exactly as it did.
//
// The lists and the walk are planque's (internal/connector/access.go,
// AccessByResponse), copied so KIFF, the boundary, reads the same shapes
// planque does; TestKIFFsShapeListsHoldPlanquesNames holds them to a pinned
// copy of planque's, so KIFF never holds fewer. accessHolders are KIFF's own,
// from the cases batches.

// accessCredentialProps are response properties that hand out a credential.
var accessCredentialProps = map[string]bool{
	"accesstoken": true, "refreshtoken": true, "idtoken": true, "sessiontoken": true, "bearertoken": true,
	"apikey": true, "apitoken": true, "clientsecret": true, "secret": true, "privatekey": true, "password": true,
}

// accessExpiryProps are the ends of response properties that say how long
// something lasts.
var accessExpiryProps = map[string]bool{
	"expires": true, "expiresat": true, "expiresin": true, "expiration": true, "expirationtime": true,
	"expirationdate": true, "expiry": true, "expiresafter": true, "validuntil": true, "ttl": true,
}

// accessScopeProps are response properties that say what something opens.
var accessScopeProps = map[string]bool{"scope": true, "scopes": true}

// accessLinkProps are the ends of response properties that hold a link.
var accessLinkProps = map[string]bool{"url": true, "uri": true, "link": true, "href": true}

// accessHolders are links that let their holder in on their own, with no
// expiry beside them in the schema: a file's download or public link, a
// meeting's host start link, a signed URL (cases batches 35 to 37: Zoom's
// start_url, monday.com's public_url, Asana's and Airtable's download links).
var accessHolders = map[string]bool{"downloadurl": true, "publicurl": true, "starturl": true, "signedurl": true, "presignedurl": true}

// accessBookmarks are the starts of a provider's own place in a list: a page
// or sync token is no credential.
var accessBookmarks = []string{"page", "next", "sync", "cursor", "continuation", "resume", "delta", "pagination", "csrf"}

// maxShapeVisits bounds the nodes one output schema's walk visits, and
// maxShapeFacets the schemas one property is read as.
const (
	maxShapeVisits = 500
	maxShapeFacets = 32
)

// shapeHandsOutAccess reports whether a call's output schema hands out
// access, by its shape alone, at any depth (properties, an array's items,
// anyOf, oneOf, allOf, and references within the schema):
//   - a property that is a credential (accessCredentialProps), or one the
//     schema marks as one (format password, or writeOnly);
//   - a property that is a holder link (accessHolders);
//   - a map whose every value is a link-holding string, named images
//     (Figma's rendered images: node id → image URL);
//   - or, in one object, a string that is a link or a token beside a field
//     that says how long it lasts or what it opens: {url, expiresAt}.
//
// Every place a schema holds a schema is walked: properties, a map's values
// (additionalProperties), patterned and dependent properties, items as a
// schema or a list, prefixItems, the conditional branches, and the
// combinators. Here KIFF walks more than planque's AccessByResponse does
// (it follows properties, an object items and the combinators), which only
// holds more.
//
// No schema (none, or null) says nothing: no access. A schema KIFF can't read
// (not an object, past the walk's bounds, or a reference it doesn't hold) is
// held: what wasn't read can't be said to let no one in.
func shapeHandsOutAccess(output json.RawMessage) bool {
	link, key := shapeOpens(output, nil)
	return link || key
}

// shapeOpens is shapeHandsOutAccess by what is handed out: link where every
// field that says so holds a link, which the relay that brings the answer can
// leave out (linksLeftOut), and key for a credential, a token that lasts or
// opens something, or a schema KIFF couldn't read whole.
//
// out are the fields the relay leaves out of this tool's answer because its reviewed row names them (link_in): a credential
// in one is a link here, since it goes as the link beside it does. Each is a path of names, as the relay reads it: its last
// field anywhere inside the ones before it. The row is the one list of them, and the relay cuts by it.
func shapeOpens(output json.RawMessage, out [][]string) (link, key bool) {
	if t := bytes.TrimSpace(output); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return false, false
	}
	var root map[string]any
	if json.Unmarshal(output, &root) != nil {
		return false, true
	}
	defs := map[string]map[string]any{}
	for _, key := range []string{"$defs", "definitions"} {
		if m, ok := root[key].(map[string]any); ok {
			for name, d := range m {
				if dm, ok := d.(map[string]any); ok {
					defs["#/"+key+"/"+name] = dm
				}
			}
		}
	}
	visits, unread, seen := 0, false, map[string]bool{}
	facets := func(p map[string]any) []map[string]any {
		var out []map[string]any
		met := map[string]bool{}
		next := []map[string]any{p}
		for len(next) > 0 {
			f := next[0]
			next = next[1:]
			if f == nil {
				continue
			}
			if len(out) == maxShapeFacets {
				unread = true
				break
			}
			out = append(out, f)
			if ref, ok := f["$ref"].(string); ok && !met[ref] {
				met[ref] = true
				next = append(next, defs[ref])
			}
			for _, key := range []string{"anyOf", "oneOf", "allOf"} {
				alts, _ := f[key].([]any)
				for _, a := range alts {
					if am, ok := a.(map[string]any); ok {
						next = append(next, am)
					}
				}
			}
		}
		return out
	}
	// walk says whether n holds a key, and notes a link: the whole schema is
	// read for a key, whatever links it names.
	//
	// in is how far into each path of out the walk stands. A schema shared by two places is read once for each place's in: a
	// password the row names in one of them is still a key in the other.
	var walk func(n map[string]any, in []int) bool
	walk = func(n map[string]any, in []int) bool {
		if n == nil {
			return false
		}
		if visits >= maxShapeVisits {
			unread = true
			return false
		}
		visits++
		if ref, ok := n["$ref"].(string); ok && !seen[ref+fmt.Sprint(in)] {
			seen[ref+fmt.Sprint(in)] = true
			if d, found := defs[ref]; !found {
				unread = true
			} else if walk(d, in) {
				return true
			}
		}
		props, _ := n["properties"].(map[string]any)
		aLink, token, lasts := false, false, false
		names := make([]string, 0, len(props))
		for prop := range props {
			names = append(names, prop)
		}
		slices.Sort(names)
		for _, prop := range names {
			pm, _ := props[prop].(map[string]any)
			k := shapeName(prop)
			inside, leaves := slices.Clone(in), false
			for i, path := range out {
				switch {
				case path[in[i]] != k:
				case in[i] == len(path)-1:
					leaves = true
				default:
					inside[i]++
				}
			}
			// Only as plain text, which the relay is known to take out. Anything else there is read as it is anywhere.
			if leaves && !slices.ContainsFunc(facets(pm), func(f map[string]any) bool { return !shapePlainText(f) || shapeMarkedCredential(f) }) {
				link = true
			} else if accessCredentialProps[k] {
				return true
			}
			for _, f := range facets(pm) {
				if shapeMarkedCredential(f) {
					return true
				}
				if shapeStringTyped(f) {
					link = link || accessHolders[k]
					aLink = aLink || shapeIsLink(k, f)
					token = token || strings.HasSuffix(k, "token") && !shapeBookmark(k)
				}
				link = link || k == "images" && shapeMapOfStrings(f)
			}
			lasts = lasts || shapeIsExpiry(k) || accessScopeProps[k]
			if walk(pm, inside) {
				return true
			}
		}
		link = link || aLink && lasts
		if token && lasts {
			return true
		}
		// Every other place a schema holds a schema, so "at any depth" is
		// every depth: a map's values (additionalProperties, a map keyed by
		// id), patterned and dependent properties, tuples (items as a list,
		// prefixItems), and the conditional branches. Raise-only: a branch
		// walked that never applies can only hold more.
		for _, key := range []string{"items", "additionalProperties", "unevaluatedProperties", "additionalItems", "unevaluatedItems",
			"contains", "propertyNames", "if", "then", "else"} {
			if m, ok := n[key].(map[string]any); ok && walk(m, in) {
				return true
			}
		}
		for _, key := range []string{"items", "prefixItems"} {
			list, _ := n[key].([]any)
			for _, a := range list {
				if am, ok := a.(map[string]any); ok && walk(am, in) {
					return true
				}
			}
		}
		for _, key := range []string{"patternProperties", "dependentSchemas", "dependencies"} {
			byName, _ := n[key].(map[string]any)
			for _, name := range slices.Sorted(maps.Keys(byName)) {
				if am, ok := byName[name].(map[string]any); ok && walk(am, in) {
					return true
				}
			}
		}
		for _, key := range []string{"anyOf", "oneOf", "allOf"} {
			alts, _ := n[key].([]any)
			for _, a := range alts {
				if am, ok := a.(map[string]any); ok && walk(am, in) {
					return true
				}
			}
		}
		return false
	}
	key = walk(root, make([]int, len(out))) || unread
	return link, key
}

// shapeName is a property's name without its case or its separators.
func shapeName(prop string) string {
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(prop))
}

func shapeIsExpiry(k string) bool {
	for e := range accessExpiryProps {
		if strings.HasSuffix(k, e) {
			return true
		}
	}
	return false
}

// shapeMarkedCredential: the schema says the value is a secret (format
// password, writeOnly).
func shapeMarkedCredential(p map[string]any) bool {
	f, _ := p["format"].(string)
	w, _ := p["writeOnly"].(bool)
	return strings.EqualFold(f, "password") || w
}

// shapeStringTyped: a string, or untyped (it could hold one).
func shapeStringTyped(p map[string]any) bool {
	switch t := p["type"].(type) {
	case nil:
		return true
	case string:
		return t == "string"
	case []any:
		return slices.Contains(t, any("string"))
	}
	return false
}

// shapePlainText: a string that may be null, or untyped with nothing said to be inside.
func shapePlainText(p map[string]any) bool {
	for _, inside := range []string{"properties", "additionalProperties", "patternProperties", "items", "prefixItems"} {
		if p[inside] != nil {
			return false
		}
	}
	switch t := p["type"].(type) {
	case nil:
		return true
	case string:
		return t == "string" || t == "null"
	case []any:
		return !slices.ContainsFunc(t, func(one any) bool { return one != "string" && one != "null" })
	}
	return false
}

// shapeIsLink: a link by its format, or a url, uri, link or href.
func shapeIsLink(k string, p map[string]any) bool {
	switch f, _ := p["format"].(string); strings.ToLower(f) {
	case "uri", "url", "iri", "uri-reference":
		return true
	}
	for l := range accessLinkProps {
		if strings.HasSuffix(k, l) {
			return true
		}
	}
	return false
}

// shapeMapOfStrings: an object whose values are strings, or untyped
// (additionalProperties a string schema, or true): Figma's images, node id →
// image URL.
func shapeMapOfStrings(p map[string]any) bool {
	t, _ := p["type"].(string)
	if t != "" && t != "object" {
		return false
	}
	switch ap := p["additionalProperties"].(type) {
	case bool:
		return ap
	case map[string]any:
		return shapeStringTyped(ap)
	}
	return false
}

func shapeBookmark(k string) bool {
	for _, b := range accessBookmarks {
		if strings.HasPrefix(k, b) {
			return true
		}
	}
	return false
}

// answerHandsOut says t's answer hands out access: it was connected as the form
// of a read that does (HandOver), or its stored output schema says so
// (shapeOpens): a key always, a link unless it's left out before the answer
// reaches the taf (linksLeftOut). A tool with neither says nothing.
func (t Tool) answerHandsOut() bool {
	link, key := shapeOpens(t.OutputSchema, t.rowLeavesOut())
	return t.HandOver || key || link && !t.linksLeftOut()
}

// rowLeavesOut are the fields t's reviewed row, or that of the named tool its pinned operation is the same call as, says a way
// in is in (link_in), each a path of names. The relay leaves them
// out of a look's answer; whether this answer is one is linksLeftOut's to say, and where it isn't, they hold as links do.
func (t Tool) rowLeavesOut() [][]string {
	row, ok := twinEntry(t.App, t.classedName(), t.pinnedOperation())
	if !ok {
		row, _ = tableEntry(t.App, t.rowName())
	}
	var out [][]string
	for _, field := range row.linkIn {
		path := strings.Split(field, ".")
		for i := range path {
			path[i] = shapeName(path[i])
		}
		out = append(out, path)
	}
	return out
}

// linksLeftOut says every link that lets its holder in is taken out of t's
// answer before the taf reads it, so asking its owner first would protect
// nobody. It holds for a look on one of planque's grants, and only there:
//   - planque leaves such links out of the answer to every call whose permit
//     says it only looks, for every app, read from the link itself;
//   - the permit says so of a tool the rules class a read (apps/api
//     callClass.does), and nothing raises one call of it above that: no
//     reviewed condition, and no vendor operation it pins, but for one that's
//     a look somebody read (sameLook).
//
// A tool whose reviewed row says it hands out a link is its row's (handsOut),
// and planque passes its answer on whole, unless somebody read it and found that
// it only looks (onlyLooksAt, rowHolds).
func (t Tool) linksLeftOut() bool {
	if !t.asked && !onPlanqueGrant(t) || t.Conditioned() || t.pinnedOperation() != "" && !t.narrowedLook() {
		return false
	}
	c, _ := ClassifyBy(t.classedTool())
	return c == ClassRead
}
