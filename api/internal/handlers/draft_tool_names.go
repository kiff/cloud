package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// An account may have one app twice: two shops, two mailboxes. Their tools have one name at their vendor, so each is read on
// a draft's lines by a name of its own, the draft's version holds that name, and it's what the agent is told and what a
// call that waits is shown by. It grants nothing: which account a call reaches is the called tool's own.

// maxToolRead and maxAccountRead bound a tool's name and its account's on a line.
const maxToolRead, maxAccountRead = 100, 60

// toolNamed is a tool by its title as a line writes text from outside: whoever runs the tool's server writes the title, and
// it stands between marks in what the agent is told. Cleaned here, where it's kept, so that everything that reads it has it clean.
// A title says what the step does, so its figures keep their signs (words.Titled).
func toolNamed(action, title string) string {
	return cmp.Or(words.Titled(title, maxToolRead), toolSlugNamed(action))
}

// toolSlugNamed is a tool by its own name in words, cleaned the same.
func toolSlugNamed(action string) string {
	return words.Named(cardwords.ToolWords(action), maxToolRead)
}

// standIn is the name planque gives a tool whose own a gateway can't carry: it's made of the tool's own, and says nothing to
// anybody. standInSaid is one in words, after a title: people signed names with it until each was told apart by its app.
var (
	standIn     = regexp.MustCompile(`(?i)^connector_[0-9a-f]{32}(_[a-z0-9]+)?$`)
	standInSaid = regexp.MustCompile(`(?i) · connector [0-9a-f]{8,32}( [a-z0-9]+)?…?$`)
)

// alikeTools refuses a draft where two tools of one app read the same and nothing tells them apart: its person would approve
// one for the other. account is the one that both are for, where that's known.
type alikeTools struct{ name, app, account string }

func (e alikeTools) Error() string {
	both := "two of this agent's tools would both read " + strconv.Quote(e.name)
	if e.app != "" { // in quotation marks: it's the account's, and no word of the rule
		both += " of " + strconv.Quote(e.app)
	}
	if e.account != "" {
		return both + ", and both are for one account, " + strconv.Quote(e.account) + ", so its owner would approve one thing twice. " +
			"Leave one of them out, or, where they do two things, give each a title that says what it does, then submit again"
	}
	return both + ", so its owner couldn't tell which account each is for. Ask them which is which, and give each tool a title that says it, then submit again"
}

// namesRead is what each action in names (lower case, to the action as its Card writes it) is read by on a draft's lines:
// its tool's title, and beside it, where another tool of the same app has the same one, the account it's for.
func (h *MandatesHandler) namesRead(r *http.Request, tenantID string, names map[string]string, classes map[string]tooloutcome.ToolClass) (map[string]string, error) {
	titles, accounts := h.toolTitles(r, tenantID), accountsSaid(r)
	app := func(action string) string {
		tc, _ := toolClassOf(classes, action)
		return tc.AppName
	}
	// Alike to any of the agent's tools the rules are for, and not only to those whose Card this draft writes again.
	beside := map[string]string{}
	for _, a := range actionsSaid(r) {
		beside[strings.ToLower(a.Action)] = a.Action
	}
	maps.Copy(beside, names)
	alike := map[string][]string{}
	for low, action := range beside {
		key := strings.ToLower(toolNamed(action, titles[action]))
		alike[key] = append(alike[key], low)
	}
	out := make(map[string]string, len(names))
	stored, _ := r.Context().Value(namedKey{}).([]agentdrafts.ToolName)
	for low, action := range names {
		if i := slices.IndexFunc(stored, func(t agentdrafts.ToolName) bool { return strings.EqualFold(t.Action, action) }); i >= 0 {
			out[low] = stored[i].Name // a stored draft's lines drawn again: as its person read them
			continue
		}
		name := toolNamed(action, titles[action])
		same := alike[strings.ToLower(name)]
		if len(same) == 1 {
			out[low] = name
			continue
		}
		mine := accounts[low]
		oneApp := slices.DeleteFunc(slices.Clone(same), func(o string) bool { return o == low || app(beside[o]) != app(action) })
		switch {
		case len(oneApp) == 0:
			out[low] = name // each of another app, so its app tells them apart; one whose app isn't known stands beside those that say theirs
			if more := cmp.Or(words.Named(app(action), maxAccountRead), toolSlugNamed(action)); app(action) != "" || !standIn.MatchString(action) {
				out[low] += " · " + more
			}
		case mine != "" && !slices.ContainsFunc(oneApp, func(o string) bool { return strings.EqualFold(accounts[o], mine) || accounts[o] == "" }):
			out[low] = name + " · " + mine
		case rulesFrom(r).digest != "" || standIn.MatchString(action):
			e := alikeTools{name: name, app: app(action)}
			if slices.ContainsFunc(oneApp, func(o string) bool { return strings.EqualFold(accounts[o], mine) }) {
				e.account = mine
			}
			return nil, e
		default:
			out[low] = name + " · " + toolSlugNamed(action)
		}
	}
	return out, nil
}

type namedKey struct{}

