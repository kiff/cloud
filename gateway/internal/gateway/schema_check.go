package gateway

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/kiff/cloud/gateway/internal/secret"
)

// A call's arguments are checked against the tool's stored schema before
// anything is decided, held or stored, so the owner is never asked about a
// call the tool would refuse for its shape (a held browse_act that put a
// field's words in option, with no label, could never run; nor could an
// approved mail with a subject its connection doesn't take). Which tools:
// schemaChecked. Every other goes on as before.
//
// The check reads a small, exact subset of JSON Schema: type, required,
// properties, additionalProperties (false, or left out), items, enum, oneOf
// (of object schemas), and the bounds maxItems, minItems, maxLength, minimum
// and maximum; description, title, default, examples and format are words for
// the agent. A schema that uses anything else anywhere is not checked at all:
// the check refuses only what it can read for certain, never on a keyword it
// doesn't know.

// schemaChecked says whether t's calls are checked against its schema: on a
// planque connection, for the caller's own grant, every tool that takes only
// what it lists (planque refuses the rest at the call, after its person's
// yes), and the browser's, whose steps are closed under an open top. A tool
// whose schema takes more than it lists isn't: its vendor may take it.
func schemaChecked(t Tool, relays []string, tenant string) bool {
	if connectionGrant(t, relays, tenant) == "" {
		return false
	}
	_, closed := topArguments(t.InputSchema)
	return closed || strings.HasPrefix(t.UpstreamTool, "browse_")
}

// toolSchemaRefusal is why args, as splitArgs left them, don't fit t's
// schema as tools/list serves it to the agent: without the idempotency
// argument and the fixed arguments, which KIFF sets and the agent never does
// (dropArg, as listed). A call that sends one of these all the same isn't
// refused here: KIFF writes the first over, and withFixed answers for the
// others. The gateway's own request argument isn't the tool's either, so it
// isn't checked.
func toolSchemaRefusal(t Tool, args map[string]any) string {
	if len(t.InputSchema) == 0 {
		return ""
	}
	var s map[string]any
	if json.Unmarshal(t.InputSchema, &s) != nil || s == nil {
		return ""
	}
	props, _ := s["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	if t.IdempotencyArg != "" {
		dropArg(s, props, t.IdempotencyArg)
	}
	fixed, err := t.fixedArgs()
	if err != nil {
		fixed = nil // withFixed says so
	}
	for k := range fixed {
		dropArg(s, props, k)
	}
	if _, had := s["properties"]; had {
		s["properties"] = props
	}
	own := make(map[string]any, len(args))
	for k, v := range args {
		if _, isFixed := fixed[k]; !isFixed && k != RequestArg && !t.kiffsOwn(k) {
			own[k] = v
		}
	}
	return schemaRefusal(s, own)
}

// schemaRefusal is why args don't fit s, as the agent reads it, or "" when
// they do, or when s isn't a schema this check reads.
func schemaRefusal(s map[string]any, args map[string]any) string {
	if !readable(s) {
		return ""
	}
	if why := fits(s, args, "arguments"); why != "" {
		return "the arguments don't fit the tool's schema: " + why
	}
	return ""
}

// loggedWhy is a refusal's reason as our log keeps it: it names the argument,
// never its value. An argument the schema doesn't list is named by the agent,
// so the reason is cut, and a key or a token in it is taken out.
func loggedWhy(why string) string {
	if r := []rune(secret.Redact(why)); len(r) > 200 {
		return string(r[:200])
	}
	return secret.Redact(why)
}

var (
	checkedKeywords    = []string{"type", "required", "properties", "additionalProperties", "items", "enum", "oneOf", "maxItems", "minItems", "maxLength", "minimum", "maximum"}
	annotationKeywords = []string{"description", "title", "default", "examples", "format"}
)

// readable says every keyword in s, at every level, is one this check reads
// or a word for the agent, and each has the shape it expects.
func readable(s map[string]any) bool {
	for k, v := range s {
		switch {
		case slices.Contains(annotationKeywords, k):
		case !slices.Contains(checkedKeywords, k):
			return false
		case k == "properties":
			props, ok := v.(map[string]any)
			if !ok {
				return false
			}
			for _, p := range props {
				ps, ok := p.(map[string]any)
				if !ok || !readable(ps) {
					return false
				}
			}
		case k == "items":
			is, ok := v.(map[string]any)
			if !ok || !readable(is) {
				return false
			}
		case k == "oneOf":
			alts, ok := v.([]any)
			if !ok || len(alts) == 0 {
				return false
			}
			for _, a := range alts {
				as, ok := a.(map[string]any)
				if !ok || as["type"] != "object" || !readable(as) {
					return false
				}
			}
		case k == "additionalProperties":
			if b, ok := v.(bool); !ok || b {
				return false // true is the default, said; a schema here isn't read
			}
		case k == "required":
			if _, ok := v.([]any); !ok {
				return false
			}
		case k == "enum":
			if _, ok := v.([]any); !ok {
				return false
			}
		case k == "type":
			t, ok := v.(string)
			if !ok || !slices.Contains([]string{"object", "array", "string", "boolean", "integer", "number", "null"}, t) {
				return false
			}
		default: // the bounds
			if _, ok := v.(float64); !ok {
				return false
			}
		}
	}
	return true
}

