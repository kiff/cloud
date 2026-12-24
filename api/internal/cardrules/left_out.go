package cardrules

import "slices"

// Left is what an agent has today and new rules leave out: a figure of a tool; with EachCall, that the tool goes ahead by
// itself; and with neither, the whole tool.
type Left struct {
	Action string `json:"action"` // KIFF's name for the tool; for a total over several, the first
	// EachCall is what each call of it does today (Runs), where the rules ask about every one.
	EachCall string `json:"each_call,omitempty"`
	Limit    *Limit `json:"limit,omitempty"`
	// Beside are the other tools a total counts with it.
	Beside []string `json:"beside,omitempty"`
}

// LeftOut is each figure the Cards in force hold (From.Before) that rules leave out, in the Cards' order. The rules are the
// whole of what an agent may do, written again at each change, so a figure nobody mentioned goes with them in silence. One
// that changed is no figure left out: its amount, what happens past it, or the time it's over. A total that stays leaves out
// each tool it counted, still ruled, that no figure of the same thing counts now: that one goes on with no such limit. It
// refuses nothing: whoever wrote the rules puts it back, or says that it goes. A tool with no rule at all isn't here.
func LeftOut(before []Held, rules []Rule, actions []Action) []Left {
	rules, problems := resolve(rules, actions)
	if len(problems) > 0 {
		return nil
	}
	var said []Limit
	ruled := map[string]bool{}
	for _, r := range rules {
		ruled[r.action] = true
		for _, l := range r.Limits {
			said = append(said, l)
		}
	}
	all := slices.Clone(said)
	var held, short []Limit
	for _, h := range before {
		if h.Limit != nil {
			l := *h.Limit
			l.tools = h.Tools
			held = append(held, l)
		}
		if h.Buys != nil {
			for _, l := range h.Buys.Limits {
				l.tools = []string{h.Tool}
				held = append(held, l)
			}
		}
	}
	// The nearest first, so that of two figures in force the one still said isn't taken for the one that's gone.
	for _, same := range []func(a, b Limit) bool{func(a, b Limit) bool { return sameLimit(a, b) && a.Past == b.Past }, sameLimit, sameCounted} {
		held = slices.DeleteFunc(held, func(h Limit) bool {
			at := slices.IndexFunc(said, func(l Limit) bool { return same(h, l) && meet(h.tools, l.tools) })
			if at >= 0 {
				said = slices.Delete(said, at, at+1)
				short = append(short, h)
			}
			return at >= 0
		})
	}
	var out []Left
	for _, h := range short {
		for _, t := range h.tools {
			if ruled[t] && !slices.ContainsFunc(all, func(l Limit) bool { return sameCounted(h, l) && slices.Contains(l.tools, t) }) {
				out = append(out, Left{Action: t, Limit: &h, Beside: slices.DeleteFunc(slices.Clone(h.tools), func(a string) bool { return a == t })})
			}
		}
	}
	for _, l := range held {
		if at := slices.IndexFunc(l.tools, func(t string) bool { return ruled[t] }); at >= 0 {
			out = append(out, Left{Action: l.tools[at], Limit: &l, Beside: slices.DeleteFunc(slices.Clone(l.tools), func(t string) bool { return t == l.tools[at] })})
		}
	}
	return out
}
