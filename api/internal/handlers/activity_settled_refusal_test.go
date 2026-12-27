package handlers

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/proposals"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// givenBack are the calls whose Card gave their room back.
type givenBack map[string]bool

func (g givenBack) ReleasedProposals(context.Context, string, []string) (map[string]bool, error) {
	return g, nil
}

// Invariant: a call that its connection refused before sending says that it still counts only while it does
// Category: disclosure
// Attack: the Card gave its room back, and its person reads that today's limits are still used up by it
// Refused: it says that nothing was done and that it doesn't count, in every language; with no release, today's words stand
func TestASettledRefusalDoesntSayThatItCounts(t *testing.T) {
	refused := tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, RefusedBy: "connection", Code: "halt_unknown"}
	h := &ControlsHandler{outcomes: &outcomeMap{m: map[string]tooloutcome.Outcome{"p-settled": refused, "p-open": refused}},
		released: givenBack{"p-settled": true}, logger: slog.Default()}
	rows := []proposals.DecisionRow{{ProposalID: "p-settled", Outcome: "allowed"}, {ProposalID: "p-open", Outcome: "allowed"}}
	h.withToolOutcomes(context.Background(), "t1", rows)
	langs := []string{"en", "de", "es", "fr", "it", "nl", "pl", "pt"}
	for l := range words.EmailMore {
		langs = append(langs, l)
	}
	for _, lang := range langs {
		w := wordsIn(lang)
		why := w.ConnectionWhy["halt_unknown"]
		settled, open := proposals.CallRow{DecisionRow: rows[0]}, proposals.CallRow{DecisionRow: rows[1]}
		withCallWords(&settled, w)
		withCallWords(&open, w)
		if settled.Kind != "not_done" || settled.Detail != w.ConnectionRefusedNothingDone(why) || why == "" || !strings.Contains(settled.Detail, why) {
			t.Errorf("%s, settled: %s %q", lang, settled.Kind, settled.Detail)
		}
		if open.Detail != w.ConnectionRefused(why) || open.Detail == settled.Detail {
			t.Errorf("%s, not settled: %q", lang, open.Detail)
		}
	}
	w := wordsIn("en")
	if got := w.ConnectionRefusedNothingDone(""); got != "Not sent: the connection refused it before sending. Nothing was done, and it doesn't count toward today's limits." {
		t.Errorf("with no why: %q", got)
	}
}

// Invariant: the same of an app's own refusal, for money and for anything else, with the app's reason once
// Category: disclosure
func TestAnAppsSettledRefusalDoesntSayThatItCounts(t *testing.T) {
	no := false
	sent := func(counted *bool) proposals.CallRow {
		return proposals.CallRow{DecisionRow: proposals.DecisionRow{ProposalID: "p", Outcome: "allowed",
			ToolOutcome: &tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, Message: "Card declined.", Counted: counted}}}
	}
	langs := []string{"en", "de", "es", "fr", "it", "nl", "pl", "pt"}
	for l := range words.EmailMore {
		langs = append(langs, l)
	}
	for _, lang := range langs {
		w := wordsIn(lang)
		settled, open := sent(&no), sent(nil)
		withCallWords(&settled, w)
		withCallWords(&open, w)
		if settled.Detail != w.AppRefusedNothingDone("Card declined") || !strings.Contains(settled.Detail, "Card declined") || strings.Contains(settled.Detail, "Card declined..") {
			t.Errorf("%s, settled: %q", lang, settled.Detail)
		}
		if open.Detail == settled.Detail {
			t.Errorf("%s, not settled: %q", lang, open.Detail)
		}
	}
	if got := wordsIn("en").AppRefusedNothingDone(""); got != "The app refused it. Nothing was done, and it doesn't count toward today's limits." {
		t.Errorf("with no why: %q", got)
	}
}
