package gateway

import (
	"bytes"
	"encoding/json"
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
// No schema (none, or null) says nothing: no access. A schema KIFF can't read
// (not an object, past the walk's bounds, or a reference it doesn't hold) is
// held: what wasn't read can't be said to let no one in.
func shapeHandsOutAccess(output json.RawMessage) bool {
	if t := bytes.TrimSpace(output); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return false
	}
	var root map[string]any
	if json.Unmarshal(output, &root) != nil {
		return true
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
	var walk func(n map[string]any) bool
	walk = func(n map[string]any) bool {
		if n == nil {
			return false
		}
		if visits >= maxShapeVisits {
			unread = true
			return false
		}
		visits++
		if ref, ok := n["$ref"].(string); ok && !seen[ref] {
			seen[ref] = true
			if d, found := defs[ref]; !found {
				unread = true
			} else if walk(d) {
				return true
			}
		}
		props, _ := n["properties"].(map[string]any)
		link, token, lasts := false, false, false
		names := make([]string, 0, len(props))
		for prop := range props {
			names = append(names, prop)
		}
		slices.Sort(names)
		for _, prop := range names {
			pm, _ := props[prop].(map[string]any)
			k := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(prop))
			if accessCredentialProps[k] {
				return true
			}
			for _, f := range facets(pm) {
				if shapeMarkedCredential(f) {
					return true
				}
				if shapeStringTyped(f) {
					if accessHolders[k] {
						return true
					}
					link = link || shapeIsLink(k, f)
					token = token || strings.HasSuffix(k, "token") && !shapeBookmark(k)
				}
				if k == "images" && shapeMapOfStrings(f) {
					return true
				}
			}
			lasts = lasts || shapeIsExpiry(k) || accessScopeProps[k]
			if walk(pm) {
				return true
			}
		}
		if (link || token) && lasts {
			return true
		}
		if items, ok := n["items"].(map[string]any); ok && walk(items) {
			return true
		}
		for _, key := range []string{"anyOf", "oneOf", "allOf"} {
			alts, _ := n[key].([]any)
			for _, a := range alts {
				if am, ok := a.(map[string]any); ok && walk(am) {
					return true
				}
			}
		}
		return false
	}
	return walk(root) || unread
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

// shapeHandsOut says t's stored output schema hands out access
// (shapeHandsOutAccess). A tool with none stored says nothing.
func (t Tool) shapeHandsOut() bool {
	return shapeHandsOutAccess(t.OutputSchema)
}