// fits is why v doesn't fit s, at path, or "".
func fits(s map[string]any, v any, path string) string {
	if t, ok := s["type"].(string); ok {
		if why := typed(t, v, path); why != "" {
			return why
		}
	}
	if enum, ok := s["enum"].([]any); ok && !slices.ContainsFunc(enum, func(e any) bool { return same(e, v) }) {
		return path + " isn't one of the values it allows"
	}
	if alts, ok := s["oneOf"].([]any); ok {
		n := 0
		for _, a := range alts {
			if fits(a.(map[string]any), v, path) == "" {
				n++
			}
		}
		switch {
		case n == 0:
			return path + " is none of the forms it allows: give it exactly one form's keys, each the form requires"
		case n > 1:
			return path + " fits more than one of the forms it allows: give it exactly one form's keys"
		}
	}
	switch x := v.(type) {
	case map[string]any:
		props, _ := s["properties"].(map[string]any)
		if req, ok := s["required"].([]any); ok {
			for _, r := range req {
				if name, ok := r.(string); ok {
					if _, there := x[name]; !there {
						return path + " is missing " + name
					}
				}
			}
		}
		for _, k := range sortedKeys(x) {
			p, listed := props[k].(map[string]any)
			if !listed {
				if s["additionalProperties"] == false {
					return path + " has " + k + ", which it doesn't take"
				}
				continue
			}
			if why := fits(p, x[k], path+"."+k); why != "" {
				return why
			}
		}
	case []any:
		if m, ok := s["maxItems"].(float64); ok && float64(len(x)) > m {
			return fmt.Sprintf("%s has %d items, more than %d", path, len(x), int(m))
		}
		if m, ok := s["minItems"].(float64); ok && float64(len(x)) < m {
			return fmt.Sprintf("%s has %d items, fewer than %d", path, len(x), int(m))
		}
		if is, ok := s["items"].(map[string]any); ok {
			for i, item := range x {
				if why := fits(is, item, path+"."+strconv.Itoa(i+1)); why != "" {
					return why
				}
			}
		}
	case string:
		if m, ok := s["maxLength"].(float64); ok && float64(len([]rune(x))) > m {
			return fmt.Sprintf("%s is longer than %d characters", path, int(m))
		}
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return "" // a number past a float's range isn't compared here
		}
		if m, ok := s["minimum"].(float64); ok && f < m {
			return fmt.Sprintf("%s is below %v", path, m)
		}
		if m, ok := s["maximum"].(float64); ok && f > m {
			return fmt.Sprintf("%s is above %v", path, m)
		}
	}
	return ""
}

// typed is why v isn't of JSON type t, at path, or "".
func typed(t string, v any, path string) string {
	ok := false
	switch t {
	case "object":
		_, ok = v.(map[string]any)
	case "array":
		_, ok = v.([]any)
	case "string":
		_, ok = v.(string)
	case "boolean":
		_, ok = v.(bool)
	case "number":
		_, ok = v.(json.Number)
	case "integer":
		// By value, as JSON Schema reads it: 2.0 and 1e2 are integers.
		n, isNum := v.(json.Number)
		ok = isNum && integral(string(n))
	case "null":
		ok = v == nil
	}
	if ok {
		return ""
	}
	return path + " isn't " + article(t) + " " + t
}

// integral says the JSON number n is a whole number, from its digits alone:
// no arithmetic on its exponent, however large ("1e999999999" is whole).
func integral(n string) bool {
	n = strings.TrimPrefix(n, "-")
	mant, expText, hasExp := strings.Cut(strings.ToLower(n), "e")
	whole, frac, _ := strings.Cut(mant, ".")
	frac = strings.TrimRight(frac, "0")
	if strings.Trim(whole+frac, "0") == "" {
		return true // zero
	}
	if frac == "" {
		// A whole mantissa: whole for any exponent but a negative one, which
		// divides it by ten that many times.
		if !hasExp || !strings.HasPrefix(expText, "-") {
			return true
		}
	}
	exp, err := strconv.Atoi(strings.TrimPrefix(expText, "+"))
	if hasExp && err != nil {
		return !strings.HasPrefix(expText, "-") // past an int: huge (whole) or tiny (not)
	}
	digits := strings.TrimLeft(whole+frac, "0")
	scale := len(frac) - exp
	for strings.HasSuffix(digits, "0") {
		digits, scale = digits[:len(digits)-1], scale-1
	}
	return scale <= 0
}

func article(t string) string {
	if strings.ContainsAny(t[:1], "aeiou") {
		return "an"
	}
	return "a"
}

// same says an enum's value e (as the schema's JSON reads it) is v (as the
// call's arguments read it, numbers as json.Number).
func same(e, v any) bool {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		ef, ok := e.(float64)
		return err == nil && ok && f == ef
	case string, bool, nil:
		return e == v
	}
	return false
}
