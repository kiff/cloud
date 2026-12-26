package handlers

import (
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// cardLineLanguages are every language a Card's lines are written in: the
// eight catalogs, then each language beyond them that has the Card's
// every-call line.
func cardLineLanguages(t *testing.T) []words.Lang {
	t.Helper()
	langs := slices.Clone(words.All)
	var more []string
	for l, lines := range words.EmailMore {
		if _, ok := lines["EachCallAsks"]; ok {
			more = append(more, l)
		}
	}
	sort.Strings(more)
	if len(more) < 35 {
		t.Fatalf("only %d languages beyond the eight have the Card's every-call line", len(more))
	}
	for _, l := range more {
		langs = append(langs, words.Lang(l))
	}
	return langs
}

// gatedLines is the lines KIFF writes for one shown Card in w's language,
// after withKindFloors has put each grant's gate on it from classes, the
// order a draft and a Card in force are worded in.
func gatedLines(t *testing.T, card map[string]any, classes map[string]tooloutcome.ToolClass, w *words.Words) []string {
	t.Helper()
	withKindFloors(card, classes)
	withLines([]map[string]any{card}, cardTools{}, false, w)
	var lines []string
	switch ls := card["lines"].(type) {
	case []string:
		lines = ls
	case []any:
		for _, l := range ls {
			lines = append(lines, l.(string))
		}
	}
	if len(lines) == 0 {
		t.Fatalf("no lines for %v", card)
	}
	return lines
}

// A Card's opening says KIFF asks before each call exactly where KIFF's gate
// on the grant does: the one source the apps draw a grant's row from. A
// money Card with a daily total reads "May move money · Each call asks you
// first" in every Card language, since KIFF asks before every money call
// whatever the total; an opening KIFF runs within the Card's count reads as
// before. The words never say less than KIFF does, nor more.
// Category: authority
// Attack: a money Card reads "May move money" beside "€300 in total a day", which reads as money running on its own up to €300, while KIFF asks before every call
// Refused: an opening whose grant's served gate asks for all its calls adds EachCallAsks, and one whose gate asks for only the calls that hand out access adds AccessCallAsks; limits, no gate served, a count of 0 and a kind the owner lowered add nothing
func TestAnOpeningSaysEachCallAsksWhereKIFFsGateDoes(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"refund":     {Class: "money", Known: true, HandsOutRead: true},
		"void":       {Class: "irreversible", Known: true, HandsOutRead: true},
		"share_file": {Class: "irreversible", Known: true, HandsOut: true, HandsOutRead: true},
	}
	daily := func() []any {
		return []any{map[string]any{"quantity": "sum(amount)", "limit": float64(30000), "window": "calendar_day", "unit": "EUR", "scale": float64(2)}}
	}
	count := func(n float64) []any {
		return []any{map[string]any{"quantity": "count", "limit": n, "window": "calendar_day"}}
	}
	cardOf := func(action string, opens map[string]any, aggs []any) map[string]any {
		return map[string]any{"domain": "gateway", "on_exceed": "owner", "aggregates": aggs,
			"grants": []any{map[string]any{"action": action, "opens": []any{opens}}}}
	}
	money := map[string]any{"class": "money"}

	for _, l := range cardLineLanguages(t) {
		w := words.Of(l)
		asks := " · " + w.EachCallAsks
		// Money asks before every call: its opening says so.
		lines := gatedLines(t, cardOf("refund", money, daily()), classes, w)
		if !slices.Contains(lines, w.OpensMoney+asks) || slices.Contains(lines, w.OpensMoney) {
			t.Errorf("%s: a money Card with a daily total: %q", l, lines)
		}
		// Scoped to one value, the value comes first, then the ask.
		lines = gatedLines(t, cardOf("refund", map[string]any{"class": "money", "argument": "livemode", "value": "false"}, daily()), classes, w)
		if want := w.OpensMoney + " · " + w.OnlyWhen("livemode", "false") + asks; !slices.Contains(lines, want) {
			t.Errorf("%s: a scoped money opening: %q, want %q", l, lines, want)
		}
		// Said once, on the opening of the class KIFF decides the calls in.
		two := cardOf("refund", money, daily())
		jsonObjects(two["grants"])[0]["opens"] = []any{money, map[string]any{"class": "irreversible"}}
		lines = gatedLines(t, two, classes, w)
		if !slices.Contains(lines, w.OpensMoney+asks) || !slices.Contains(lines, w.OpensIrreversible) {
			t.Errorf("%s: a money grant that also opens irreversible: %q", l, lines)
		}
		// An irreversible call no count answers asks too.
		lines = gatedLines(t, cardOf("void", map[string]any{"class": "irreversible"}, daily()), classes, w)
		if !slices.Contains(lines, w.OpensIrreversible+asks) {
			t.Errorf("%s: an irreversible opening with no count: %q", l, lines)
		}
		// Within a count of its calls it runs on its own: nothing added.
		lines = gatedLines(t, cardOf("void", map[string]any{"class": "irreversible"}, count(20)), classes, w)
		if !slices.Contains(lines, w.OpensIrreversible) || hasAsk(lines, w) {
			t.Errorf("%s: an irreversible opening within its count: %q", l, lines)
		}
		// Only the calls that may hand out access ask: no line for all of them.
		lines = gatedLines(t, cardOf("share_file", map[string]any{"class": "irreversible"}, count(20)), classes, w)
		if hasAsk(lines, w) {
			t.Errorf("%s: an opening whose gate asks only for the calls that hand out access: %q", l, lines)
		}
		// ... it says the calls that would give someone access ask.
		if w.AccessCallAsks == "" || w.AccessCallAsks == w.EachCallAsks {
			t.Fatalf("%s: the access ask's line is %q", l, w.AccessCallAsks)
		}
		if !slices.Contains(lines, w.OpensIrreversible+" · "+w.AccessCallAsks) {
			t.Errorf("%s: a sharing opening within its count doesn't say a call that gives access asks: %q", l, lines)
		}
		// A count of 0 says every call asks on its own line: not this too.
		lines = gatedLines(t, cardOf("share_file", map[string]any{"class": "irreversible"}, count(0)), classes, w)
		if slices.ContainsFunc(lines, func(s string) bool { return strings.Contains(s, w.AccessCallAsks) }) {
			t.Errorf("%s: a Card that asks before every call also says a call that gives access asks: %q", l, lines)
		}
		// No class read, no gate served: the line says no more than the Card.
		lines = gatedLines(t, cardOf("unread_tool", money, daily()), classes, w)
		if !slices.Contains(lines, w.OpensMoney) || hasAsk(lines, w) {
			t.Errorf("%s: a grant with no gate served: %q", l, lines)
		}
		// A count of 0 says it once, as its own line.
		lines = gatedLines(t, cardOf("refund", money, count(0)), classes, w)
		if n := len(slices.DeleteFunc(slices.Clone(lines), func(s string) bool { return !strings.Contains(s, w.EachCallAsks) })); n != 1 || !slices.Contains(lines, w.EachCallAsks) {
			t.Errorf("%s: a Card that asks before every call says it %d times: %q", l, n, lines)
		}
	}
}

