package handlers

import (
	"slices"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// What an agent's Cards in force say in a sentence, beside their lines. Each is said by KIFF alone, where it has read that it's so:
// an app that works it out from an empty list would say of one that sends by itself that it sends nothing.
const (
	asksNoneKey    = "asks_none"
	onlyReadsKey   = "only_reads"
	leftWordsKey   = "left_words"
	ofWordsKey     = "of_words"
	unreadWordsKey = "unread_words"
)

// asksNothing is whether no call under cards asks its person first or is handed to them: no line does, and no figure or named thing
// of theirs asks past itself. KIFF's own ceiling for an agent that loops isn't one of theirs.
func asksNothing(lines []map[string]any, cards []mandate.Mandate) bool {
	for _, l := range lines {
		if g := jsonStr(l["group"]); g != cardlines.GoesAhead && g != cardlines.Cant {
			return false
		}
	}
	for _, c := range cards {
		if !c.ComesHome() {
			continue
		}
		for _, a := range c.Aggregates {
			if !a.Guard() {
				return false
			}
		}
		for _, g := range c.Grants {
			if len(g.PerAction) > 0 || g.Resources != nil {
				return false
			}
		}
	}
	return len(lines) > 0
}

// inAppsOnlyLooks is whether every tool on cards is one that KIFF holds as a read (onlyLooks), by what's known of it and never by its
// name alone, and whose lines say that it looks: a read can let something out as well. What the agent does outside its apps is on no Card, and isn't said.
func inAppsOnlyLooks(drawn []cardlines.Line, cards []mandate.Mandate, classes map[string]tooloutcome.ToolClass) bool {
	return len(cards) > 0 && !slices.ContainsFunc(cards, func(c mandate.Mandate) bool {
		return !onlyLooks(c, classes) || slices.ContainsFunc(c.Grants, func(g mandate.Grant) bool {
			tc, _ := toolClassOf(classes, g.Action)
			return !tc.Known || !cardlines.OnlyLooked(drawn, g.Action)
		})
	})
}

// withOfWords puts on each limit the Card's own line for it, the very words it has among the lines by category, so an app with two
// limits says of what each is and works out nothing. totals are each Card's limits in the order of its totals. One that the Card
// says no figure of has none: KIFF's own ceiling, and a limit of 0, whose line says that each call asks.
func withOfWords(totals map[string][]map[string]any, terms []cardTerm) {
	for _, t := range terms {
		if of := totals[t.card]; t.Total > 0 && t.Total <= len(of) {
			of[t.Total-1][ofWordsKey] = t.Words
		}
	}
}

// withLeftWords puts on each limit what's left of it in words: none where it has no one rest (a limit for each item, or one that
// couldn't be read), on a sum in no currency, on a limit of 0, which leaves nothing to count, and on KIFF's own ceiling.
func withLeftWords(limits []map[string]any, w *words.Words) {
	for _, l := range limits {
		most, ok := l["limit"].(int64)
		left, has := l["remaining"].(int64)
		if !ok || !has || l["status"] != "ok" || l["origin"] != nil || most <= 0 {
			continue
		}
		write := w.Cards.Count
		if of, _ := l["quantity_of"].(map[string]any); of["kind"] != string(mandate.KindCount) {
			unit, scale := jsonStr(l["unit"]), 0
			if unit == "" {
				continue
			}
			scale, _ = l["scale"].(int)
			write = func(n int64) string { return cardwords.Money(n, unit, scale, w) }
		}
		if said := w.LeftOf(write(left), write(most), jsonStr(l["window"])); said != "" {
			l[leftWordsKey] = said
		}
	}
}
