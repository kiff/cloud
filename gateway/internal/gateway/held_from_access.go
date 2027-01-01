package gateway

import (
	"slices"
	"strings"
)

// heldFromAccess says that no call of t on tenant's account can hand out access, where only its app's hands_out_when rules say
// that some might: each of those goes by an argument, and the gateway itself refuses a call that sends one (schemaChecked, before
// the call is classed). It rests on that check alone, never on what the connection says of itself. So it's false, and the record
// stays as it was, wherever a call isn't checked, the schema can't be read, or anything in it, or set for it, could carry one of
// those arguments. What a call asks for still decides that call (handsOutOnCall).
func (t Tool) heldFromAccess(tenant string) bool {
	tablesOnce.Do(loadTables)
	ps := planqueURLs.Load()
	if ps == nil || !schemaChecked(t, *ps, tenant) {
		return false
	}
	// Anything else that makes it hand out, or a table that can't be read.
	app := strings.ToLower(t.App)
	if t.handsOut() || t.mayCarryARecord() || tablesErr != nil || app == "" {
		return false
	}
	if _, ok := handsOutUnlessRules[app][t.classedName()]; ok {
		return false
	}
	if _, closed := topArguments(t.InputSchema); !closed {
		return false
	}
	s, _ := t.agentSchema()
	if s == nil || !readable(s) || t.carriesAccess(s) {
		return false
	}
	// What KIFF or its relay sets is sent too.
	fixed, err := t.fixedArgs()
	if err != nil || holdsKey(fixed, t.asksAccess) {
		return false
	}
	return !slices.ContainsFunc(t.VendorPins, func(p VendorPin) bool {
		return slices.ContainsFunc(strings.Split(p.Path, "."), t.asksAccess) || holdsKey(p.Value, t.asksAccess)
	})
}

// asksAccess says that name is an argument one of t's app's hands_out_when rules goes by, in any form a vendor takes it: in any
// case, as a form field (expand[], expand[0]), or as the start of a longer name.
func (t Tool) asksAccess(name string) bool {
	tablesOnce.Do(loadTables)
	name = strings.ToLower(strings.TrimSpace(name))
	return slices.ContainsFunc(handsOutRules[strings.ToLower(t.App)], func(r handsOutWhen) bool {
		return t.ruleHolds(r.HandsOut) && slices.ContainsFunc(r.Arguments, func(a string) bool { return strings.HasPrefix(name, a) })
	})
}

// carriesAccess says that s, a schema the check reads, lists such an argument at any depth, or takes a value it says nothing of. One
// with a choice of forms counts as one that does.
func (t Tool) carriesAccess(s map[string]any) bool {
	props, _ := s["properties"].(map[string]any)
	for k, p := range props {
		ps, ok := p.(map[string]any)
		if !ok || t.asksAccess(k) || t.carriesAccess(ps) {
			return true
		}
	}
	if s["oneOf"] != nil {
		return true
	}
	switch s["type"] {
	case "object":
		return len(props) == 0 && s["additionalProperties"] != false
	case "array":
		is, ok := s["items"].(map[string]any)
		return !ok || t.carriesAccess(is)
	case "string", "boolean", "integer", "number", "null":
		return false
	}
	return true // no type: anything
}

// unlistedAccess is why v, which fits s, isn't sent: an object in it that lists its names and doesn't say that it takes no other
// carries one of those arguments all the same, under that name or inside another that it doesn't list. Only where the record says that no call of t asks for access (carriesAccess): it's
// what makes that so.
func (t Tool) unlistedAccess(s map[string]any, v any, path string) misfit {
	switch x := v.(type) {
	case map[string]any:
		props, _ := s["properties"].(map[string]any)
		for _, k := range sortedKeys(x) {
			p, listed := props[k].(map[string]any)
			if !listed {
				if len(props) > 0 && (t.asksAccess(k) || holdsKey(x[k], t.asksAccess)) {
					return plainMisfit(misfitLead + path + " has " + loggedName(k) + ", which it doesn't list")
				}
				continue
			}
			if why := t.unlistedAccess(p, x[k], path+"."+k); why != (misfit{}) {
				return why
			}
		}
	case []any:
		is, _ := s["items"].(map[string]any)
		for _, e := range x {
			if why := t.unlistedAccess(is, e, path); why != (misfit{}) {
				return why
			}
		}
	}
	return misfit{}
}

// holdsKey says that v holds, at any depth, a key that is says yes to.
func holdsKey(v any, is func(string) bool) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if is(k) || holdsKey(e, is) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(x, func(e any) bool { return holdsKey(e, is) })
	}
	return false
}