func hasAsk(lines []string, w *words.Words) bool {
	return slices.ContainsFunc(lines, func(s string) bool { return strings.Contains(s, w.EachCallAsks) })
}

// A kind the owner lowered says it asks each time on its own line: its
// opening doesn't say it again.
func TestALoweredKindsOpeningDoesntSayItAsksTwice(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		personReadTool: {Class: "irreversible", Unknown: true, Floor: "read", HandsOutRead: true},
	}
	en := words.Of(words.EN)
	card := map[string]any{"domain": "gateway", "on_exceed": "owner",
		"grants": []any{map[string]any{"action": personReadTool, "kind": "read", "kind_from": "person", "opens": []any{map[string]any{"class": "irreversible"}}}}}
	lines := gatedLines(t, card, classes, en)
	if g := jsonObjects(card["grants"])[0]; g["gate"] != gateAsks {
		t.Fatalf("the gate: %v, want asks (no count)", g["gate"])
	}
	if !slices.ContainsFunc(lines, func(s string) bool { return strings.HasSuffix(s, en.KindAsksEachTime) }) || hasAsk(lines, en) {
		t.Errorf("a lowered kind with no count: %q", lines)
	}
}

// A kind the owner lowered says it runs on its own only where KIFF's gate
// lets it: a delete the person signed as irreversible, opened for every
// call, still asks before each one unless the Card counts its calls, so its
// line says it asks each time, in every Card language.
// Category: authority
// Attack: a delete tool signed irreversible with no count reads "It runs on its own, for this job." while KIFF asks before every call, and the opening's ask is hidden as said twice
// Refused: where the grant's served gate asks for every call, the lowered kind's line reads KindAsksEachTime and never KindRunsOnItsOwn; within a count of its calls it runs on its own
func TestALoweredKindRunsOnItsOwnOnlyWhereKIFFsGateLetsIt(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{"purge": {Class: "delete", Known: true, HandsOutRead: true}}
	cardOf := func(aggs []any) map[string]any {
		return map[string]any{"domain": "gateway", "on_exceed": "owner", "aggregates": aggs,
			"grants": []any{map[string]any{"action": "purge", "kind": "irreversible", "kind_from": "person", "opens": []any{map[string]any{"class": "irreversible"}}}}}
	}
	saysOwn := func(lines []string, w *words.Words) bool {
		return slices.ContainsFunc(lines, func(s string) bool { return strings.HasSuffix(s, w.KindRunsOnItsOwn) })
	}
	saysAsks := func(lines []string, w *words.Words) bool {
		return slices.ContainsFunc(lines, func(s string) bool { return strings.HasSuffix(s, w.KindAsksEachTime) })
	}
	for _, l := range cardLineLanguages(t) {
		w := words.Of(l)
		card := cardOf([]any{map[string]any{"quantity": "sum(amount)", "limit": float64(30000), "window": "calendar_day", "unit": "EUR", "scale": float64(2)}})
		lines := gatedLines(t, card, classes, w)
		if g := jsonObjects(card["grants"])[0]; g["gate"] != gateAsks {
			t.Fatalf("%s: the gate: %v, want asks (no count)", l, g["gate"])
		}
		if saysOwn(lines, w) || !saysAsks(lines, w) || hasAsk(lines, w) {
			t.Errorf("%s: a delete signed irreversible with no count: %q", l, lines)
		}
		lines = gatedLines(t, cardOf([]any{map[string]any{"quantity": "count", "limit": float64(20), "window": "calendar_day"}}), classes, w)
		if !saysOwn(lines, w) || hasAsk(lines, w) {
			t.Errorf("%s: a delete signed irreversible within its count: %q", l, lines)
		}
	}
}
