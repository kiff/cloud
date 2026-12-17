package gateway

import (
	"encoding/json"
	"regexp"
	"strings"
)

// A vendor's read-only mark (MCP's readOnlyHint, a managed provider's tag)
// is the vendor's word, and some vendors give it to a tool that can also
// change things: a GraphQL tool tagged read-only "executes a custom GraphQL
// document that may perform mutations". A read runs with no ask, so the
// classify route (classify_route.go) takes the mark only when nothing about
// the tool says it can change things: unknown means a write. This is the
// connection service's own check, moved here so that one place decides what
// a read is.

// mayChangeName is a tool name that says it may run whatever it's given: a
// GraphQL document (GRAPH_QL, GQL), a command, anything raw or custom. When
// unsure, it's a write: a vendor's "custom properties" or "raw content"
// reads come out writes too, which only costs Setup a read it can't make.
var mayChangeName = regexp.MustCompile(`(?i)(^|[_\-.])(graph_?ql|gql|execute|proxy|raw|api_call|http_request)([_\-.]|$)`)

// mayChangeCustomName is "custom" in a tool name only where it sits beside a
// word that says what the tool runs: a custom request, query, call, code,
// script, action, mutation, document, GraphQL or API. A vendor's "custom
// fields", "custom types", "custom roles" or "custom emoji" are things it
// stores, and a read-only tool that lists them is a read (31 getters on
// the first managed apps were held for the bare word).
var mayChangeCustomName = regexp.MustCompile(`(?i)(^|[_\-.])custom[_\-.](request|query|call|code|script|sql|action|command|mutation|document|graph_?ql|gql|api|http|endpoint)([_\-.]|$)|(^|[_\-.])(request|query|call|code|script|sql|action|command|mutation|document|graph_?ql|gql|api|http|endpoint)[_\-.]custom([_\-.]|$)`)

// mayChangeWords is a description that says the tool can change things, or
// runs any request or document it's given.
var mayChangeWords = regexp.MustCompile(`(?i)including mutations|may perform mutations|performs? mutations|(executes?|runs?) (a |any )?(custom|raw|arbitrary) |arbitrary (requests?|quer(y|ies)|calls?|endpoints?|operations?)\b|any (rest |http |api )?(endpoint|request|call)\b|custom (graphql|request|document|api call)|raw (http |api )?request`)

// mayChangeArgs are arguments that may take a free-form document, program,
// body or raw request: whatever is in them is what the vendor runs. When
// unsure, it's a write: a code argument is often a discount code to look up,
// and is counted all the same.
var mayChangeArgs = map[string]bool{
	"document": true, "mutation": true, "graphql": true, "graphql_query": true, "graphql_document": true,
	"body": true, "raw": true, "raw_request": true, "request_body": true, "payload": true, "http_method": true,
	"sql": true, "statement": true, "script": true, "command": true, "code": true,
}

// mayChangeTargets is an argument that names where a raw request goes: beside
// a method, the tool sends whatever request it's given.
var mayChangeTargets = map[string]bool{"url": true, "path": true, "endpoint": true}

// mayChangeGraphQL is a query argument's description that says the query is a
// GraphQL document, which can hold a mutation, not a search's words.
var mayChangeGraphQL = regexp.MustCompile(`(?i)graphql|mutation`)

// MayChange reports whether anything about a tool says it can change things,
// whatever the vendor's read-only mark: its name (GRAPH_QL, EXECUTE, RAW,
// CUSTOM_REQUEST), its description ("including mutations", any request), or
// its arguments, nested ones included: a free-form document, program, body
// or raw request, a method beside a url, path or endpoint, a query that
// takes GraphQL or doesn't say what it takes, or one given by reference. A search's query ("from:ana
// is:unread") is a read's argument, and stays one.
func MayChange(name, description string, inputSchema json.RawMessage) bool {
	if mayChangeName.MatchString(name) || mayChangeCustomName.MatchString(name) || mayChangeWords.MatchString(description) {
		return true
	}
	if len(inputSchema) == 0 {
		return false
	}
	var root mayChangeNode
	if json.Unmarshal(inputSchema, &root) != nil {
		return true // a schema that can't be read says nothing it only reads
	}
	seen := map[string]bool{}
	if root.mayChange(seen, 0) {
		return true
	}
	if seen["method"] {
		for target := range mayChangeTargets {
			if seen[target] {
				return true
			}
		}
	}
	return false
}

// mayChangeNode is the part of a JSON Schema MayChange reads: an object's
// properties, an array's items, and the alternatives of anyOf, oneOf and
// allOf, at any depth, and a reference ($ref), which it doesn't follow.
type mayChangeNode struct {
	Ref         string                   `json:"$ref"`
	Description string                   `json:"description"`
	Properties  map[string]mayChangeNode `json:"properties"`
	Items       *mayChangeNode           `json:"items"`
	AnyOf       []mayChangeNode          `json:"anyOf"`
	OneOf       []mayChangeNode          `json:"oneOf"`
	AllOf       []mayChangeNode          `json:"allOf"`
}

// mayChangeDepth bounds how deep mayChange reads a schema; past it, the
// tool says nothing it only reads.
const mayChangeDepth = 32

// mayChange reports whether an argument in n says the tool can change
// things, noting each argument's name in seen for the raw request's shape.
func (n mayChangeNode) mayChange(seen map[string]bool, depth int) bool {
	// A node given by reference, or too deep, says nothing it only reads.
	if depth > mayChangeDepth || n.Ref != "" {
		return true
	}
	for arg, p := range n.Properties {
		a := strings.ToLower(arg)
		seen[a] = true
		if mayChangeArgs[a] {
			return true
		}
		// A query that takes GraphQL, or doesn't say what it takes, is a
		// document to run: only one that says it's a search's words is a read's.
		if (a == "query" || a == "q") && (mayChangeGraphQL.MatchString(p.Description) || strings.TrimSpace(p.Description) == "") {
			return true
		}
		if p.mayChange(seen, depth+1) {
			return true
		}
	}
	if n.Items != nil && n.Items.mayChange(seen, depth+1) {
		return true
	}
	for _, alts := range [][]mayChangeNode{n.AnyOf, n.OneOf, n.AllOf} {
		for _, alt := range alts {
			if alt.mayChange(seen, depth+1) {
				return true
			}
		}
	}
	return false
}