// namedAs is r with the names a stored draft's tools were read by.
func namedAs(r *http.Request, names []agentdrafts.ToolName) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), namedKey{}, names))
}

// titlesNamed is titles, with each tool of names by the name it was read by: a draft is shown by the names it's signed with.
func titlesNamed(titles map[string]string, names []agentdrafts.ToolName) map[string]string {
	if len(names) == 0 || titles == nil {
		return titles
	}
	out := maps.Clone(titles)
	for _, t := range names {
		out[t.Action] = t.Name
	}
	return out
}

// actionsSaid are the account's tools a draft's rules are for.
func actionsSaid(r *http.Request) (out []cardrules.Action) {
	_ = json.Unmarshal(rulesFrom(r).actions, &out)
	return out
}

// accountsSaid is the account each tool is for, by its action in lower case: as the draft's connections say it, or as the
// connection's name does ("Stripe · Demo Shop").
func accountsSaid(r *http.Request) map[string]string {
	out := map[string]string{}
	for _, a := range actionsSaid(r) {
		if _, account, ok := strings.Cut(a.On, " · "); ok {
			out[strings.ToLower(a.Action)] = words.Named(account, maxAccountRead)
		}
	}
	for _, c := range connectsFrom(r) {
		for _, action := range c.Tools {
			if account := words.Named(c.Account, maxAccountRead); account != "" {
				out[strings.ToLower(action)] = account
			}
		}
	}
	return out
}

// toolNamesOf is read as a draft keeps it, in the order of its actions.
func toolNamesOf(names, read map[string]string) []agentdrafts.ToolName {
	var out []agentdrafts.ToolName
	for _, low := range slices.Sorted(maps.Keys(read)) {
		out = append(out, agentdrafts.ToolName{Action: names[low], Name: read[low]})
	}
	return out
}

// signedNames is each agent's tools by the names their person signed; none when they can't be read.
func (h *MandatesHandler) signedNames(r *http.Request, tenantID string) agentdrafts.NamesByAgent {
	if h.drafts == nil {
		return nil
	}
	names, err := h.drafts.SignedNames(r.Context(), tenantID)
	if err != nil {
		h.logger.WarnContext(r.Context(), "agent drafts: the names its tools were signed by couldn't be read", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		return nil
	}
	return withFigureSigns(names, h.toolTitles(r, tenantID))
}

// withFigureSigns is names, each with the signs of its figures where it was signed before they were kept: what was signed is
// the tool's title as it is now, but for those signs ("50 off" of "50% off"). Any other name stands as it was signed, and so
// does what was said after it to tell two alike apart.
func withFigureSigns(names agentdrafts.NamesByAgent, titles map[string]string) agentdrafts.NamesByAgent {
	out := maps.Clone(names)
	for action, title := range titles {
		plain, whole := words.Named(title, maxToolRead), words.Titled(title, maxToolRead)
		if plain == "" || plain == whole {
			continue
		}
		low := strings.ToLower(action)
		for agent, signed := range out {
			rest, same := strings.CutPrefix(signed[low], plain)
			if !same || rest != "" && !strings.HasPrefix(rest, " · ") {
				continue
			}
			signed = maps.Clone(signed)
			signed[low] = whole + rest
			out[agent] = signed
		}
	}
	return out
}

// signedJobs is what each agent is for, as its person signed it; none when they can't be read.
func (h *MandatesHandler) signedJobs(r *http.Request, tenantID string) map[string]string {
	if h.drafts == nil {
		return nil
	}
	jobs, err := h.drafts.SignedJobs(r.Context(), tenantID)
	if err != nil {
		h.logger.WarnContext(r.Context(), "agent drafts: what its agents are for couldn't be read", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		return nil
	}
	return jobs
}

// twinNames is, for each of an agent's tools that has the same tool of the same app beside it on its Cards, the name its
// person signed it by; "" where that isn't known, or is another one's too.
func (h *MandatesHandler) twinNames(r *http.Request, tenantID, agent string, cards []mandate.Mandate, classes map[string]tooloutcome.ToolClass) map[string]string {
	vendors := h.vendorTools(r, tenantID)
	twins := map[[2]string][]string{}
	for _, m := range cards {
		for _, g := range m.Grants {
			tc, _ := toolClassOf(classes, g.Action)
			if vendor := vendors[g.Action]; vendor != "" && tc.App != "" {
				if k := [2]string{tc.App, vendor}; !slices.Contains(twins[k], g.Action) {
					twins[k] = append(twins[k], g.Action)
				}
			}
		}
	}
	maps.DeleteFunc(twins, func(_ [2]string, actions []string) bool { return len(actions) < 2 })
	if len(twins) == 0 {
		return nil
	}
	signed, out := h.signedNames(r, tenantID)[agent], map[string]string{}
	for _, actions := range twins {
		times := map[string]int{}
		for _, a := range actions {
			out[a] = signed[strings.ToLower(a)]
			times[strings.ToLower(out[a])]++
		}
		for _, a := range actions {
			if times[strings.ToLower(out[a])] > 1 {
				out[a] = ""
			}
		}
	}
	return out
}
